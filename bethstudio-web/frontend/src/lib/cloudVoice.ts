import type { CloudId, VoicePick } from "@/lib/readingVoice";
import type { VoiceEngine } from "@/lib/speaker";

// Voz de um serviço: cada bloco vira um áudio pedido ao PC (POST /api/voice/tts). Um só <audio>
// para tudo: o iPhone só deixa tocar sozinho o elemento que já tocou dentro de um toque.

export type CloudPick = Pick<VoicePick, "voice" | "model"> & { provider: CloudId };
type Fetcher = (text: string, pick: CloudPick, signal: AbortSignal) => Promise<Blob>;

let fetcher: Fetcher | null = null;
/** Quem busca o áudio (a conexão da página). */
export const setCloudFetcher = (f: Fetcher) => void (fetcher = f);

let audio: HTMLAudioElement | null = null;
let url = "";
const player = () => (audio ??= new Audio());

function load(blob: Blob): HTMLAudioElement {
  const a = player();
  if (url) URL.revokeObjectURL(url);
  url = URL.createObjectURL(blob);
  a.src = url;
  return a;
}

/**
 * Dentro de um toque: libera o <audio> para tocar sozinho depois. Só load(), sem tocar nada: o
 * WebKit tira a trava no load() feito num toque, e tocar (mesmo silêncio) pararia o áudio dos
 * outros apps do iPhone.
 */
export function unlockAudio() {
  const a = player();
  // já tocando: está liberado, e load() recomeçaria o áudio
  if (a.paused) a.load();
}

// Áudio já pago fica guardado nesta visita: continuar, repetir e mudar a velocidade não gastam de novo.
const KEEP = 40;
const kept = new Map<string, Promise<Blob>>();
function fetchAudio(text: string, pick: CloudPick): Promise<Blob> {
  const key = `${pick.provider}|${pick.model}|${pick.voice}|${text}`;
  const old = kept.get(key);
  if (old) return old;
  if (!fetcher) return Promise.reject(new Error("Sem conexão com o PC."));
  const ac = new AbortController();
  const timer = window.setTimeout(() => ac.abort(), 50_000);
  const p = fetcher(text, pick, ac.signal).finally(() => window.clearTimeout(timer));
  kept.set(key, p);
  p.catch(() => kept.delete(key));
  if (kept.size > KEEP) kept.delete(kept.keys().next().value as string);
  return p;
}

let turn = 0;
let current = "";
/** ponto em que a pessoa pausou */
let held: { text: string; at: number } | null = null;

export function cloudEngine(pick: () => CloudPick): VoiceEngine {
  return {
    speak(text, rate, on, next) {
      const mine = ++turn;
      const chosen = pick();
      const live = () => mine === turn;
      const from = held?.text === text ? held.at : 0;
      held = null;
      current = "";
      fetchAudio(text, chosen)
        .then((blob) => {
          if (!live()) return;
          const a = load(blob);
          a.onended = () => live() && on.end();
          a.onerror = () => live() && on.fail("failed");
          a.defaultPlaybackRate = rate;
          a.playbackRate = rate;
          if (from > 0) a.addEventListener("loadedmetadata", () => live() && (a.currentTime = from), { once: true });
          current = text;
          // o próximo bloco já vem enquanto este toca (um só, para não gastar à toa se a pessoa parar)
          if (next) void fetchAudio(next, chosen).catch(() => undefined);
          return a.play().catch((e: Error) => {
            if (live() && e.name !== "AbortError") on.fail(e.name === "NotAllowedError" ? "blocked" : "failed");
          });
        })
        .catch((e: Error & { status?: number }) => {
          if (!live()) return;
          on.fail("cloud", e.status === 404 ? "O programa do PC ainda não tem esta função: reinicie o Studio." : e.name === "AbortError" ? "O serviço de voz demorou demais." : e.message);
        });
    },
    cancel() {
      turn++;
      held = null;
      audio?.pause();
    },
    hold() {
      if (audio && current) held = { text: current, at: audio.currentTime };
    },
    setRate(rate) {
      if (!audio) return false;
      audio.defaultPlaybackRate = rate;
      audio.playbackRate = rate;
      return true;
    },
  };
}

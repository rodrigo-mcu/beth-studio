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

/** 0,1 s de silêncio em WAV: libera o <audio> dentro do toque. */
function silence(): Blob {
  const n = 800;
  const b = new DataView(new ArrayBuffer(44 + n * 2));
  const str = (at: number, s: string) => [...s].forEach((c, i) => b.setUint8(at + i, c.charCodeAt(0)));
  str(0, "RIFF");
  b.setUint32(4, 36 + n * 2, true);
  str(8, "WAVEfmt ");
  b.setUint32(16, 16, true);
  b.setUint16(20, 1, true);
  b.setUint16(22, 1, true);
  b.setUint32(24, 8000, true);
  b.setUint32(28, 16000, true);
  b.setUint16(32, 2, true);
  b.setUint16(34, 16, true);
  str(36, "data");
  b.setUint32(40, n * 2, true);
  return new Blob([b.buffer as ArrayBuffer], { type: "audio/wav" });
}

function load(blob: Blob): HTMLAudioElement {
  const a = player();
  if (url) URL.revokeObjectURL(url);
  url = URL.createObjectURL(blob);
  a.src = url;
  return a;
}

let unlocked = false;
export function unlockAudio() {
  if (unlocked) return;
  unlocked = true;
  load(silence())
    .play()
    .catch(() => (unlocked = false));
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

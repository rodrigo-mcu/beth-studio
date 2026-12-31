import { chunksFor, parseReadingVoice, pickOf, SAMPLE_TEXT, type ReadingChoice, type ReadingVoice } from "@/lib/readingVoice";
import { cloudEngine, unlockAudio, type CloudPick } from "@/lib/cloudVoice";
import { micMode } from "@/lib/phoneNative";
import { parseRate, Speaker, type VoiceEngine, type VoiceProblem } from "@/lib/speaker";

// A voz do próprio aparelho (speechSynthesis): sem custo e sem mandar o texto para fora.
// Por isso só vozes locais: o navegador também lista vozes que falam por um servidor.
// Quem escolheu a voz de um serviço (VoicePicker.tsx) usa o motor de cloudVoice.ts.

const RATE_KEY = "bethphone.speakrate";
const AUTO_KEY = "bethphone.speakauto";
const START_MS = 5000;

const synth = (): SpeechSynthesis | null =>
  typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance === "function" ? window.speechSynthesis : null;

export const hasDeviceVoice = () => !!synth();

/** Português do Brasil primeiro; undefined = a lista ainda não chegou (vai pelo idioma). */
export function pickVoice(voices: SpeechSynthesisVoice[]): SpeechSynthesisVoice | null | undefined {
  if (!voices.length) return undefined;
  const local = voices.filter((v) => v.localService !== false && /^pt/i.test(v.lang));
  const br = local.filter((v) => /br/i.test(v.lang));
  const pool = br.length ? br : local;
  return pool.find((v) => /premium|enhanced|aprimorad/i.test(`${v.name} ${v.voiceURI}`)) ?? pool.find((v) => v.default) ?? pool[0] ?? null;
}

/**
 * Há voz em português neste aparelho? A lista chega um pouco depois de a página abrir: espera por ela,
 * senão o texto sairia na voz de outro idioma.
 */
export function hasPortugueseVoice(waitMs = 1500): Promise<boolean> {
  const s = synth();
  if (!s) return Promise.resolve(false);
  const now = pickVoice(s.getVoices());
  if (now !== undefined) return Promise.resolve(!!now);
  return new Promise((resolve) => {
    const done = () => {
      window.clearTimeout(timer);
      s.removeEventListener("voiceschanged", done);
      resolve(!!pickVoice(s.getVoices()));
    };
    const timer = window.setTimeout(done, waitMs);
    s.addEventListener("voiceschanged", done);
  });
}

const device: VoiceEngine = {
  speak(text, rate, on) {
    const s = synth();
    if (!s) return on.fail("failed");
    const voice = pickVoice(s.getVoices());
    if (voice === null) return on.fail("no-voice");
    const u = new SpeechSynthesisUtterance(text);
    u.lang = voice?.lang ?? "pt-BR";
    if (voice) u.voice = voice;
    u.rate = rate;
    let done = false;
    const finish = (fn: () => void) => {
      if (done) return;
      done = true;
      window.clearTimeout(timer);
      current = null;
      fn();
    };
    // sem começar em 5 s: o aparelho ignorou o pedido, sem erro nenhum
    const timer = window.setTimeout(() => finish(() => on.fail(needsTap ? "blocked" : "failed")), START_MS);
    u.onstart = () => {
      needsTap = false;
      window.clearTimeout(timer);
    };
    u.onend = () => finish(on.end);
    u.onerror = (e) => finish(() => on.fail(e.error === "not-allowed" ? "blocked" : "failed"));
    current = { u, drop: () => finish(() => undefined) };
    s.speak(u);
  },
  cancel() {
    current?.drop();
    synth()?.cancel();
  },
};

/** "Ouvir exemplo" da voz do próprio aparelho, seja qual for a voz em uso. */
export function sampleDevice(done: (problem: VoiceProblem | null) => void): () => void {
  device.cancel();
  device.speak(SAMPLE_TEXT, 1, { end: () => done(null), fail: (p) => done(p) });
  return () => device.cancel();
}

// guarda a frase em curso: sem referência, o Safari a descarta e o fim nunca chega
let current: { u: SpeechSynthesisUtterance; drop: () => void } | null = null;

const read = (k: string) => {
  try {
    return localStorage.getItem(k);
  } catch {
    return null;
  }
};
const write = (k: string, v: string) => {
  try {
    localStorage.setItem(k, v);
  } catch {
    /* sem armazenamento: vale até recarregar */
  }
};

const VOICE_KEY = "bethphone.speakvoice";
let voicePref: ReadingVoice = parseReadingVoice(read(VOICE_KEY));
/** exemplo na tela de escolha: outra voz, sem trocar a escolhida */
let sample: CloudPick | null = null;

export const getReadingVoice = () => voicePref;
let changes = 0;
export function setReadingVoice(v: ReadingVoice) {
  changes++;
  voicePref = v;
  write(VOICE_KEY, JSON.stringify(v));
}

/**
 * A escolha vale para o PC e os celulares e fica no PC; a cópia daqui serve sem conexão e com um
 * PC antigo. Se ninguém escolheu ainda, a deste aparelho sobe.
 */
export async function syncReadingVoice(api: <T>(path: string, body?: unknown) => Promise<T>): Promise<void> {
  const at = changes;
  const r = await api<ReadingChoice>("/api/voice/tts/choice").catch(() => null);
  // mudou aqui enquanto o PC respondia, ou está lendo agora: fica para a próxima
  if (!r || at !== changes || speaker.getSnapshot().status !== "idle") return;
  if (r.saved) setReadingVoice(parseReadingVoice(JSON.stringify(r.choice)));
  else if (voicePref.engine !== "device") await api("/api/voice/tts/choice", voicePref).catch(() => undefined);
}

/** A voz de serviço escolhida; null = a do aparelho. */
function chosen(): CloudPick | null {
  if (voicePref.engine === "device") return null;
  const { voice, model } = pickOf(voicePref, voicePref.engine);
  return { provider: voicePref.engine, voice, model };
}

const usesCloud = () => !!(sample ?? chosen());
const cloud = cloudEngine(() => (sample ?? chosen()) as CloudPick);
const engine: VoiceEngine = {
  speak: (text, rate, on, next) => (usesCloud() ? cloud : device).speak(text, rate, on, next),
  cancel: () => {
    device.cancel();
    cloud.cancel();
  },
  hold: () => {
    if (usesCloud()) cloud.hold?.();
  },
  setRate: (rate) => usesCloud() && !!cloud.setRate?.(rate),
};

/** Lê com a voz escolhida. auto: entra no fim do que já está sendo lido. */
export function readAloud(key: string, chunks: string[], auto = false) {
  if (sample) speaker.stop();
  sample = null;
  const pick = chosen();
  const list = pick ? chunksFor(pick.provider, chunks) : chunks;
  if (auto) speaker.enqueue(key, list);
  else speaker.play(key, list);
}

export function sampleVoice(pick: CloudPick) {
  speaker.stop();
  sample = pick;
  speaker.play(`sample:${pick.voice}`, [SAMPLE_TEXT]);
}

/** Há como falar: a voz do aparelho ou a de um serviço. */
export const canSpeak = () => hasDeviceVoice() || !!chosen();

export const speaker = new Speaker(engine, parseRate(read(RATE_KEY)));

export function saveRate(rate: number) {
  write(RATE_KEY, String(rate));
  speaker.setRate(rate);
}

export const loadAuto = () => read(AUTO_KEY) === "1";
export const saveAuto = (on: boolean) => write(AUTO_KEY, on ? "1" : "0");

let unlocked = false;
/** a voz do aparelho ainda não foi liberada por um toque: se ela não falar, o motivo é esse */
let needsTap = false;

/**
 * Um toque qualquer na página, sem pedido de leitura: libera só o que não faz som. A voz do aparelho
 * só se libera falando, e no iPhone falar (mesmo sem volume) para a música ou o vídeo de outro app;
 * no navegador, a primeira leitura automática pode pedir um toque em Continuar.
 */
export function unlockQuietly() {
  unlockAudio();
  needsTap = !unlocked && micMode() === "web";
}

/** Dentro de um toque que pede leitura: o iPhone só deixa a página falar depois de um pedido feito num toque. */
export function unlockVoice() {
  unlockAudio();
  needsTap = false;
  const s = synth();
  // dentro do app não há essa trava (mediaPlaybackRequiresUserAction={false} no WebView dele)
  if (unlocked || !s || micMode() !== "web") return;
  unlocked = true;
  const u = new SpeechSynthesisUtterance(" ");
  u.volume = 0;
  s.speak(u);
}

export const PROBLEM_TEXT: Record<VoiceProblem, string> = {
  blocked: "O aparelho só fala depois de um toque. Toque em Continuar.",
  "no-voice": "Este aparelho não tem voz em português instalada.",
  cloud: "O serviço de voz não respondeu. Toque em Continuar para tentar de novo.",
  failed: "O aparelho não falou o texto. Toque em Continuar para tentar de novo.",
};

import { groupChunks, parseReadingVoice, type CloudModel, type ReadingVoice } from "@/lib/readingVoice";
import { cloudEngine, unlockAudio } from "./cloudVoice";
import { parseRate, Speaker, type VoiceEngine, type VoiceProblem } from "@/lib/speaker";

// A voz do próprio aparelho (speechSynthesis): sem custo e sem mandar o texto para fora.
// Por isso só vozes locais: o navegador também lista vozes que falam por um servidor.
// Quem escolheu uma voz da ElevenLabs (VoicePicker.tsx) usa o motor de cloudVoice.ts.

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
    const timer = window.setTimeout(() => finish(() => on.fail("failed")), START_MS);
    u.onstart = () => window.clearTimeout(timer);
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
let sample: { voice: string; model: CloudModel } | null = null;

export const getReadingVoice = () => voicePref;
export function setReadingVoice(v: ReadingVoice) {
  voicePref = v;
  write(VOICE_KEY, JSON.stringify(v));
}

const cloud = cloudEngine(() => sample ?? voicePref);
const usesCloud = () => !!sample || voicePref.engine === "eleven";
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
  const list = voicePref.engine === "eleven" ? groupChunks(chunks) : chunks;
  if (auto) speaker.enqueue(key, list);
  else speaker.play(key, list);
}

export function sampleVoice(voice: string, model: CloudModel) {
  speaker.stop();
  sample = { voice, model };
  speaker.play(`sample:${voice}`, ["Olá! É com esta voz que eu vou ler as respostas do agente."]);
}

/** Há como falar: a voz do aparelho ou uma escolhida da ElevenLabs. */
export const canSpeak = () => hasDeviceVoice() || voicePref.engine === "eleven";

export const speaker = new Speaker(engine, parseRate(read(RATE_KEY)));

export function saveRate(rate: number) {
  write(RATE_KEY, String(rate));
  speaker.setRate(rate);
}

export const loadAuto = () => read(AUTO_KEY) === "1";
export const saveAuto = (on: boolean) => write(AUTO_KEY, on ? "1" : "0");

let unlocked = false;
/** Dentro de um toque: o iPhone só deixa a página falar depois de um pedido feito num toque. */
export function unlockVoice() {
  unlockAudio();
  const s = synth();
  if (unlocked || !s) return;
  unlocked = true;
  const u = new SpeechSynthesisUtterance(" ");
  u.volume = 0;
  s.speak(u);
}

export const PROBLEM_TEXT: Record<VoiceProblem, string> = {
  blocked: "O aparelho só fala depois de um toque. Toque em Continuar.",
  "no-voice": "Este aparelho não tem voz em português instalada.",
  cloud: "A ElevenLabs não respondeu. Toque em Continuar para tentar de novo.",
  failed: "O aparelho não falou o texto. Toque em Continuar para tentar de novo.",
};

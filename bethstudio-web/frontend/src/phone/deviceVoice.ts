import { parseRate, Speaker, type VoiceEngine, type VoiceProblem } from "@/lib/speaker";

// A voz do próprio aparelho (speechSynthesis): sem custo e sem mandar o texto para fora.
// Por isso só vozes locais: o navegador também lista vozes que falam por um servidor.

const RATE_KEY = "bethphone.speakrate";
const AUTO_KEY = "bethphone.speakauto";
const START_MS = 5000;

const synth = (): SpeechSynthesis | null =>
  typeof window !== "undefined" && "speechSynthesis" in window && typeof SpeechSynthesisUtterance === "function" ? window.speechSynthesis : null;

export const canSpeak = () => !!synth();

/** Português do Brasil primeiro; undefined = a lista ainda não chegou (vai pelo idioma). */
export function pickVoice(voices: SpeechSynthesisVoice[]): SpeechSynthesisVoice | null | undefined {
  if (!voices.length) return undefined;
  const local = voices.filter((v) => v.localService !== false && /^pt/i.test(v.lang));
  const br = local.filter((v) => /br/i.test(v.lang));
  const pool = br.length ? br : local;
  return pool.find((v) => /premium|enhanced|aprimorad/i.test(`${v.name} ${v.voiceURI}`)) ?? pool.find((v) => v.default) ?? pool[0] ?? null;
}

const engine: VoiceEngine = {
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
  failed: "O aparelho não falou o texto. Toque em Continuar para tentar de novo.",
};

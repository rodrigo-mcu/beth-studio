// "Ouvir" do chat nativo, como o da página do celular (lib/deviceVoice.ts e cloudVoice.ts): uma leitura por vez,
// com a voz escolhida no PC (a do aparelho ou a de um serviço). O áudio só é tocado depois de um toque, e a
// sessão de áudio é devolvida quando a leitura acaba. Aparelho, PC e sessão entram por fora: testado sem eles.

import { chunksFor, DEVICE_VOICE, parseReadingVoice, pickOf, type ReadingChoice, type ReadingVoice } from "@/shared/readingVoice";
import { detailText, nextRate, Speaker, type SpeakerState, type VoiceEngine, type VoiceProblem } from "@/shared/speaker";
import { speechChunks } from "@/shared/speakText";
import { chatTexts } from "./texts";

export interface ReaderApi {
  api<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T>;
  download(path: string, body: unknown, o?: { signal?: AbortSignal; timeoutMs?: number }): Promise<string>;
}

interface Events {
  start(): void;
  end(): void;
  fail(p: VoiceProblem): void;
}

/** A voz do aparelho. */
export interface DevicePort {
  speak(text: string, rate: number, on: Events): void;
  stop(): void;
}

/** O tocador do áudio que o PC manda. */
export interface PlayerPort {
  play(uri: string, rate: number, from: number, on: Events): void;
  /** para e devolve o ponto, em segundos */
  stop(): number;
  setRate(rate: number): void;
}

export interface SessionPort {
  /** antes de falar: toca mesmo no silencioso e pausa o áudio dos outros apps */
  begin(): Promise<void>;
  /** devolve o áudio aos outros apps */
  end(): Promise<void>;
  /** tela acesa enquanto lê */
  awake(on: boolean): void;
}

export interface ReaderPorts {
  device: DevicePort;
  player: PlayerPort;
  session: SessionPort;
  saveRate?: (rate: number) => void;
}

export type ReaderState = SpeakerState & {
  /** o botão que espera o PC */
  loading: string | null;
  /** por que não leu, quando não há leitura nenhuma */
  note: string | null;
};

/** Sem começar neste prazo: o aparelho ignorou o pedido, sem erro nenhum. */
export const START_MS = 8000;
const CHOICE_MS = 4000;
const FETCH_MS = 50_000;
/** O mesmo número de arquivos que voice/http.ts guarda. */
const KEEP = 40;

export interface DeviceVoiceInfo {
  identifier: string;
  name: string;
  language: string;
  quality?: string;
}

/** Português do Brasil primeiro; null = não há voz em português; undefined = lista vazia (vai pelo idioma). */
export function pickDeviceVoice(voices: DeviceVoiceInfo[]): DeviceVoiceInfo | null | undefined {
  if (!voices.length) return undefined;
  const pt = voices.filter((v) => /^pt/i.test(v.language));
  const br = pt.filter((v) => /br/i.test(v.language));
  const pool = br.length ? br : pt;
  return pool.find((v) => v.quality === "Enhanced") ?? pool[0] ?? null;
}

/**
 * A velocidade para a voz do iPhone, que não é em "vezes": 1 é o normal e 2 já é o máximo dela. Acima do
 * normal sobe devagar (1,5× -> 1,12; 2× -> 1,25).
 */
export const iosRate = (rate: number) => (rate <= 1 ? rate : 1 + (rate - 1) / 4);

export class Reader {
  private readonly speaker: Speaker;
  private readonly subs = new Set<() => void>();
  private state: ReaderState;
  private choice: ReadingVoice = DEVICE_VOICE;
  private source: ReaderApi | null = null;
  private loading: string | null = null;
  private note: string | null = null;
  /** cada toque tem um número: o que chega atrasado de um toque antigo é ignorado */
  private tap = 0;
  private turn = 0;
  private current = "";
  private at = 0;
  private held: { text: string; at: number } | null = null;
  private watchdog: ReturnType<typeof setTimeout> | null = null;
  private readonly kept = new Map<string, Promise<string>>();
  /** a sessão de áudio é nossa */
  private owns = false;
  private closing: Promise<void> = Promise.resolve();

  constructor(
    private readonly p: ReaderPorts,
    rate = 1,
  ) {
    this.speaker = new Speaker(this.engine(), rate);
    this.state = { ...this.speaker.getSnapshot(), loading: null, note: null };
    this.speaker.subscribe(() => this.emit());
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  getSnapshot = (): ReaderState => this.state;

  private emit() {
    const s = this.speaker.getSnapshot();
    const was = this.state.status;
    this.state = { ...s, loading: this.loading, note: this.note };
    if ((s.status === "playing") !== (was === "playing")) this.p.session.awake(s.status === "playing");
    if (s.status === "idle" && !this.loading) this.release();
    this.subs.forEach((fn) => fn());
  }

  private release() {
    if (!this.owns) return;
    this.owns = false;
    this.closing = this.p.session.end().catch(() => undefined);
  }

  private async claim() {
    this.owns = true;
    await this.p.session.begin().catch(() => undefined);
  }

  /** O botão de uma resposta: lê; tocado de novo, para. */
  async toggle(key: string, markdown: string, api: ReaderApi): Promise<void> {
    const active = this.loading === key || (this.state.status !== "idle" && this.state.key === key);
    this.stop();
    if (active || this.speaker.isMuted()) return;
    const mine = ++this.tap;
    this.loading = key;
    this.source = api;
    this.emit();
    await this.sync(api);
    if (mine !== this.tap) return;
    let chunks = speechChunks(markdown);
    if (chunks.length && this.choice.engine !== "device") chunks = chunksFor(this.choice.engine, chunks);
    if (chunks.length) await this.claim();
    if (mine !== this.tap) return;
    this.loading = null;
    if (!chunks.length) {
      this.note = chatTexts().nothingToRead;
      return this.emit();
    }
    this.speaker.play(key, chunks);
  }

  /** A escolha de Configurações > Ouvir respostas; sem o PC, vale a última vista. */
  private async sync(api: ReaderApi) {
    const ac = new AbortController();
    const timer = setTimeout(() => ac.abort(), CHOICE_MS);
    try {
      const r = await api.api<ReadingChoice>("/api/voice/tts/choice", undefined, ac.signal);
      this.choice = r.saved ? parseReadingVoice(JSON.stringify(r.choice)) : DEVICE_VOICE;
    } catch {
      /* a última escolha */
    } finally {
      clearTimeout(timer);
    }
  }

  pause() {
    this.speaker.pause();
  }

  async resume(): Promise<void> {
    if (this.state.status !== "paused") return;
    const mine = this.tap;
    await this.claim();
    if (mine === this.tap) this.speaker.resume();
  }

  cycleRate() {
    const rate = nextRate(this.state.rate);
    this.speaker.setRate(rate);
    this.p.saveRate?.(rate);
  }

  /** Para tudo. A promessa termina quando a sessão de áudio foi devolvida. */
  stop(): Promise<void> {
    this.tap++;
    this.loading = null;
    this.note = null;
    this.speaker.stop();
    this.emit();
    return this.closing;
  }

  /** Microfone em uso: nada é lido, senão entraria na gravação. */
  setMuted(on: boolean): Promise<void> {
    this.speaker.setMuted(on);
    return on ? this.stop() : this.closing;
  }

  // ---------------------------------------------------------------- os dois motores

  private clearWatchdog() {
    if (this.watchdog) clearTimeout(this.watchdog);
    this.watchdog = null;
  }

  private engine(): VoiceEngine {
    const cancel = () => {
      this.turn++;
      this.clearWatchdog();
      this.held = null;
      this.p.device.stop();
      this.at = this.p.player.stop();
    };
    return {
      speak: (text, rate, on, next) => {
        const mine = ++this.turn;
        const live = () => mine === this.turn;
        const from = this.held?.text === text ? this.held.at : 0;
        this.held = null;
        this.current = "";
        const events: Events = {
          start: () => live() && this.clearWatchdog(),
          end: () => {
            if (!live()) return;
            this.clearWatchdog();
            on.end();
          },
          fail: (problem) => {
            if (live()) on.fail(problem);
          },
        };
        const arm = () => {
          this.clearWatchdog();
          this.watchdog = setTimeout(() => events.fail("failed"), START_MS);
        };
        const choice = this.choice;
        if (choice.engine === "device") {
          arm();
          this.p.device.speak(text, rate, events);
          return;
        }
        const { voice, model } = pickOf(choice, choice.engine);
        const fetch = (t: string) => this.fetch({ provider: choice.engine, voice, model, text: t });
        fetch(text).then(
          (uri) => {
            if (!live()) return;
            this.current = text;
            // o próximo bloco já vem enquanto este toca (um só, para não gastar à toa se a pessoa parar)
            if (next) void fetch(next).catch(() => undefined);
            arm();
            this.p.player.play(uri, this.speaker.getSnapshot().rate, from, {
              ...events,
              fail: (problem) => {
                this.kept.clear(); // o arquivo pode ter sumido: busca de novo
                events.fail(problem);
              },
            });
          },
          (e: Error & { status?: number }) => {
            if (!live()) return;
            const t = chatTexts();
            on.fail("cloud", e.status === 404 ? t.oldPc : e.name === "AbortError" ? t.slow : e.message);
          },
        );
      },
      cancel,
      hold: () => {
        if (this.current) this.held = { text: this.current, at: this.at };
      },
      setRate: (rate) => {
        if (this.choice.engine === "device") return false;
        this.p.player.setRate(rate);
        return true;
      },
    };
  }

  private fetch(body: { provider: string; voice: string; model: string; text: string }): Promise<string> {
    const key = `${body.provider}|${body.model}|${body.voice}|${body.text}`;
    const old = this.kept.get(key);
    if (old) return old;
    const api = this.source;
    if (!api) return Promise.reject(new Error(chatTexts().cloudFailed));
    const p = api.download("/api/voice/tts", body, { timeoutMs: FETCH_MS });
    this.kept.set(key, p);
    p.catch(() => this.kept.delete(key));
    if (this.kept.size > KEEP) this.kept.delete(this.kept.keys().next().value!);
    return p;
  }
}

/** A frase da barra de leitura quando algo falhou. */
export function problemText(s: Pick<ReaderState, "problem" | "detail">): string {
  const t = chatTexts();
  if (s.detail) return `${detailText(s.detail)}. ${t.retryHint}`;
  if (s.problem === "no-voice") return t.noVoice;
  return s.problem === "cloud" ? t.cloudFailed : t.deviceFailed;
}

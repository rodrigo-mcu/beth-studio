// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/speaker.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Controle da fala do "Ouvir": fila de frases, pausar, continuar, parar, velocidade.
// A voz em si é um "motor" (deviceVoice.ts), para testar sem navegador.
// Pausar cancela a frase e Continuar a repete do começo (o pause() da voz do iPhone falha), a
// não ser que o motor saiba guardar o ponto (hold).

export type VoiceProblem = "blocked" | "no-voice" | "failed" | "cloud";

export interface VoiceEngine {
  /** next: a frase seguinte, para quem precisa buscar o áudio antes */
  speak(text: string, rate: number, on: { end: () => void; fail: (p: VoiceProblem, detail?: string) => void }, next?: string): void;
  cancel(): void;
  /** guarda o ponto da frase para o próximo speak dela continuar dali (chamado depois do cancel) */
  hold?(): void;
  /** muda a velocidade sem recomeçar a frase; false = não sabe */
  setRate?(rate: number): boolean;
}

export interface SpeakerState {
  status: "idle" | "playing" | "paused";
  /** o que está sendo lido (para marcar o botão certo) */
  key: string;
  index: number;
  total: number;
  rate: number;
  problem: VoiceProblem | null;
  /** motivo dito pelo serviço de voz */
  detail?: string;
}

export const RATES = [1, 1.25, 1.5, 2, 0.8] as const;

export function parseRate(v: string | null | undefined): number {
  const n = Number(v);
  return (RATES as readonly number[]).includes(n) ? n : 1;
}

export const nextRate = (rate: number): number => RATES[(RATES.indexOf(rate as (typeof RATES)[number]) + 1) % RATES.length]!;
export const rateLabel = (r: number) => `${String(r).replace(".", ",")}×`;

/** O motivo dito pelo serviço de voz, como começo de frase e sem o ponto final. */
export const detailText = (detail: string) => `${detail.charAt(0).toUpperCase()}${detail.slice(1).replace(/\.$/, "")}`;

export class Speaker {
  private chunks: string[] = [];
  /** cada frase tem um número: avisos atrasados de uma frase cancelada são ignorados */
  private turn = 0;
  private muted = false;
  private listeners = new Set<() => void>();
  private state: SpeakerState;
  private engine: VoiceEngine;

  constructor(engine: VoiceEngine, rate = 1) {
    this.engine = engine;
    this.state = { status: "idle", key: "", index: 0, total: 0, rate, problem: null };
  }

  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => void this.listeners.delete(fn);
  };
  getSnapshot = () => this.state;

  private set(p: Partial<SpeakerState>) {
    this.state = { ...this.state, ...p };
    this.listeners.forEach((fn) => fn());
  }

  play(key: string, chunks: string[]) {
    if (this.muted || !chunks.length) return;
    this.halt();
    this.chunks = chunks;
    this.set({ status: "playing", key, index: 0, total: chunks.length, problem: null });
    this.say();
  }

  /** Leitura automática: não corta o que já está sendo lido, entra no fim. */
  enqueue(key: string, chunks: string[]) {
    if (this.muted || !chunks.length) return;
    if (this.state.status === "idle") return this.play(key, chunks);
    this.chunks = [...this.chunks, ...chunks];
    this.set({ total: this.chunks.length });
  }

  pause() {
    if (this.state.status !== "playing") return;
    this.halt();
    this.engine.hold?.();
    this.set({ status: "paused" });
  }

  resume() {
    if (this.state.status !== "paused" || this.muted) return;
    this.set({ status: "playing", problem: null });
    this.say();
  }

  stop() {
    if (this.state.status === "idle" && !this.state.problem) return;
    this.halt();
    this.chunks = [];
    this.set({ status: "idle", key: "", index: 0, total: 0, problem: null });
  }

  setRate(rate: number) {
    this.set({ rate });
    if (this.state.status !== "playing" || this.engine.setRate?.(rate)) return;
    this.halt();
    this.say();
  }

  /** Microfone em uso: a voz do aparelho entraria na gravação. */
  setMuted(on: boolean) {
    this.muted = on;
    if (on) this.stop();
  }

  isMuted = () => this.muted;

  private halt() {
    this.turn++;
    this.engine.cancel();
  }

  private say() {
    const turn = ++this.turn;
    this.engine.speak(this.chunks[this.state.index]!, this.state.rate, {
      end: () => {
        if (turn !== this.turn) return;
        const index = this.state.index + 1;
        if (index >= this.chunks.length) return this.stop();
        this.set({ index });
        this.say();
      },
      fail: (problem, detail) => {
        if (turn !== this.turn) return;
        this.halt();
        this.set({ status: "paused", problem, detail });
      },
    }, this.chunks[this.state.index + 1]);
  }
}

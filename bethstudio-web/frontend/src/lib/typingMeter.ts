// Medição da digitação (opcional, desligada por padrão; Configurações ›
// Terminais › Desempenho). Mede, na página:
//   tecla → envio      do keydown (event.timeStamp, inclui a espera do thread
//                      principal) até a tecla sair pelo WebSocket;
//   espera do eco      do envio até chegar a primeira tela nova daquele terminal;
//   eco → desenho      da chegada até o quadro em que ela foi desenhada;
// e o thread principal (tarefas longas, PerformanceObserver "longtask"), quanto
// cada terminal mandou de tela nos 2 s antes de cada pior caso, e telas
// puladas (chegou outra antes de desenhar). A cada minuto o resumo vai ao
// Studio (POST /api/typing-meter), que junta o lado Go e grava
// %APPDATA%\bethstudio\typing-latency.log.
//
// Desligada, cada gancho é um `if (!this.on) return`. Nunca guarda texto.

export const TYPING_METER_KEY = "bethstudio.typingMeter";
/** Tecla sem tela nova depois disto não conta (senha, seta no fim da linha). */
export const ECHO_GIVE_UP_MS = 3000;
/** keydown mais antigo que isto não é desta tecla (onData sem keydown: ditado, IME). */
const KEYDOWN_FRESH_MS = 1000;
const DUMP_WINDOW_MS = 2000;
const LONG_KEEP_MS = 15000;
const MAX_SAMPLES = 20000;
const WORST_KEEP = 5;
export const REPORT_EVERY_MS = 60_000;

export function readTypingMeterPref(): boolean {
  try {
    return window.localStorage.getItem(TYPING_METER_KEY) === "on";
  } catch {
    return false;
  }
}

export function writeTypingMeterPref(on: boolean) {
  try {
    if (on) window.localStorage.setItem(TYPING_METER_KEY, "on");
    else window.localStorage.removeItem(TYPING_METER_KEY);
  } catch {
    /* sem storage: vale só nesta sessão */
  }
}

export interface MeterStats {
  n: number;
  p50: number;
  p95: number;
  max: number;
}

export function stats(v: number[]): MeterStats {
  if (!v.length) return { n: 0, p50: 0, p95: 0, max: 0 };
  const s = [...v].sort((a, b) => a - b);
  const pick = (q: number) => s[Math.round((s.length - 1) * q)];
  return { n: s.length, p50: round(pick(0.5)), p95: round(pick(0.95)), max: round(s[s.length - 1]) };
}

const round = (v: number) => Math.round(v * 10) / 10;

export interface PaneDump {
  pane: number;
  bytes: number;
  screens: number;
}

export interface Worst {
  at: number;
  pane: number;
  total: number;
  input: number;
  wait: number;
  draw: number;
  long_ms: number;
  top: PaneDump[];
}

export interface PageSummary {
  window_s: number;
  keys: number;
  no_echo: number;
  total: MeterStats;
  input: MeterStats;
  wait: MeterStats;
  draw: MeterStats;
  long_count: number;
  long_ms: number;
  long_max: number;
  renderer: string;
  skipped: number;
  worst: Worst[];
}

interface Pending {
  key: number;
  sent: number;
  rx: number;
  rxSeq: number;
}

export class TypingMeter {
  on = false;
  now: () => number = () => performance.now();
  wall: () => number = () => Date.now();
  private start = 0;
  private pending = new Map<number, Pending>();
  private keydownAt = new Map<number, number>();
  private seq = new Map<number, number>();
  private seqOf = new WeakMap<object, number>();
  private total: number[] = [];
  private input: number[] = [];
  private wait: number[] = [];
  private draw: number[] = [];
  private keys = 0;
  private noEcho = 0;
  private skipped = 0;
  private longs: { start: number; dur: number }[] = [];
  private longCount = 0;
  private longMs = 0;
  private longMax = 0;
  private dumps = new Map<number, { t: number; b: number }[]>();
  private worst: Worst[] = [];

  setOn(on: boolean) {
    if (on === this.on) return;
    this.on = on;
    this.reset();
  }

  private reset() {
    this.start = this.now();
    this.pending.clear();
    this.keydownAt.clear();
    this.total = [];
    this.input = [];
    this.wait = [];
    this.draw = [];
    this.keys = 0;
    this.noEcho = 0;
    this.skipped = 0;
    this.longCount = 0;
    this.longMs = 0;
    this.longMax = 0;
    this.worst = [];
  }

  /** keydown no terminal; `ts` = event.timeStamp (mesma origem de performance.now). */
  keydown(pane: number, ts: number) {
    if (!this.on) return;
    this.keydownAt.set(pane, ts > 0 ? ts : this.now());
  }

  /** A tecla saiu pelo WebSocket. */
  sent(pane: number) {
    if (!this.on) return;
    const now = this.now();
    let key = this.keydownAt.get(pane) ?? now;
    this.keydownAt.delete(pane);
    if (now - key > KEYDOWN_FRESH_MS) key = now;
    this.keys++;
    // como a ponte (patch 0177): conta da primeira tecla ainda sem eco
    if (!this.pending.has(pane)) this.pending.set(pane, { key, sent: now, rx: 0, rxSeq: 0 });
  }

  /** Uma tela do terminal chegou (`t` = início do onmessage). */
  screen(pane: number, bytes: number, t: number, ev: object) {
    if (!this.on) return;
    const s = (this.seq.get(pane) ?? 0) + 1;
    this.seq.set(pane, s);
    this.seqOf.set(ev, s);
    let list = this.dumps.get(pane);
    if (!list) this.dumps.set(pane, (list = []));
    list.push({ t, b: bytes });
    while (list.length && t - list[0].t > DUMP_WINDOW_MS) list.shift();
    const p = this.pending.get(pane);
    if (p && !p.rx) {
      p.rx = t;
      p.rxSeq = s;
    }
  }

  /** Uma tela foi substituída por outra antes de ser desenhada. */
  skip() {
    if (this.on) this.skipped++;
  }

  /** A tela `ev` foi escrita no xterm e este é o quadro em que aparece. */
  painted(pane: number, ev: object) {
    if (!this.on) return;
    const p = this.pending.get(pane);
    if (!p || !p.rx) return;
    const s = this.seqOf.get(ev) ?? 0;
    if (s < p.rxSeq) return; // tela anterior ao eco
    this.pending.delete(pane);
    const now = this.now();
    const sample: Worst = {
      at: this.wall(),
      pane,
      total: round(now - p.key),
      input: round(p.sent - p.key),
      wait: round(p.rx - p.sent),
      draw: round(now - p.rx),
      long_ms: 0,
      top: [],
    };
    if (this.total.length < MAX_SAMPLES) {
      this.total.push(sample.total);
      this.input.push(sample.input);
      this.wait.push(sample.wait);
      this.draw.push(sample.draw);
    }
    const floor = this.worst.length < WORST_KEEP ? -1 : this.worst[this.worst.length - 1].total;
    if (sample.total > floor) {
      sample.long_ms = round(this.longOverlap(p.key, now));
      sample.top = this.topDumps(now, 3);
      this.worst.push(sample);
      this.worst.sort((a, b) => b.total - a.total);
      if (this.worst.length > WORST_KEEP) this.worst.length = WORST_KEEP;
    }
  }

  longTask(start: number, dur: number) {
    if (!this.on) return;
    this.longCount++;
    this.longMs += dur;
    if (dur > this.longMax) this.longMax = dur;
    this.longs.push({ start, dur });
    const cut = start - LONG_KEEP_MS;
    while (this.longs.length && this.longs[0].start < cut) this.longs.shift();
  }

  /** ms de tarefa longa dentro de [a, b]. */
  longOverlap(a: number, b: number): number {
    let sum = 0;
    for (const l of this.longs) {
      const s = Math.max(a, l.start);
      const e = Math.min(b, l.start + l.dur);
      if (e > s) sum += e - s;
    }
    return sum;
  }

  topDumps(now: number, n: number): PaneDump[] {
    const out: PaneDump[] = [];
    for (const [pane, list] of this.dumps) {
      let bytes = 0;
      let screens = 0;
      for (const d of list) {
        if (now - d.t <= DUMP_WINDOW_MS) {
          bytes += d.b;
          screens++;
        }
      }
      if (screens) out.push({ pane, bytes, screens });
    }
    out.sort((a, b) => b.bytes - a.bytes);
    return out.slice(0, n);
  }

  /** Resumo do período, e começa outro. */
  summary(renderer = ""): PageSummary {
    const now = this.now();
    let noEcho = this.noEcho;
    for (const [pane, p] of this.pending) {
      if (now - p.sent >= ECHO_GIVE_UP_MS) {
        this.pending.delete(pane);
        noEcho++;
      }
    }
    const out: PageSummary = {
      window_s: Math.round((now - this.start) / 1000),
      keys: this.keys,
      no_echo: noEcho,
      total: stats(this.total),
      input: stats(this.input),
      wait: stats(this.wait),
      draw: stats(this.draw),
      long_count: this.longCount,
      long_ms: round(this.longMs),
      long_max: round(this.longMax),
      renderer,
      skipped: this.skipped,
      worst: this.worst,
    };
    const pending = new Map(this.pending);
    this.reset();
    this.pending = pending; // teclas ainda à espera do eco seguem valendo
    return out;
  }
}

export const typingMeter = new TypingMeter();

/** Renderizadores dos terminais abertos, ex. "webgl×6, dom×2". */
export function rendererCounts(doc: Pick<Document, "querySelectorAll"> = document): string {
  const n = new Map<string, number>();
  doc.querySelectorAll("[data-renderer]").forEach((el) => {
    const r = el.getAttribute("data-renderer") ?? "?";
    n.set(r, (n.get(r) ?? 0) + 1);
  });
  return [...n].map(([r, c]) => `${r}×${c}`).join(", ");
}

type Post = (body: unknown) => Promise<unknown>;

let stopFn: (() => void) | null = null;

/** Liga ou desliga a medição nesta página (observador de tarefas longas e o envio a cada minuto). */
export function applyTypingMeter(on: boolean, post: Post) {
  stopFn?.();
  stopFn = null;
  typingMeter.setOn(on);
  void post({ on }).catch(() => {});
  if (!on) return;
  let obs: PerformanceObserver | null = null;
  try {
    obs = new PerformanceObserver((list) => {
      for (const e of list.getEntries()) typingMeter.longTask(e.startTime, e.duration);
    });
    obs.observe({ type: "longtask", buffered: false });
  } catch {
    obs = null; // navegador sem "longtask"
  }
  const timer = window.setInterval(() => {
    void post({ on: true, page: typingMeter.summary(rendererCounts()) }).catch(() => {});
  }, REPORT_EVERY_MS);
  stopFn = () => {
    window.clearInterval(timer);
    obs?.disconnect();
  };
}

/** Manda o resumo agora (botão "Gravar resumo agora"); devolve o texto que o Studio gravou. */
export async function flushTypingMeter(api: <T>(path: string, body?: unknown) => Promise<T>): Promise<string> {
  const r = await api<{ text?: string }>("/api/typing-meter", { on: true, page: typingMeter.summary(rendererCounts()) });
  return r.text ?? "";
}

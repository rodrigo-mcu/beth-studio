// O que a página conta ao Studio para o freeze.log e o events.log (page_event.go):
// laço de eventos parado, tarefa longa, WebSocket sem resposta, erro não tratado e
// pedido que falhou. Só tipos, números e nomes de erro: nunca conteúdo de terminal.
// Um Studio antigo responde 404 e nada aparece na tela.

export interface DiagEvent {
  kind: "laco" | "tarefa" | "ws_lento" | "ws_mudo" | "ws_caiu" | "ws_abriu" | "erro" | "fetch" | "ativo" | "ditado";
  start?: number;
  ms?: number;
  code?: number;
  pane?: number;
  bytes?: number;
  route?: string;
  name?: string;
  place?: string;
  msg?: string;
}

/** Laço parado: acima disto é parada. */
export const LOOP_STALL_MS = 1000;
const TICK_MS = 250;
/** Acima disto o PC dormiu ou a janela foi suspensa: não é travamento. */
const SUSPEND_MS = 120_000;

/**
 * Quanto o laço ficou parado entre dois toques do relógio (0 = normal). `steady` é
 * performance.now() e `wall` é Date.now(): se divergem, o PC dormiu ou o relógio foi acertado.
 */
export function loopStall(
  prev: { steady: number; wall: number; visible: boolean },
  now: { steady: number; wall: number; visible: boolean },
): number {
  if (!prev.visible || !now.visible) return 0;
  const steady = now.steady - prev.steady;
  const wall = now.wall - prev.wall;
  if (Math.abs(steady - wall) > 2000 || steady > SUSPEND_MS) return 0;
  const late = steady - TICK_MS;
  return late >= LOOP_STALL_MS ? Math.round(late) : 0;
}

/**
 * Quanto um quadro de desenho (requestAnimationFrame) demorou além do normal (0 = normal). Com o laço de
 * eventos vivo e o quadro atrasado, o travamento é de desenho (GPU/compositor), não de JavaScript.
 */
export function frameStall(
  req: { steady: number; wall: number; visible: boolean },
  fired: { steady: number; wall: number; visible: boolean },
): number {
  if (!req.visible || !fired.visible) return 0;
  const steady = fired.steady - req.steady;
  const wall = fired.wall - req.wall;
  if (Math.abs(steady - wall) > 2000 || steady > SUSPEND_MS) return 0;
  return steady >= LOOP_STALL_MS ? Math.round(steady) : 0;
}

/** Teto por minuto: uma enxurrada de erros não vira uma enxurrada de pedidos. */
export class EventBudget {
  private recent: number[] = [];
  private max: number;
  constructor(max: number) {
    this.max = max;
  }
  take(now: number): boolean {
    this.recent = this.recent.filter((t) => now - t < 60_000);
    if (this.recent.length >= this.max) return false;
    this.recent.push(now);
    return true;
  }
}

/** Arquivo:linha:coluna do primeiro quadro da pilha, sem endereço nem query. */
export function errorPlace(stack: string | undefined): string {
  const m = /([A-Za-z0-9_.-]+\.(?:js|ts|tsx))(?:\?[^:\s)]*)?:(\d+):(\d+)/.exec(stack ?? "");
  return m ? `${m[1]}:${m[2]}:${m[3]}` : "";
}

/** A rota de um pedido (sem endereço e sem query); "" = não é da API do Studio. */
export function fetchRoute(input: unknown): string {
  const raw = typeof input === "string" ? input : input instanceof URL ? input.href : ((input as { url?: string })?.url ?? "");
  const m = /(\/api\/[^?#]*)/.exec(raw);
  return m && !m[1].startsWith("/api/log") ? m[1] : "";
}

type Sender = (body: { events: (DiagEvent & { mode: string })[] }) => Promise<unknown>;

const queue: (DiagEvent & { mode: string })[] = [];
const budget = new EventBudget(60);
let sender: Sender | null = null;
let timer = 0;
let mode = "main";

export function setDiagSender(fn: Sender): void {
  sender = fn;
  schedule();
}

function schedule(): void {
  if (!sender || timer || queue.length === 0) return;
  timer = window.setTimeout(() => {
    timer = 0;
    const events = queue.splice(0, 40);
    void sender?.({ events }).catch(() => undefined);
    schedule();
  }, 1000);
}

export function reportDiag(e: DiagEvent): void {
  if (typeof window === "undefined" || queue.length >= 40 || !budget.take(Date.now())) return;
  queue.push({ ...e, mode });
  schedule();
}

/** Uma vez por página, antes de tudo (main.tsx). */
export function installDiagWatch(pageMode: string): void {
  mode = pageMode || "main";
  const visible = () => document.visibilityState === "visible";
  const sample = () => ({ steady: performance.now(), wall: Date.now(), visible: visible() });
  let prev = sample();
  // escondida no meio do intervalo: aquela volta não conta
  let frame = 0; // quadro pedido e ainda não desenhado (0 = nenhum)
  document.addEventListener("visibilitychange", () => {
    prev = { ...sample(), visible: false };
  });
  window.setInterval(() => {
    const now = sample();
    const ms = loopStall(prev, now);
    if (ms) reportDiag({ kind: "laco", start: now.wall - ms, ms });
    prev = now;
    // um quadro por vez: sem custo de 60 toques por segundo. Atrasado com o laço vivo = parada de desenho
    if (!frame && now.visible && typeof requestAnimationFrame === "function") {
      const asked = now;
      frame = requestAnimationFrame(() => {
        frame = 0;
        const late = frameStall(asked, sample());
        if (late) reportDiag({ kind: "tarefa", start: asked.wall, ms: late, name: "quadro" });
      });
    }
  }, TICK_MS);
  try {
    new PerformanceObserver((list) => {
      for (const t of list.getEntries()) {
        if (t.duration >= LOOP_STALL_MS)
          reportDiag({ kind: "tarefa", start: Math.round(performance.timeOrigin + t.startTime), ms: Math.round(t.duration), name: t.name });
      }
    }).observe({ type: "longtask" });
  } catch {
    /* WebKit não tem longtask */
  }
  const seen = new Map<string, number>();
  const note = (err: unknown, stack?: string) => {
    const e = err as { name?: string; message?: string; stack?: string } | null;
    const place = errorPlace(e?.stack ?? stack);
    const name = String(e?.name ?? "Error").replace(/[^A-Za-z]/g, "").slice(0, 40);
    // o mesmo erro repetido: uma vez por minuto
    const key = name + place;
    const now = Date.now();
    if (now - (seen.get(key) ?? 0) < 60_000) return;
    if (seen.size > 100) seen.clear();
    seen.set(key, now);
    reportDiag({ kind: "erro", name, place, msg: String(e?.message ?? "").slice(0, 300) });
  };
  window.addEventListener("error", (e) => {
    // aviso benigno do navegador, muito frequente
    if (/ResizeObserver loop/.test(e.message)) return;
    note(e.error ?? { name: "Error", message: e.message }, `${e.filename}:${e.lineno}:${e.colno}`);
  });
  window.addEventListener("unhandledrejection", (e) => note((e as PromiseRejectionEvent).reason));
  const realFetch = window.fetch.bind(window);
  window.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
    const start = Date.now();
    const p = realFetch(input, init);
    const route = fetchRoute(input);
    if (route) {
      p.then(
        (r) => {
          if (r.status >= 400) reportDiag({ kind: "fetch", route, code: r.status, ms: Date.now() - start });
        },
        (e) => {
          if ((e as { name?: string })?.name !== "AbortError") reportDiag({ kind: "fetch", route, code: 0, ms: Date.now() - start });
        },
      );
    }
    return p;
  };
}

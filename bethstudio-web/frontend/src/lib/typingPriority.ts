// Prioridade da digitação na página (sem mudar o que se vê):
//   - o terminal em que se acabou de digitar escreve a tela na hora;
//   - enquanto se digita, os outros terminais visíveis escrevem no máximo a
//     cada OTHERS_WHILE_TYPING_MS (o resto do tempo, a cada quadro, como antes);
//   - quem só observa a tela (fase do agente, avisos de cota) recebe no máximo
//     uma tela a cada SCREEN_WATCH_MS por terminal (throttleLatest).

/** Tecla neste terminal há menos disto: a tela dele vai direto ao xterm. */
export const TYPING_HERE_MS = 1000;
/** Tecla em qualquer terminal há menos disto: os outros cedem a vez. */
export const TYPING_ACTIVE_MS = 2000;
export const OTHERS_WHILE_TYPING_MS = 100;
/** Observadores de tela que não desenham (fase do agente, cota). */
export const SCREEN_WATCH_MS = 250;

let lastTypedAt = -Infinity;

/** Uma tecla saiu para algum terminal. */
export function noteTyping(now = Date.now()) {
  lastTypedAt = now;
}

export function typingElsewhere(now = Date.now()): boolean {
  return now - lastTypedAt < TYPING_ACTIVE_MS;
}

/** Quanto um terminal que não recebe as teclas espera antes de escrever a próxima tela. */
export function othersWait(typing: boolean, sinceLastWriteMs: number): number {
  return typing ? Math.max(0, Math.ceil(OTHERS_WHILE_TYPING_MS - sinceLastWriteMs)) : 0;
}

export interface Clock {
  now(): number;
  set(f: () => void, ms: number): unknown;
  clear(h: unknown): void;
}

const realClock: Clock = {
  now: () => Date.now(),
  set: (f, ms) => setTimeout(f, ms),
  clear: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
};

/**
 * Entrega no máximo um valor a cada `ms`: o primeiro na hora; os que chegam
 * antes do prazo viram um só (o mais recente), entregue ao fim do intervalo.
 */
export function throttleLatest<T>(fn: (v: T) => void, ms: number, clock: Clock = realClock) {
  let last = -Infinity;
  let pending: { v: T } | null = null;
  let timer: unknown = null;
  const fire = () => {
    timer = null;
    if (!pending) return;
    const v = pending.v;
    pending = null;
    last = clock.now();
    fn(v);
  };
  return {
    push(v: T) {
      const now = clock.now();
      if (timer === null && now - last >= ms) {
        last = now;
        fn(v);
        return;
      }
      pending = { v };
      if (timer === null) timer = clock.set(fire, Math.max(0, ms - (now - last)));
    },
    cancel() {
      if (timer !== null) clock.clear(timer);
      timer = null;
      pending = null;
    },
  };
}

/** Ouve as telas de `paneId` sem desenhar: no máximo uma a cada `ms` (a mais recente). */
export function onScreenThrottled<T>(
  src: { onScreen(paneId: number, fn: (s: T) => void): () => void },
  paneId: number,
  fn: (s: T) => void,
  ms = SCREEN_WATCH_MS,
): () => void {
  const t = throttleLatest(fn, ms);
  const stop = src.onScreen(paneId, (s) => t.push(s));
  return () => {
    stop();
    t.cancel();
  };
}

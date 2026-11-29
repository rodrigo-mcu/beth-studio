// Gravação da organização das abas (POST /api/layout) com novas tentativas em
// erro de rede. Num aperto de memória do PC o fetch falha ("Failed to fetch")
// com o Studio no ar; o aviso só aparece se todas as tentativas falharem, e
// cada tentativa grava a organização MAIS RECENTE, nunca uma antiga.
// Testado em tests/layoutSave.test.ts.

/** Espera antes de cada nova tentativa (ms). */
export const LAYOUT_RETRY_DELAYS = [1000, 3000, 10000];

/** Erro de rede (o pedido nem chegou ao servidor), e não uma resposta de erro do servidor. */
export function isNetworkError(e: unknown): boolean {
  if (!e || typeof e !== "object") return false;
  if ("status" in e && (e as { status?: unknown }).status !== undefined) return false; // o servidor respondeu
  if (e instanceof TypeError) return true;
  const msg = e instanceof Error ? e.message : "";
  return /failed to fetch|networkerror|load failed|network request failed/i.test(msg);
}

export interface LayoutSaverDeps<L, R> {
  send: (layout: L) => Promise<R>;
  /** gravou; `last` = não há outra gravação em andamento nem esperando */
  onSaved: (r: R, last: boolean) => void;
  onError: (message: string) => void;
  /** ficou sem nada pendente sem passar por onSaved(…, true) nem onError */
  onSettled?: () => void;
  delays?: number[];
  setTimer?: (f: () => void, ms: number) => unknown;
  clearTimer?: (t: unknown) => void;
}

export interface LayoutSaver<L> {
  save: (layout: L) => void;
  /** há gravação em andamento ou nova tentativa marcada */
  busy: () => boolean;
  /** para as novas tentativas (ao desmontar) */
  dispose: () => void;
}

export function createLayoutSaver<L, R>(deps: LayoutSaverDeps<L, R>): LayoutSaver<L> {
  const delays = deps.delays ?? LAYOUT_RETRY_DELAYS;
  const setTimer = deps.setTimer ?? ((f: () => void, ms: number) => setTimeout(f, ms));
  const clearTimer = deps.clearTimer ?? ((t: unknown) => clearTimeout(t as ReturnType<typeof setTimeout>));
  let latest: L | undefined;
  let latestGen = 0; // número da organização mais recente pedida
  let savedGen = 0; // a mais recente que o servidor confirmou
  let inFlight = 0;
  let retryTimer: unknown = null;
  let attempt = 0; // novas tentativas já feitas na falha atual
  let disposed = false;

  const settled = () => inFlight === 0 && retryTimer === null;

  const attemptSave = (gen: number) => {
    const layout = latest as L;
    inFlight++;
    deps.send(layout).then(
      (r) => {
        inFlight--;
        if (gen > savedGen) savedGen = gen;
        if (savedGen >= latestGen && retryTimer !== null) {
          // uma gravação mais nova já passou: a nova tentativa não precisa mais
          clearTimer(retryTimer);
          retryTimer = null;
        }
        if (savedGen >= latestGen) attempt = 0;
        deps.onSaved(r, settled());
      },
      (e: unknown) => {
        inFlight--;
        if (disposed) return;
        if (gen <= savedGen) {
          // uma mais nova já foi gravada
          if (settled()) deps.onSettled?.();
          return;
        }
        if (!isNetworkError(e)) {
          deps.onError(`Não foi possível salvar a organização: ${e instanceof Error ? e.message : String(e)}`);
          return;
        }
        if (retryTimer !== null) return; // já há uma nova tentativa marcada (ela leva a mais recente)
        if (attempt >= delays.length) {
          attempt = 0;
          deps.onError(`Não foi possível salvar a organização: ${e instanceof Error ? e.message : String(e)}`);
          return;
        }
        const wait = delays[attempt++];
        retryTimer = setTimer(() => {
          retryTimer = null;
          if (disposed) return;
          if (savedGen >= latestGen) {
            if (settled()) deps.onSettled?.();
            return;
          }
          attemptSave(latestGen); // sempre a mais recente
        }, wait);
      },
    );
  };

  return {
    save(layout: L) {
      latest = layout;
      latestGen++;
      if (retryTimer !== null) return; // a nova tentativa marcada levará esta, a mais recente
      attemptSave(latestGen);
    },
    busy: () => !settled(),
    dispose() {
      disposed = true;
      if (retryTimer !== null) clearTimer(retryTimer);
      retryTimer = null;
    },
  };
}

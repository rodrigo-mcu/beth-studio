import { useSyncExternalStore } from "react";

/**
 * Destaque da aba selecionada (Configurações > Aparência): "strong" (padrão,
 * decisão do Rodrigo em 2026-12-23: a aba ativa quase sumia no tema claro) dá
 * um tom leve da cor do tema e uma linha no topo (index.css, bt-tabs-strong);
 * "soft" é o visual de antes, só o contorno. Vale só neste computador.
 */
export type TabHighlight = "soft" | "strong";
export const TAB_HIGHLIGHT_KEY = "bethstudio.tabHighlight";
const EVT = "bethstudio:tabhighlight";

export function parseTabHighlight(v: string | null | undefined): TabHighlight {
  return v === "soft" ? "soft" : "strong";
}

// Sem armazenamento, a escolha vale até recarregar.
let fallback: TabHighlight = "strong";

function read(): TabHighlight {
  try {
    return parseTabHighlight(localStorage.getItem(TAB_HIGHLIGHT_KEY));
  } catch {
    return fallback;
  }
}

export function saveTabHighlight(v: TabHighlight) {
  fallback = v;
  try {
    localStorage.setItem(TAB_HIGHLIGHT_KEY, v);
  } catch {
    /* fica em fallback */
  }
  window.dispatchEvent(new Event(EVT));
}

function subscribe(cb: () => void) {
  window.addEventListener(EVT, cb);
  window.addEventListener("storage", cb);
  return () => {
    window.removeEventListener(EVT, cb);
    window.removeEventListener("storage", cb);
  };
}

export const useTabHighlight = (): TabHighlight => useSyncExternalStore(subscribe, read);

// Ligação do "Comentar mudanças" com o navegador: opção (desligada por padrão) e comentários
// guardados em localStorage, para sobreviver ao reinício. A lógica pura está em diffComments.ts.
import { useCallback, useEffect, useState } from "react";
import { parseStore, type CommentStore } from "./diffComments.ts";

const KEY = "bethstudio-diff-comments";
const ON = "bethstudio-diff-comments-on";
const EVT = "bt-diff-comments";

const ls = (): Storage | null => {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
};

export const diffCommentsEnabled = (): boolean => ls()?.getItem(ON) === "1";

export function setDiffCommentsEnabled(on: boolean) {
  try {
    ls()?.setItem(ON, on ? "1" : "0");
  } catch {
    /* sem armazenamento: a opção só vale até recarregar */
  }
  window.dispatchEvent(new Event(EVT));
}

export const loadComments = (): CommentStore => parseStore(ls()?.getItem(KEY));

function saveComments(s: CommentStore) {
  try {
    ls()?.setItem(KEY, JSON.stringify(s));
  } catch {
    /* cheio ou bloqueado */
  }
  window.dispatchEvent(new Event(EVT));
}

/** Opção + comentários, atualizados quando outro painel (ou aba) muda. */
export function useDiffComments(): { enabled: boolean; store: CommentStore; update: (f: (s: CommentStore) => CommentStore) => void } {
  const [enabled, setEnabled] = useState(diffCommentsEnabled);
  const [store, setStore] = useState(loadComments);
  useEffect(() => {
    const sync = () => {
      setEnabled(diffCommentsEnabled());
      setStore(loadComments());
    };
    window.addEventListener(EVT, sync);
    window.addEventListener("storage", sync);
    return () => {
      window.removeEventListener(EVT, sync);
      window.removeEventListener("storage", sync);
    };
  }, []);
  const update = useCallback((f: (s: CommentStore) => CommentStore) => saveComments(f(loadComments())), []);
  return { enabled, store, update };
}

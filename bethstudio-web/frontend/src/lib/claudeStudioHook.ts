// Os terminais abertos no perfil do Claude Studio: uma consulta só, dividida entre todos os
// terminais da tela, parada com a janela escondida e fora do PC.
import { useEffect, useSyncExternalStore } from "react";
import type { Connection } from "./connection";
import { isRemote } from "./remote";
import type { CstPanesView } from "./claudeStudio";
import { isSettingsWindow } from "./settingsWindow";

const EVERY_MS = 20_000;
let view: CstPanesView | null = null;
let raw = "";
let users = 0;
let timer = 0;
let reread = () => {};
const subs = new Set<() => void>();

function read(conn: Connection) {
  if (document.visibilityState === "hidden") return;
  conn
    .api<CstPanesView>("/api/claude-studio/panes")
    .then((v) => {
      const s = JSON.stringify(v);
      if (s === raw) return;
      raw = s;
      view = v;
      subs.forEach((f) => f());
    })
    .catch(() => undefined); // Studio antigo ou sem conexão: o seletor só não aparece
}

/** A janela separada de Configurações trocou o provedor: os seletores do Studio releem. */
export const CST_CHANGED = "beth-cst-changed";

export const cstRefresh = (conn: Connection) => {
  read(conn);
  if (isSettingsWindow()) window.dispatchEvent(new Event(CST_CHANGED));
};

const subscribe = (f: () => void) => {
  subs.add(f);
  return () => void subs.delete(f);
};

export function useCstPanes(conn: Connection): CstPanesView | null {
  useEffect(() => {
    if (isRemote()) return;
    if (users++ === 0) {
      read(conn);
      timer = window.setInterval(() => read(conn), EVERY_MS);
      reread = () => read(conn);
      window.addEventListener(CST_CHANGED, reread);
    }
    return () => {
      if (--users > 0) return;
      window.clearInterval(timer);
      window.removeEventListener(CST_CHANGED, reread);
    };
  }, [conn]);
  return useSyncExternalStore(subscribe, () => view);
}

/** Pede ao App para abrir Configurações > Claude Studio. */
export const OPEN_CLAUDE_STUDIO = "beth-open-claude-studio";
export const openClaudeStudio = () => window.dispatchEvent(new Event(OPEN_CLAUDE_STUDIO));

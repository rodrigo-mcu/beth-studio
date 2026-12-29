// Janela sem a barra de titulo nativa (so' na janela do app, WebView2): a
// barra de abas vira a barra de titulo. As acoes vao para o Go por
// window.chrome.webview.postMessage("win:...") (winframe_windows.go) e o Go
// avisa o estado (maximizada, ativa) por window.__bethstudioWin(max, active).

import { useEffect, useState } from "react";

declare global {
  interface Window {
    __bethstudioFrameless?: boolean;
    __bethstudioWin?: (max: boolean, active: boolean) => void;
    chrome?: { webview?: { postMessage: (m: string) => void } };
    webkit?: { messageHandlers?: { bethMenu?: { postMessage: (v: string) => void } } };
  }
}

export type WinCommand =
  | "drag"
  | "toggle"
  | "min"
  | "close"
  | "state"
  | "resize:top"
  | "resize:topleft"
  | "resize:topright"
  | "allow-front"
  | "acrylic:1"
  | "acrylic:0";

/** Estamos na janela propria sem moldura? (no navegador comum/celular: nao) */
export function isFrameless(): boolean {
  return typeof window !== "undefined" && !!window.__bethstudioFrameless && !!window.chrome?.webview;
}

/** Studio no Windows (WebView2): Acrylic da barra lateral. */
export function isWinAcrylicHost(): boolean {
  return isFrameless() && !isMacOS();
}

/** macOS (Studio nativo ou página no Safari/Chrome do Mac). */
export function isMacOS(): boolean {
  if (typeof navigator === "undefined") return false;
  const p = navigator.platform || "";
  const ua = navigator.userAgent || "";
  // platform ainda costuma ser "MacIntel"; em builds novos pode vir vazio —
  // o userAgent continua com "Mac OS X".
  return /Mac|iPhone|iPad|iPod/.test(p) || /Mac OS X|Macintosh/.test(ua);
}

/** Rótulo do microfone padrão do sistema (Mac vs Windows). */
export function defaultMicLabel(): string {
  return isMacOS() ? "Padrão do Mac" : "Padrão do Windows";
}

/**
 * macOS: a janela nativa esconde a barra de título e a página desenha as
 * abas no lugar dela. Windows continua com a barra do sistema.
 */
export function isMacTitlebar(): boolean {
  return isMacOS() && !isFrameless();
}

/** Arrasta a janela do macOS a partir da faixa de abas. */
export function dragMacWindow() {
  const w = window as unknown as { webkit?: { messageHandlers?: { bethDrag?: { postMessage: (v: string) => void } } } };
  w.webkit?.messageHandlers?.bethDrag?.postMessage("drag");
}

/** Duplo clique na topbar: maximiza ou restaura, como nas outras janelas do macOS. */
export function zoomMacWindow() {
  const w = window as unknown as { webkit?: { messageHandlers?: { bethDrag?: { postMessage: (v: string) => void } } } };
  w.webkit?.messageHandlers?.bethDrag?.postMessage("zoom");
}

export function winCommand(c: WinCommand) {
  window.chrome?.webview?.postMessage(`win:${c}`);
}

export interface WinState {
  max: boolean;
  active: boolean;
}

// Estado compartilhado (varios componentes usam; o Go chama uma funcao so').
let current: WinState = { max: false, active: true };
const listeners = new Set<(s: WinState) => void>();
let hooked = false;

function hookOnce() {
  if (hooked || !isFrameless()) return;
  hooked = true;
  window.__bethstudioWin = (max, active) => {
    current = { max, active };
    listeners.forEach((l) => l(current));
  };
  winCommand("state");
}

/** Estado da janela (atualizado pelo Go). */
export function useWindowState(): WinState {
  const [s, setS] = useState<WinState>(current);
  useEffect(() => {
    hookOnce();
    listeners.add(setS);
    setS(current);
    return () => {
      listeners.delete(setS);
    };
  }, []);
  return s;
}

/**
 * mousedown numa area de arraste: so' botao esquerdo, e nunca a partir de
 * um controle (botao/aba/campo) dentro dela.
 */
export function startDrag(e: { button: number; target: EventTarget | null; currentTarget: EventTarget | null; detail: number }) {
  if (!isFrameless() || e.button !== 0 || e.detail > 1) return;
  if (e.target !== e.currentTarget && (e.target as Element | null)?.closest?.("button,input,[data-no-drag],[draggable=true]")) return;
  winCommand("drag");
}

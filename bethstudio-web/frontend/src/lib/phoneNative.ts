// A página do celular dentro do app nativo (bethstudio-mobile, WebView). Sem React, testado em
// tests/phoneNative.test.ts.
//
// Regra: um microfone só. No navegador comum, o microfone é o da página (Composer). Dentro do
// app, o microfone é o nativo (grava em arquivo, continua com a tela apagada e tem fila de envio
// persistente), mas fica no mesmo lugar de sempre, embaixo, junto ao campo de digitar:
//
//  - app que avisa que leva o microfone para a página (window.__bethAppMic, injetado antes da
//    página carregar): o botão da página vira o do app. Tocar manda {beth:"mic"} ao app, e o app
//    devolve o estado da gravação pelo evento "bethapp:rec". A página avisa {beth:"mic-ready"}
//    para o app tirar o microfone da barra de cima.
//  - app antigo (só tem window.ReactNativeWebView, com o microfone na barra de cima): a página
//    esconde o seu, para não ficarem dois.

export type MicMode = "web" | "native" | "none";

export interface NativeWindow {
  ReactNativeWebView?: { postMessage(msg: string): void };
  __bethAppMic?: unknown;
  __bethAppRec?: unknown;
}

function win(w?: NativeWindow | null): NativeWindow | null {
  if (w !== undefined) return w;
  return typeof window === "undefined" ? null : (window as unknown as NativeWindow);
}

export function micMode(w?: NativeWindow | null): MicMode {
  const x = win(w);
  if (!x?.ReactNativeWebView || typeof x.ReactNativeWebView.postMessage !== "function") return "web";
  return x.__bethAppMic === true ? "native" : "none";
}

function post(msg: object, w?: NativeWindow | null): boolean {
  const x = win(w);
  try {
    x?.ReactNativeWebView?.postMessage(JSON.stringify(msg));
    return !!x?.ReactNativeWebView;
  } catch {
    return false;
  }
}

/** Liga ou para a gravação do app (o app pergunta da privacidade na primeira vez). */
export function toggleNativeMic(w?: NativeWindow | null): boolean {
  return post({ beth: "mic" }, w);
}

/** Avisa o app que a página mostra o microfone dele: o app tira o da barra de cima. */
export function announceNativeMic(w?: NativeWindow | null): void {
  if (micMode(w) === "native") post({ beth: "mic-ready" }, w);
}

/** Gravação do app em andamento (o app põe window.__bethAppRec e dispara "bethapp:rec"). */
export function nativeRecording(w?: NativeWindow | null): boolean {
  return win(w)?.__bethAppRec === true;
}

export const NATIVE_REC_EVENT = "bethapp:rec";

// --- Uma tarja só (2026-12-10) ----------------------------------------------------------------
//
// O app novo injeta window.__bethAppMenu = true antes da página carregar: "posso tirar a minha
// barra de cima se você levar o meu menu". A página então:
//  - põe no seu menu ⋮ os itens do app (Áudios e textos, Trocar servidor ou senha), que mandam
//    {beth:"takes"} e {beth:"server"} ao app;
//  - mostra a fila de envio do app (window.__bethAppQueue, evento "bethapp:queue") num selo;
//  - avisa {beth:"caps", menu, bg}: menu=true quando a tela tem o ⋮ (o app esconde a barra),
//    menu=false nas telas sem ⋮ (entrar, PC desconectado): o app mostra a barra dele. bg é a cor
//    do topo da página, para o app pintar a faixa do relógio/notch com ela.
// App antigo (sem __bethAppMenu): nada disso aparece e a barra dele fica, como antes.
// Página antiga (não manda "caps"): o app novo mostra a barra dele depois de carregar.

export interface NativeQueue {
  /** áudios e textos ainda na lista do app */
  waiting: number;
  /** quantos deles falharam */
  failed: number;
  /** quantos já viraram texto */
  ready: number;
}

export interface NativeMenuWindow extends NativeWindow {
  __bethAppMenu?: unknown;
  __bethAppQueue?: unknown;
}

const EMPTY_QUEUE: NativeQueue = { waiting: 0, failed: 0, ready: 0 };

/** O app leva o menu dele para o ⋮ da página (e tira a barra de cima). */
export function nativeMenu(w?: NativeMenuWindow | null): boolean {
  const x = win(w) as NativeMenuWindow | null;
  return !!x?.ReactNativeWebView && typeof x.ReactNativeWebView.postMessage === "function" && x.__bethAppMenu === true;
}

function count(v: unknown): number {
  return typeof v === "number" && Number.isFinite(v) && v > 0 ? Math.floor(v) : 0;
}

/** Fila de envio do app, só com números válidos. */
export function nativeQueue(w?: NativeMenuWindow | null): NativeQueue {
  const x = win(w) as NativeMenuWindow | null;
  const q = x?.__bethAppQueue;
  if (!nativeMenu(x) || !q || typeof q !== "object") return EMPTY_QUEUE;
  const o = q as Record<string, unknown>;
  return { waiting: count(o.waiting), failed: count(o.failed), ready: count(o.ready) };
}

export const NATIVE_QUEUE_EVENT = "bethapp:queue";

let lastMenu: boolean | null = null;

/**
 * Diz ao app se esta tela tem o ⋮ com o menu dele (menu=false: o app mostra a barra dele) e a
 * cor do topo. Sem menu não informado, repete o último (troca de tema).
 */
export function announceCaps(menu: boolean | null, bg: string, w?: NativeMenuWindow | null): boolean {
  if (menu !== null) lastMenu = menu;
  if (lastMenu === null || !nativeMenu(w)) return false;
  return post({ beth: "caps", menu: lastMenu, bg }, w);
}

/** Abre a lista nativa de áudios e textos. */
export function openNativeTakes(w?: NativeMenuWindow | null): boolean {
  return nativeMenu(w) && post({ beth: "takes" }, w);
}

/** Pede ao app para trocar o servidor ou a senha (o app confirma antes). */
export function openNativeServer(w?: NativeMenuWindow | null): boolean {
  return nativeMenu(w) && post({ beth: "server" }, w);
}

/** Só para os testes: esquece o último estado anunciado. */
export function resetCapsForTest(): void {
  lastMenu = null;
}

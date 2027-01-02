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

import type { NativeVoice, NativeVoicePhase } from "../shared/voiceStatus.ts";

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
let capsTheme: string | null = null;

/** Tema escolhido nesta página (auto, light, dark ou um extra): vai junto no "caps" para a lista nativa seguir. */
export function setCapsTheme(theme: string | null): void {
  capsTheme = theme && /^[a-z][a-z0-9-]{0,31}$/.test(theme) ? theme : null;
}

/**
 * Diz ao app se esta tela tem o ⋮ com o menu dele (menu=false: o app mostra a barra dele) e a
 * cor do topo. Sem menu não informado, repete o último (troca de tema).
 */
export function announceCaps(menu: boolean | null, bg: string, w?: NativeMenuWindow | null): boolean {
  if (menu !== null) lastMenu = menu;
  if (lastMenu === null || !nativeMenu(w)) return false;
  return post(capsTheme ? { beth: "caps", menu: lastMenu, bg, theme: capsTheme } : { beth: "caps", menu: lastMenu, bg }, w);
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
  capsTheme = null;
}

// --- Lista nativa (app 1.1, 2026-12-13) ---------------------------------------------------------
//
// O app passa a ter a lista de terminais em tela nativa (bethstudio-mobile/src/phone). Ao tocar num
// terminal, abre esta página já nele: a URL leva #pane=<id> (ou #launch para "Abrir agente", #grid
// para a grade, #painel para o Painel) e o app injeta window.__bethAppList = true. Aí:
//  - a página abre direto aquele terminal (sem mostrar a lista dela antes);
//  - o Voltar do terminal aberto assim manda {beth:"list"}: o app volta para a lista nativa.
// Só vale dentro do app (window.ReactNativeWebView): no navegador, o # é ignorado e nada muda (menos o
// #painel, que abre o Painel também lá).

export interface NativeListWindow extends NativeMenuWindow {
  __bethAppList?: unknown;
}

export interface AppStart {
  pane: number | null;
  launch: boolean;
  grid: boolean;
  /** o Painel ("#painel"): vale também no navegador */
  panel: boolean;
}

const NO_START: AppStart = { pane: null, launch: false, grid: false, panel: false };

/** O app tem a lista nativa (o Voltar da página volta para ela). */
export function nativeList(w?: NativeListWindow | null): boolean {
  const x = win(w) as NativeListWindow | null;
  return !!x?.ReactNativeWebView && typeof x.ReactNativeWebView.postMessage === "function" && x.__bethAppList === true;
}

/** O que a página abre primeiro, pelo # que o app pôs na URL. Fora do app, só o #painel. */
export function appStart(hash: string, w?: NativeListWindow | null): AppStart {
  const x = win(w) as NativeListWindow | null;
  const h = hash.replace(/^#/, "");
  if (h === "painel") return { ...NO_START, panel: true };
  if (!x?.ReactNativeWebView) return NO_START;
  const m = /^pane=(\d{1,9})$/.exec(h);
  if (m) return { ...NO_START, pane: Number(m[1]) };
  if (h === "launch") return { ...NO_START, launch: true };
  if (h === "grid") return { ...NO_START, grid: true };
  return NO_START;
}

/** Volta para a lista nativa do app. false = app sem lista nativa (a página volta para a dela). */
export function backToNativeList(w?: NativeListWindow | null): boolean {
  return nativeList(w) && post({ beth: "list" }, w);
}

// --- Voz do app na página (2026-12-13) ----------------------------------------------------------
//
// Antes, depois de parar a gravação do app nada aparecia na página até o texto cair no campo (e,
// se falhasse, só ia para a lista do app). Agora:
//  - a página avisa {beth:"voice-ui"}: sabe mostrar o estado da voz do app e receber o texto;
//  - o app põe window.__bethAppVoice ({id, phase, ...} ou null) e dispara "bethapp:voice" a cada
//    mudança do áudio que acabou de ser gravado: transcrevendo, esperando a rede, falhou, cancelado;
//  - o texto pronto chega pelo evento "bethapp:text" (detail {id, text, taken}): quem o pega marca
//    taken=true e o põe na caixa (com a correção, se ligada no PC). O app confirma pelo taken.
//  - os botões da página mandam {beth:"voice-cancel"|"voice-retry"|"voice-discard", id}.
// App antigo: nada disso existe e a página fica como antes.

export type { NativeVoice, NativeVoicePhase };

export interface NativeVoiceWindow extends NativeWindow {
  __bethAppVoice?: unknown;
}

const VOICE_PHASES: readonly NativeVoicePhase[] = ["transcribing", "waiting", "offline", "failed", "canceled"];
const TAKE_ID = /^[A-Za-z0-9-]{1,64}$/;

function num(v: unknown): number | undefined {
  return typeof v === "number" && Number.isFinite(v) && v >= 0 ? v : undefined;
}

/** Estado da voz do app, só com campos válidos (null = nada a mostrar). */
export function nativeVoice(w?: NativeVoiceWindow | null): NativeVoice | null {
  const x = win(w) as NativeVoiceWindow | null;
  const v = x?.__bethAppVoice;
  if (!x?.ReactNativeWebView || !v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  if (typeof o.id !== "string" || !TAKE_ID.test(o.id) || !VOICE_PHASES.includes(o.phase as NativeVoicePhase)) return null;
  const out: NativeVoice = { id: o.id, phase: o.phase as NativeVoicePhase };
  const part = num(o.part);
  const parts = num(o.parts);
  if (part && parts && parts > 1 && part <= parts) {
    out.part = Math.floor(part);
    out.parts = Math.floor(parts);
  }
  const retryAt = num(o.retryAt);
  if (retryAt) out.retryAt = retryAt;
  const attempt = num(o.attempt);
  if (attempt) out.attempt = Math.floor(attempt);
  if (typeof o.error === "string" && o.error.trim()) out.error = o.error.trim().slice(0, 300);
  return out;
}

export const NATIVE_VOICE_EVENT = "bethapp:voice";
export const NATIVE_TEXT_EVENT = "bethapp:text";

/** Avisa o app que esta página mostra o estado da voz dele e recebe o texto pelo evento. */
export function announceNativeVoice(w?: NativeWindow | null): void {
  if (micMode(w) === "native") post({ beth: "voice-ui" }, w);
}

/** Botões do estado da voz do app: cancelar a transcrição, tentar de novo, descartar o áudio. */
export function nativeVoiceAction(action: "cancel" | "retry" | "discard", id: string, w?: NativeWindow | null): boolean {
  if (micMode(w) !== "native" || !TAKE_ID.test(id)) return false;
  return post({ beth: `voice-${action}`, id }, w);
}

export interface NativeText {
  id: string;
  text: string;
  taken?: boolean;
}

/**
 * Pega o texto que o app mandou (evento "bethapp:text"). Devolve o texto só para o primeiro que
 * pedir, e marca taken=true para o app saber que entrou na caixa. Lixo ou já pego: null.
 */
export function takeNativeText(detail: unknown): string | null {
  if (!detail || typeof detail !== "object") return null;
  const d = detail as NativeText;
  if (d.taken || typeof d.text !== "string" || typeof d.id !== "string") return null;
  const text = d.text.trim();
  if (!text) return null;
  d.taken = true;
  return text;
}

// --- Gravação em tela cheia (2026-12-24) --------------------------------------------------------
//
// A página mostra a gravação do app em tela cheia (src/phone/VoiceSheet.tsx). Com qualquer app ela
// sabe só se está gravando (bethapp:rec). O app novo também:
//  - põe window.__bethAppRecInfo = {startedAt, error} antes do "bethapp:rec" (startedAt em ms desde
//    1970, null sem gravação; error: por que a gravação parou sem áudio). Ter esse objeto quer dizer
//    que ele aceita {beth:"mic-cancel"} e manda o nível;
//  - dispara "bethapp:level" (detail 0..1) enquanto grava;
//  - com {beth:"rec-ui", on:true} esconde a barra vermelha dele; on:false a mostra de novo (a
//    pessoa fechou a tela cheia ou saiu do terminal).
// App antigo ignora as mensagens que não conhece e fica com a barra vermelha.

export interface NativeRecInfo {
  startedAt: number | null;
  error: string | null;
}

export const NATIVE_LEVEL_EVENT = "bethapp:level";

/** Detalhes da gravação do app; null = app antigo (só diz se está gravando). */
export function nativeRecInfo(w?: NativeWindow | null): NativeRecInfo | null {
  const v = (win(w) as { __bethAppRecInfo?: unknown } | null)?.__bethAppRecInfo;
  if (micMode(w) !== "native" || !v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  return {
    startedAt: num(o.startedAt) || null,
    error: typeof o.error === "string" && o.error.trim() ? o.error.trim().slice(0, 300) : null,
  };
}

/** Descarta a gravação em andamento. false = o app não sabe (o X da barra dele descarta). */
export function cancelNativeMic(w?: NativeWindow | null): boolean {
  return !!nativeRecInfo(w) && post({ beth: "mic-cancel" }, w);
}

/** Diz ao app se a gravação dele aparece em tela cheia nesta página. */
export function announceNativeRecUi(on: boolean, w?: NativeWindow | null): boolean {
  return micMode(w) === "native" && post({ beth: "rec-ui", on }, w);
}

// --- Seletor Chat | Terminal do app (2027-01-01) -----------------------------------------------
//
// O app mostra o seletor acima da página, que aqui é o lado "Terminal". Ele injeta
// window.__bethAppSwitch = true antes de ela carregar, e a página:
//  - não mostra o botão dela de terminal/conversa (abre na tela do terminal; a conversa em balões
//    continua no menu, sem mudar a escolha guardada);
//  - avisa {beth:"side-ok"}: sabe ficar escondida (window.__bethAppHidden, evento "bethapp:side");
//  - recebe o rascunho escrito no Chat (window.__bethAppDraft, evento "bethapp:draft") e devolve o
//    que a pessoa escreve aqui ({beth:"draft"}).
// App antigo e navegador: nada disso existe.

export interface NativeSwitchWindow extends NativeWindow {
  __bethAppSwitch?: unknown;
  __bethAppHidden?: unknown;
  __bethAppDraft?: unknown;
}

export interface NativeDraft {
  text: string;
  voice: boolean;
  /** veio da caixa do Claude no PC (Editar): ao enviar, a de lá é limpa antes */
  fromPc?: boolean;
}

export const NATIVE_SIDE_EVENT = "bethapp:side";
export const NATIVE_DRAFT_EVENT = "bethapp:draft";

export function nativeSwitch(w?: NativeSwitchWindow | null): boolean {
  const x = win(w) as NativeSwitchWindow | null;
  return !!x?.ReactNativeWebView && x.__bethAppSwitch === true;
}

export function announceNativeSwitch(w?: NativeSwitchWindow | null): void {
  if (nativeSwitch(w)) post({ beth: "side-ok" }, w);
}

/** A página está escondida atrás do Chat do app. */
export function nativeHidden(w?: NativeSwitchWindow | null): boolean {
  return nativeSwitch(w) && (win(w) as NativeSwitchWindow).__bethAppHidden === true;
}

/** O rascunho que o app mandou para este terminal; null = nenhum. */
export function nativeDraft(pane: number, w?: NativeSwitchWindow | null): NativeDraft | null {
  if (!nativeSwitch(w)) return null;
  const d = (win(w) as NativeSwitchWindow).__bethAppDraft as { pane?: unknown; text?: unknown; voice?: unknown; fromPc?: unknown } | undefined;
  return d && d.pane === pane && typeof d.text === "string" ? { text: d.text, voice: d.voice === true, ...(d.fromPc === true && { fromPc: true }) } : null;
}

/** O que a pessoa escreveu na página vale para os dois lados. */
export function postNativeDraft(pane: number, d: NativeDraft, w?: NativeSwitchWindow | null): void {
  if (!nativeSwitch(w)) return;
  // o campo remontado aqui dentro lê o mais novo, não o que o app mandou antes
  const out = { pane, text: d.text, voice: d.voice, ...(d.fromPc && { fromPc: true }) };
  (win(w) as NativeSwitchWindow).__bethAppDraft = out;
  post({ beth: "draft", ...out }, w);
}

// Tudo que o app nativo mexe dentro do web app do celular (WebView), em um
// lugar só. O app injeta pequenos scripts e só confia em mensagens de volta
// com formato fixo (parseAck, parsePageMessage).
//
// Microfone (um só): o app avisa a página que leva o microfone para ela
// (appMicScript). A página põe o botão dele embaixo, junto ao campo, manda
// {beth:"mic"} ao tocar e {beth:"mic-ready"} ao carregar; com o "mic-ready" o
// app tira o microfone da barra de cima. Página antiga (sem "mic-ready"): o
// microfone fica na barra de cima, como antes. Lado web:
// bethstudio-web/frontend/src/lib/phoneNative.ts.
//
// Uma tarja só (2026-12-10): o app também diz que leva o menu dele para a
// página (window.__bethAppMenu). A página nova põe no ⋮ dela "Áudios e
// textos" ({beth:"takes"}) e "Trocar servidor ou senha" ({beth:"server"}),
// mostra a fila do app num selo (queueScript) e avisa {beth:"caps", menu, bg}:
// menu=true, o app tira a barra de cima e pinta só a faixa do relógio com a
// cor bg; menu=false (tela de entrar, PC desconectado), a barra volta. Página
// antiga, que não manda "caps": a barra aparece depois de carregar (nativeBar).
//
// Gravação em tela cheia (2026-12-24): a página nova mostra a gravação do app na tela inteira. O app
// manda o início (window.__bethAppRecInfo, recStateScript) e o nível do microfone (levelScript), e
// aceita {beth:"mic-cancel"}. Enquanto a página diz {beth:"rec-ui", on:true}, a barra vermelha não
// aparece; on:false (tela fechada, saiu do terminal) e página antiga: a barra vermelha, como antes.

import type { PageVoiceState } from "@/voice/pageState";

/** Texto como literal JS seguro (sem fechar o script, sem quebrar em U+2028). */
function js(value: string): string {
  return JSON.stringify(value)
    .replace(/</g, "\u003c")
    .split(String.fromCharCode(0x2028))
    .join("\u2028")
    .split(String.fromCharCode(0x2029))
    .join("\u2029");
}

/** O WebView só navega dentro do domínio configurado, por https. */
export function isAllowedNavigation(url: string, host: string): boolean {
  if (url === "about:blank") return true;
  const m = /^https:\/\/([^/?#]+)/i.exec(url);
  return !!m && (m[1] ?? "").toLowerCase() === host.toLowerCase();
}

/**
 * Entra com a senha guardada, dentro da página (o cookie HttpOnly nasce no
 * WebView) e recarrega. Se a sessão já vale, não faz nada. A senha só existe
 * dentro do script que roda no domínio do servidor da pessoa.
 */
export function loginScript(password: string): string {
  return enterScript("/api/phone/login", `{ password: ${js(password)} }`);
}

/**
 * Mesmo papel do loginScript para quem entrou pelo QR code: não há senha, há
 * a sessão do aparelho guardada no cofre. /api/phone/resume confere a sessão
 * e devolve o cookie HttpOnly para o WebView (não cria aparelho novo).
 */
export function resumeScript(session: string): string {
  return enterScript("/api/phone/resume", `{ token: ${js(session)} }`);
}

function enterScript(path: string, body: string): string {
  return `(function(){
  fetch("/api/phone/me", { credentials: "same-origin", cache: "no-store" }).then(function(r){
    if (r.status !== 401) return;
    return fetch(${js(path)}, {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(${body})
    }).then(function(l){ if (l.ok) location.reload(); });
  }).catch(function(){});
})();
true;`;
}

/** Põe o texto ditado no campo "Mensagem para o terminal" e confirma ao app. */
export function deliverTextScript(id: string, text: string): string {
  return `(function(){
  var ok = false;
  try {
    var ta = document.querySelector('textarea[aria-label="Mensagem para o terminal"]') || document.querySelector("textarea");
    if (ta) {
      var cur = String(ta.value || "").replace(/\\s+$/, "");
      var add = ${js(text)}.trim();
      var next = cur && add ? cur + " " + add : (cur || add);
      var set = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value");
      if (set && set.set) set.set.call(ta, next); else ta.value = next;
      ta.dispatchEvent(new Event("input", { bubbles: true }));
      if (ta.focus) ta.focus();
      ok = true;
    }
  } catch (e) {}
  window.ReactNativeWebView.postMessage(JSON.stringify({ beth: "ack", id: ${js(id)}, ok: ok }));
})();
true;`;
}

/**
 * Página nova (avisou {beth:"voice-ui"}): o texto vai pelo evento "bethapp:text" e a própria página
 * o põe na caixa, com a correção do PC se estiver ligada ("Corrigindo…"). Quem pega marca
 * taken=true; o app confirma com o mesmo "ack" do deliverTextScript.
 */
export function pageTextScript(id: string, text: string): string {
  return `(function(){
  var d = { id: ${js(id)}, text: ${js(text)}, taken: false };
  try { window.dispatchEvent(new CustomEvent("bethapp:text", { detail: d })); } catch (e) {}
  window.ReactNativeWebView.postMessage(JSON.stringify({ beth: "ack", id: ${js(id)}, ok: d.taken === true }));
})();
true;`;
}

/** Estado da voz do app para a barra da página (evento "bethapp:voice"); null apaga a barra. */
export function voiceStateScript(state: PageVoiceState | null): string {
  return `(function(){
  try {
    window.__bethAppVoice = ${state ? `JSON.parse(${js(JSON.stringify(state))})` : "null"};
    window.dispatchEvent(new Event("bethapp:voice"));
  } catch (e) {}
})();
true;`;
}

/** Confirmação enviada por deliverTextScript. Qualquer outra mensagem é ignorada. */
export function parseAck(raw: string): { id: string; ok: boolean } | null {
  try {
    const v = JSON.parse(raw) as { beth?: unknown; id?: unknown; ok?: unknown };
    if (v.beth !== "ack" || typeof v.id !== "string" || typeof v.ok !== "boolean") return null;
    return { id: v.id, ok: v.ok };
  } catch {
    return null;
  }
}

/** Faz o vigia de conexão do web app (lib/connection.ts) checar já: voltou à tela / voltou a rede. */
export function wakeScript(): string {
  return `(function(){
  try {
    window.dispatchEvent(new Event("online"));
    document.dispatchEvent(new Event("visibilitychange"));
  } catch (e) {}
})();
true;`;
}

export interface Presence {
  appState: string;
  online: boolean;
}

/** Vale acordar a conexão? Ao voltar para o app e quando a rede volta. */
export function shouldWake(prev: Presence, next: Presence): boolean {
  if (next.appState !== "active" || !next.online) return false;
  return prev.appState !== "active" || !prev.online;
}

/** Chave do tema da página (bethstudio-web/frontend/src/phone/theme.tsx). */
const PAGE_THEME_KEY = "bethphone.theme";
const THEME_ID = /^[a-z][a-z0-9-]{0,31}$/;

export interface BootOptions {
  /** o app tem a lista nativa (lista nativa, 2026-12-13): o Voltar da página volta para ela */
  list?: boolean;
  /** tema escolhido no app ("auto", "light", "dark" ou um extra), posto na página antes de ela ler */
  theme?: string;
  /** o app mostra o seletor Chat | Terminal deste terminal: a página não mostra o dela */
  switchPane?: number;
}

/** Roda antes da página: o microfone e o menu do app vão para dentro dela (e, com a lista nativa, o tema e o Voltar). */
export function appBootScript(o: BootOptions = {}): string {
  let extra = "";
  if (o.list) extra += "window.__bethAppList = true;\n";
  if (o.theme && THEME_ID.test(o.theme)) {
    const set = o.theme === "auto" ? `localStorage.removeItem(${js(PAGE_THEME_KEY)})` : `localStorage.setItem(${js(PAGE_THEME_KEY)}, ${js(o.theme)})`;
    extra += `try { ${set}; } catch (e) {}\n`;
  }
  if (o.switchPane !== undefined && Number.isInteger(o.switchPane)) {
    // abre direto na tela do terminal, também num Studio que ainda não conhece o seletor
    extra += `window.__bethAppSwitch = true;
try { var v = JSON.parse(localStorage.getItem("bethphone.chatpanes") || "[]"); localStorage.setItem("bethphone.chatpanes", JSON.stringify(v.filter(function (x) { return x !== ${o.switchPane}; }))); } catch (e) {}\n`;
  }
  return `window.__bethAppMic = true;
window.__bethAppMenu = true;
${extra}true;`;
}

export interface QueueCounts {
  waiting: number;
  failed: number;
  ready: number;
}

/** Fila de envio do app para o selo do ⋮ da página (evento "bethapp:queue"). */
export function queueScript(q: QueueCounts): string {
  const n = (v: number) => (Number.isFinite(v) && v > 0 ? Math.floor(v) : 0);
  return `(function(){
  try {
    window.__bethAppMenu = true;
    window.__bethAppQueue = { waiting: ${n(q.waiting)}, failed: ${n(q.failed)}, ready: ${n(q.ready)} };
    window.dispatchEvent(new Event("bethapp:queue"));
  } catch (e) {}
})();
true;`;
}

export interface RecInfo {
  /** início da gravação em andamento, em ms desde 1970 */
  startedAt: number | null;
  /** a última gravação parou sem áudio para transcrever: por quê */
  error: string | null;
}

/**
 * Estado da gravação do app para a página (evento "bethapp:rec"). __bethAppRec continua sendo só
 * true/false: é o que a página antiga entende. Sem `info` (demonstração) a página trata como app
 * antigo: sem onda e sem o Cancelar dela.
 */
export function recStateScript(recording: boolean, info?: RecInfo): string {
  const extra = info
    ? `
    window.__bethAppRecInfo = { startedAt: ${info.startedAt !== null && Number.isFinite(info.startedAt) ? info.startedAt : "null"}, error: ${info.error ? js(info.error) : "null"} };`
    : "";
  return `(function(){
  try {
    window.__bethAppMic = true;
    window.__bethAppRec = ${recording ? "true" : "false"};${extra}
    window.dispatchEvent(new Event("bethapp:rec"));
  } catch (e) {}
})();
true;`;
}

/** Nível do microfone (0..1) para a onda da gravação na página (evento "bethapp:level"). */
export function levelScript(level: number): string {
  const v = Number.isFinite(level) ? Math.min(1, Math.max(0, level)) : 0;
  return `try { window.dispatchEvent(new CustomEvent("bethapp:level", { detail: ${v.toFixed(3)} })); } catch (e) {}
true;`;
}

/** O lado Terminal escondido atrás do Chat: a página para de receber a tela e de ler em voz alta. */
export function sideScript(visible: boolean): string {
  return `(function(){
  try {
    window.__bethAppHidden = ${visible ? "false" : "true"};
    window.dispatchEvent(new Event("bethapp:side"));
    ${visible ? "" : "if (document.activeElement) document.activeElement.blur();"}
  } catch (e) {}
})();
true;`;
}

export const DRAFT_MAX = 100_000;

/** O rascunho escrito no Chat, para o campo da página. */
export function draftScript(pane: number, text: string, voice: boolean, fromPc = false): string {
  return `(function(){
  try {
    window.__bethAppDraft = { pane: ${Number(pane)}, text: ${js(text)}, voice: ${voice ? "true" : "false"}${fromPc ? ", fromPc: true" : ""} };
    window.dispatchEvent(new Event("bethapp:draft"));
  } catch (e) {}
})();
true;`;
}

export type PageMessage =
  /** a página conhece o seletor do app: pode ficar escondida e troca o rascunho */
  | { kind: "side-ok" }
  /** o rascunho mudou no campo da página */
  | { kind: "draft"; pane: number; text: string; voice: boolean; fromPc?: boolean }
  | { kind: "mic" }
  /** descartar a gravação em andamento */
  | { kind: "mic-cancel" }
  /** a página mostra (ou deixou de mostrar) a gravação em tela cheia */
  | { kind: "rec-ui"; on: boolean }
  | { kind: "mic-ready" }
  | { kind: "caps"; menu: boolean; bg: string | null; theme?: string }
  | { kind: "takes" }
  | { kind: "server" }
  /** Voltar da página num terminal aberto pela lista nativa */
  | { kind: "list" }
  /** a página mostra o estado da voz do app e recebe o texto pelo evento (pageTextScript) */
  | { kind: "voice-ui" }
  /** botões da barra de voz da página, para o áudio `id` */
  | { kind: "voice-cancel" | "voice-retry" | "voice-discard"; id: string };

const TAKE_ID = /^[A-Za-z0-9-]{1,64}$/;

/** Cor que a página manda para a faixa do relógio: só #rgb, #rrggbb ou rgb()/rgba() simples. */
export function safeColor(v: unknown): string | null {
  if (typeof v !== "string") return null;
  const c = v.trim();
  if (/^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(c)) return c;
  if (/^rgba?\(\s*\d{1,3}\s*,\s*\d{1,3}\s*,\s*\d{1,3}\s*(,\s*[\d.]+\s*)?\)$/i.test(c)) return c;
  return null;
}

/** Cor clara? (relógio e bateria escuros sobre ela). */
export function isLightColor(c: string): boolean {
  let r = 0;
  let g = 0;
  let b = 0;
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(c);
  if (hex) {
    const h = hex[1]!.length === 3 ? hex[1]!.split("").map((x) => x + x).join("") : hex[1]!;
    r = parseInt(h.slice(0, 2), 16);
    g = parseInt(h.slice(2, 4), 16);
    b = parseInt(h.slice(4, 6), 16);
  } else {
    const m = /(\d{1,3})\s*,\s*(\d{1,3})\s*,\s*(\d{1,3})/.exec(c);
    if (!m) return false;
    [r, g, b] = [Number(m[1]), Number(m[2]), Number(m[3])];
  }
  return 0.299 * r + 0.587 * g + 0.114 * b > 150;
}

/** Pedidos da página: microfone do app, capacidades (menu do app no ⋮) e ações do menu. */
export function parsePageMessage(raw: string): PageMessage | null {
  try {
    const v = JSON.parse(raw) as { beth?: unknown; menu?: unknown; bg?: unknown; theme?: unknown; id?: unknown; on?: unknown; pane?: unknown; text?: unknown; voice?: unknown; fromPc?: unknown };
    if (v.beth === "mic") return { kind: "mic" };
    if (v.beth === "side-ok") return { kind: "side-ok" };
    if (v.beth === "draft" && typeof v.pane === "number" && Number.isInteger(v.pane) && typeof v.text === "string" && v.text.length <= DRAFT_MAX) {
      return { kind: "draft", pane: v.pane, text: v.text, voice: v.voice === true, ...(v.fromPc === true && { fromPc: true }) };
    }
    if (v.beth === "mic-cancel") return { kind: "mic-cancel" };
    if (v.beth === "rec-ui" && typeof v.on === "boolean") return { kind: "rec-ui", on: v.on };
    if (v.beth === "mic-ready") return { kind: "mic-ready" };
    if (v.beth === "takes") return { kind: "takes" };
    if (v.beth === "server") return { kind: "server" };
    if (v.beth === "list") return { kind: "list" };
    if (v.beth === "voice-ui") return { kind: "voice-ui" };
    if ((v.beth === "voice-cancel" || v.beth === "voice-retry" || v.beth === "voice-discard") && typeof v.id === "string" && TAKE_ID.test(v.id)) {
      return { kind: v.beth, id: v.id };
    }
    if (v.beth === "caps" && typeof v.menu === "boolean") {
      const theme = typeof v.theme === "string" && THEME_ID.test(v.theme) ? v.theme : null;
      return theme ? { kind: "caps", menu: v.menu, bg: safeColor(v.bg), theme } : { kind: "caps", menu: v.menu, bg: safeColor(v.bg) };
    }
    return null;
  } catch {
    return null;
  }
}

export interface BarInput {
  /** o que a página disse por último: true = o ⋮ dela tem o menu do app; null = não disse */
  menu: boolean | null;
  /** a página terminou de carregar há um tempo e não disse nada (página antiga) */
  settled: boolean;
  /** a página não carregou (sem rede, servidor fora): tela de erro do app */
  failed: boolean;
  recording: boolean;
  /** a página mostra a gravação em tela cheia, com Parar e Cancelar */
  pageRec?: boolean;
}

/**
 * Barra nativa de cima: some quando a página leva o menu do app. Volta na
 * gravação (tempo, parar, descartar) se a página não a mostra em tela cheia, na tela de erro, nas telas da página
 * sem ⋮ e com página antiga, para nada ficar sem acesso.
 */
export function nativeBar(i: BarInput): "full" | "rec" | "none" {
  if (i.recording) return i.pageRec && !i.failed ? "none" : "rec";
  if (i.failed || i.menu === false) return "full";
  if (i.menu === null && i.settled) return "full";
  return "none";
}

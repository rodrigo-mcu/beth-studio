// Configurações em janela separada do Windows (settings_window.go): a preferência deste PC, os
// avisos do Studio e o que uma janela conta à outra. As duas usam o mesmo perfil do WebView2:
// localStorage (evento "storage") e BroadcastChannel ligam uma à outra. As configurações do
// servidor já chegam às duas pelo WebSocket. Testado em tests/settingsWindow.test.ts.
import type { SettingsSection } from "./settingsSection.ts";
import type { UIColors } from "./uiTheme.ts";

const KEY = "bethstudio.settingsWindow";
/** Preferência do modo maximizado (só no dia 2026-12-29): não vale mais nada. */
const OLD_MAX_KEY = "bethstudio.settingsMax";

/** Quem escolheu a janela separada passa a abri-la direto; o padrão é a caixa dentro do Studio. */
export function loadSettingsWindow(st: () => Pick<Storage, "getItem">): boolean {
  try {
    return st().getItem(KEY) === "1";
  } catch {
    return false;
  }
}

export function saveSettingsWindow(st: () => Pick<Storage, "setItem" | "removeItem">, on: boolean): void {
  try {
    st().setItem(KEY, on ? "1" : "0");
    st().removeItem(OLD_MAX_KEY);
  } catch {
    // sem armazenamento: a escolha não é lembrada
  }
}

/** As páginas em janela própria que dividem o perfil do Studio: as Configurações e as Estatísticas do Router. */
export const STUDIO_WINDOW_MODES = ["settings", "routerstats"];

/** Esta página é uma delas? */
export function isSettingsWindow(): boolean {
  return typeof window !== "undefined" && STUDIO_WINDOW_MODES.includes(new URLSearchParams(window.location.search).get("mode") ?? "");
}

/** Pede ao App as Estatísticas do Router fora das Configurações (janela própria ou caixa solta). */
export const OPEN_ROUTER_STATS = "beth-open-router-stats";
/** ui_open: a janela das Estatísticas não abriu. */
export const STATS_WINDOW_FAILED = "estatisticas-janela-falhou";

export type SettingsWindowEvent = { kind: "box" | "window" | "failed" | "open"; section: SettingsSection } | { kind: "closed" };

/** ui_open sobre as Configurações; null = não é sobre elas. */
export function parseSettingsEvent(what: string): SettingsWindowEvent | null {
  if (what === "config-janela-fechou") return { kind: "closed" };
  const m = /^(config|config-janela|config-janela-falhou|config-abrir):([a-z-]+)$/.exec(what);
  if (!m) return null;
  const kinds = { config: "box", "config-janela": "window", "config-janela-falhou": "failed", "config-abrir": "open" } as const;
  return { kind: kinds[m[1] as keyof typeof kinds], section: m[2] as SettingsSection };
}

export type SettingsMessage =
  | { t: "event"; name: string }
  | { t: "preview"; colors: UIColors | null }
  | { t: "papeis"; view: unknown }
  | { t: "reload" }
  | { t: "flush" }
  | { t: "flushed"; text: string };

export type SettingsChannel = Pick<BroadcastChannel, "postMessage" | "addEventListener" | "removeEventListener">;

let channel: SettingsChannel | null = null;
export function settingsChannel(): SettingsChannel | null {
  if (!channel && typeof BroadcastChannel !== "undefined") channel = new BroadcastChannel("bethstudio.settings");
  return channel;
}

export function onSettingsMessage(ch: SettingsChannel | null, fn: (m: SettingsMessage) => void): () => void {
  const f = (e: MessageEvent) => fn(e.data as SettingsMessage);
  ch?.addEventListener("message", f);
  return () => ch?.removeEventListener("message", f);
}

/** Repete na outra janela os eventos da página com que as Configurações avisam o Studio. */
export function relayEvents(ch: SettingsChannel | null, target: EventTarget, names: readonly string[]): () => void {
  let applying = false; // veio da outra janela: não volta para ela
  const out = (e: Event) => {
    if (!applying) ch?.postMessage({ t: "event", name: e.type } satisfies SettingsMessage);
  };
  for (const n of names) target.addEventListener(n, out);
  const off = onSettingsMessage(ch, (m) => {
    if (m.t !== "event" || !names.includes(m.name)) return;
    applying = true;
    try {
      target.dispatchEvent(new Event(m.name));
    } finally {
      applying = false;
    }
  });
  return () => {
    for (const n of names) target.removeEventListener(n, out);
    off();
  };
}

/** "Recarregar interface": na janela separada, recarrega também o Studio. */
export function reloadInterface() {
  if (isSettingsWindow()) settingsChannel()?.postMessage({ t: "reload" } satisfies SettingsMessage);
  window.location.reload();
}

/** A medição da digitação corre na página do Studio: a janela separada pede o resumo a ela. */
export function askTypingFlush(ch: SettingsChannel | null, timeoutMs = 4000): Promise<string> {
  return new Promise((resolve, reject) => {
    const done = (fn: () => void) => {
      clearTimeout(timer);
      off();
      fn();
    };
    const off = onSettingsMessage(ch, (m) => m.t === "flushed" && done(() => resolve(m.text)));
    const timer = setTimeout(() => done(() => reject(new Error("o Studio não respondeu"))), timeoutMs);
    ch?.postMessage({ t: "flush" } satisfies SettingsMessage);
  });
}

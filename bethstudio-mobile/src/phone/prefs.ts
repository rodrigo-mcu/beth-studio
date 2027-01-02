// Preferências da lista nativa, só neste aparelho (AsyncStorage): tema,
// tamanho do texto e a ordem "aberto por último". O tema é o mesmo da página
// (Automático, Claro, Escuro ou um extra de src/shared/phoneThemes): o app o
// põe na página antes de ela carregar e a página avisa quando a pessoa troca
// pelo menu dela (web/inject.ts).

import AsyncStorage from "@react-native-async-storage/async-storage";
import { findTheme } from "@/shared/phoneThemes";
import type { Recent } from "@/shared/phoneText";

const THEME_KEY = "bethapp.theme";
const SCALE_KEY = "bethapp.listScale";
const RECENT_KEY = "bethapp.recent";
const NATIVE_CHAT_KEY = "bethapp.nativeChat";
const SUGGESTION_KEY = "bethapp.claudeSuggestion";

export const SCALE_MIN = 80;
export const SCALE_MAX = 160;
export const SCALE_STEP = 10;

export interface Prefs {
  /** "auto" | "light" | "dark" | id de um tema extra */
  theme: string;
  /** tamanho do texto da lista, em % */
  scale: number;
  recent: Recent;
  /** "Chat nativo", ligado por padrão: tocar num agente com conversa abre a tela nativa em vez da página */
  nativeChat: boolean;
  /** linha com a sugestão (ou o rascunho) da caixa do Claude no PC, acima do campo do chat; ligada por padrão */
  claudeSuggestion: boolean;
}

export const DEFAULT_PREFS: Prefs = { theme: "auto", scale: 100, recent: {}, nativeChat: true, claudeSuggestion: true };

export function validTheme(v: unknown): string | null {
  if (v === "auto" || v === "light" || v === "dark") return v;
  return typeof v === "string" && findTheme(v) ? v : null;
}

export function clampScale(v: number): number {
  if (!Number.isFinite(v)) return 100;
  return Math.min(SCALE_MAX, Math.max(SCALE_MIN, Math.round(v / SCALE_STEP) * SCALE_STEP));
}

export function parseRecent(raw: string | null): Recent {
  if (!raw) return {};
  try {
    const v = JSON.parse(raw) as unknown;
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    const out: Recent = {};
    for (const [k, t] of Object.entries(v as Record<string, unknown>)) {
      if (/^\d+$/.test(k) && typeof t === "number" && Number.isFinite(t)) out[Number(k)] = t;
    }
    return out;
  } catch {
    return {};
  }
}

let current: Prefs = DEFAULT_PREFS;
let loaded: Promise<Prefs> | null = null;
const listeners = new Set<() => void>();

function emit() {
  listeners.forEach((fn) => fn());
}

export const prefs = {
  subscribe(fn: () => void) {
    listeners.add(fn);
    return () => {
      listeners.delete(fn);
    };
  },
  get(): Prefs {
    return current;
  },
  load(): Promise<Prefs> {
    loaded ??= (async () => {
      const [t, s, r, n, g] = await Promise.all([THEME_KEY, SCALE_KEY, RECENT_KEY, NATIVE_CHAT_KEY, SUGGESTION_KEY].map((k) => AsyncStorage.getItem(k).catch(() => null)));
      current = { theme: validTheme(t) ?? "auto", scale: s ? clampScale(Number(s)) : 100, recent: parseRecent(r ?? null), nativeChat: n !== "0", claudeSuggestion: g !== "0" };
      emit();
      return current;
    })();
    return loaded;
  },
  setTheme(theme: string) {
    const t = validTheme(theme);
    if (!t || t === current.theme) return;
    current = { ...current, theme: t };
    emit();
    void AsyncStorage.setItem(THEME_KEY, t).catch(() => undefined);
  },
  setScale(scale: number) {
    const s = clampScale(scale);
    if (s === current.scale) return;
    current = { ...current, scale: s };
    emit();
    void AsyncStorage.setItem(SCALE_KEY, String(s)).catch(() => undefined);
  },
  setNativeChat(on: boolean) {
    if (on === current.nativeChat) return;
    current = { ...current, nativeChat: on };
    emit();
    void AsyncStorage.setItem(NATIVE_CHAT_KEY, on ? "1" : "0").catch(() => undefined);
  },
  setClaudeSuggestion(on: boolean) {
    if (on === current.claudeSuggestion) return;
    current = { ...current, claudeSuggestion: on };
    emit();
    void AsyncStorage.setItem(SUGGESTION_KEY, on ? "1" : "0").catch(() => undefined);
  },
  setRecent(recent: Recent) {
    current = { ...current, recent };
    emit();
    void AsyncStorage.setItem(RECENT_KEY, JSON.stringify(recent)).catch(() => undefined);
  },
};

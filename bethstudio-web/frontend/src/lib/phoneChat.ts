// Chat nativo no celular (phone/ChatBubbles.tsx): a escolha entre a tela do terminal e o chat
// e as rotas que o celular usa. Sem React, testado em tests/phoneChat.test.ts.
//
// A escolha é de cada terminal e fica no próprio aparelho (localStorage): a lista dos terminais
// abertos como chat. Até 24/12/2026 era uma só para todos (chave "bethphone.chatview", hoje
// ignorada), e ligar o chat em um terminal mudava os outros. O padrão é a tela do terminal; o chat
// é opcional. A visão do Studio no PC (por sessão do agente) não é tocada.

export type PhoneView = "terminal" | "chat";

export const PHONE_CHAT_PANES_KEY = "bethphone.chatpanes";

/** Terminais que este aparelho mostra como chat. */
export function parseChatPanes(v: string | null | undefined): number[] {
  try {
    const ids: unknown = JSON.parse(v ?? "[]");
    return Array.isArray(ids) ? ids.filter((x): x is number => Number.isInteger(x)) : [];
  } catch {
    return [];
  }
}

export function otherView(v: PhoneView): PhoneView {
  return v === "chat" ? "terminal" : "chat";
}

interface Store {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

export function loadPhoneView(pane: number, store?: Store | null): PhoneView {
  try {
    return parseChatPanes((store ?? localStorage).getItem(PHONE_CHAT_PANES_KEY)).includes(pane) ? "chat" : "terminal";
  } catch {
    return "terminal";
  }
}

/** Grava a escolha deste terminal. Com `alive`, os terminais que já fecharam saem da lista. */
export function savePhoneView(pane: number, v: PhoneView, alive?: ReadonlySet<number>, store?: Store | null): void {
  try {
    const s = store ?? localStorage;
    const ids = parseChatPanes(s.getItem(PHONE_CHAT_PANES_KEY)).filter((id) => id !== pane && (!alive || alive.has(id)));
    if (v === "chat") ids.push(pane);
    s.setItem(PHONE_CHAT_PANES_KEY, JSON.stringify(ids));
  } catch {
    /* sem armazenamento: vale até sair do terminal */
  }
}

/** Rotas do chat para o celular (phone_chat.go): só ler a conversa e os arquivos citados nela. */
export function phoneChatRoute(op: "poll" | "older" | "close" | "files"): string {
  return `/api/phone/chat/${op}`;
}

// --- Tamanho do texto (menu "Texto e tema", A−/A+) -----------------------------------------
// Cada visão tem o seu: a tela do terminal em px (padrão 13, de 10 a 20, como sempre foi) e o
// chat em balões em porcentagem do texto padrão dele (15,5 px). Antes o chat não tinha controle
// nenhum: o A+ só mexia no terminal e no campo de digitar. O chat vai até 250% (~39 px), para
// ler de longe ou com a vista cansada; os balões quebram a linha e o código rola para o lado.

export const TERM_SIZE = { min: 10, max: 20, step: 1, def: 13 } as const;
export const CHAT_SCALE = { min: 80, max: 250, step: 10, def: 100 } as const;
/** Texto dos balões com o chat em 100% (phone.css, .pc-col). */
export const CHAT_BASE_PX = 15.5;

export interface ViewPrefs {
  /** tela do terminal, em px */
  size: number;
  wrap: boolean;
  /** chat em balões, em % do texto padrão */
  chat: number;
}

export const PREFS_KEY = "bethphone.view";

function clampStep(v: unknown, r: { min: number; max: number; def: number }): number {
  if (typeof v !== "number" || !Number.isFinite(v)) return r.def;
  return Math.min(r.max, Math.max(r.min, Math.round(v)));
}

export function parseViewPrefs(raw: string | null | undefined): ViewPrefs {
  const def: ViewPrefs = { size: TERM_SIZE.def, wrap: true, chat: CHAT_SCALE.def };
  try {
    const v = JSON.parse(raw ?? "null") as Partial<ViewPrefs> | null;
    if (!v || typeof v !== "object") return def;
    return { size: clampStep(v.size, TERM_SIZE), wrap: v.wrap !== false, chat: clampStep(v.chat, CHAT_SCALE) };
  } catch {
    return def;
  }
}

export function loadViewPrefs(store?: Store | null): ViewPrefs {
  try {
    return parseViewPrefs((store ?? localStorage).getItem(PREFS_KEY));
  } catch {
    return parseViewPrefs(null);
  }
}

export function saveViewPrefs(p: ViewPrefs, store?: Store | null): void {
  try {
    (store ?? localStorage).setItem(PREFS_KEY, JSON.stringify(p));
  } catch {
    /* sem armazenamento */
  }
}

/** A−/A+ na visão aberta: dir = -1 diminui, +1 aumenta; nunca passa dos limites. */
export function stepText(p: ViewPrefs, view: PhoneView, dir: 1 | -1): ViewPrefs {
  if (view === "chat") {
    return { ...p, chat: Math.min(CHAT_SCALE.max, Math.max(CHAT_SCALE.min, p.chat + dir * CHAT_SCALE.step)) };
  }
  return { ...p, size: Math.min(TERM_SIZE.max, Math.max(TERM_SIZE.min, p.size + dir * TERM_SIZE.step)) };
}

/** Os botões A− e A+ ficam apagados no limite da visão aberta. */
export function textLimits(p: ViewPrefs, view: PhoneView): { canShrink: boolean; canGrow: boolean } {
  if (view === "chat") return { canShrink: p.chat > CHAT_SCALE.min, canGrow: p.chat < CHAT_SCALE.max };
  return { canShrink: p.size > TERM_SIZE.min, canGrow: p.size < TERM_SIZE.max };
}

/** Tamanho do campo de digitar: o do terminal, e no chat cresce junto com os balões. */
export function fieldPx(p: ViewPrefs, view: PhoneView): number {
  return view === "chat" ? Math.round((p.size * p.chat) / 100) : p.size;
}

// Rascunho do campo do chat, um por conversa (sessão do agente, como a fila): sobrevive a trocar
// de aba e ao F5. Fica só no navegador do Studio deste PC; o texto nunca vai a log.
export const DRAFT_KEY = "bethstudio.chatDrafts";
export const DRAFT_MAX_ENTRIES = 40;
export const DRAFT_MAX_CHARS = 20000;

export interface DraftStorage {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}
type Entry = { t: string; at: number };
type Store = Record<string, Entry>;

/** Chave do rascunho: a sessão do agente (id UUID) quando já se sabe; senão o número do terminal. */
export function draftKey(session: string | undefined, pane: number): string {
  return session && /^[0-9a-f][0-9a-f-]{7,}$/i.test(session) ? `s:${session}` : `p:${pane}`;
}

function read(st: DraftStorage): Store {
  try {
    const v = JSON.parse(st.getItem(DRAFT_KEY) ?? "{}") as unknown;
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    const out: Store = {};
    for (const [k, e] of Object.entries(v as Record<string, unknown>)) {
      const x = e as Entry;
      if (x && typeof x.t === "string" && typeof x.at === "number") out[k] = x;
    }
    return out;
  } catch {
    return {};
  }
}

export function readDraft(st: DraftStorage, key: string): string {
  return read(st)[key]?.t ?? "";
}

/** Grava (texto vazio apaga) e mantém no máximo DRAFT_MAX_ENTRIES, tirando os mais antigos. */
export function writeDraft(st: DraftStorage, key: string, text: string, now: number): void {
  const s = read(st);
  if (text.trim() === "") delete s[key];
  else s[key] = { t: text.slice(0, DRAFT_MAX_CHARS), at: now };
  const keys = Object.keys(s);
  if (keys.length > DRAFT_MAX_ENTRIES) {
    keys.sort((a, b) => s[a].at - s[b].at);
    for (const k of keys.slice(0, keys.length - DRAFT_MAX_ENTRIES)) delete s[k];
  }
  try {
    st.setItem(DRAFT_KEY, JSON.stringify(s));
  } catch {
    /* sem espaço: o rascunho vale só até recarregar */
  }
}

/** A chave mudou (a sessão apareceu ou /clear): usa o rascunho guardado da nova; sem ele, mantém o que está no campo. */
export function draftOnKeyChange(current: string, stored: string): string {
  return stored.trim() !== "" ? stored : current;
}

/** Junta dois textos em linhas separadas; vazio não conta. */
export function joinDraft(a: string, b: string): string {
  if (a.trim() === "") return b;
  return b.trim() === "" ? a : `${a}\n${b}`;
}

/**
 * Como draftOnKeyChange, mas o que entrou no campo antes de a sessão aparecer (chave do terminal) não some
 * quando a conversa já tinha rascunho: vai depois dele.
 */
export function draftAfterKeyChange(oldKey: string, current: string, stored: string): string {
  if (!oldKey.startsWith("p:") || current === stored) return draftOnKeyChange(current, stored);
  return joinDraft(stored, current);
}

// Caixa de não lidos dos agentes (docs/superpowers/specs/2026-12-09-caixa-nao-lidos-design.md).
// Funções puras, testadas em tests/inbox.test.ts. Opcional, desligada por padrão.
import type { AgentChatPhase } from "./agents.ts";
import { stripAnsi } from "./search.ts";

export const INBOX_MAX = 100;
export const INBOX_KEY = "bethstudio-web.inbox";

export type InboxKind = "waiting" | "ready";

export interface InboxItem {
  pane: number;
  kind: InboxKind;
  /** quando entrou (ms) */
  at: number;
  read: boolean;
  /** nome do agente quando entrou (descarta o item se o pane passar a rodar outro) */
  agent: string;
  /** sessão do Claude, quando conhecida */
  session?: string;
  /** prévia curta (até 2 linhas); undefined = ainda não buscada */
  preview?: string;
}

export interface InboxState {
  items: Record<number, InboxItem>;
  /** última fase vista por pane; null = ainda nenhuma leitura (não há transição) */
  phases: Record<number, AgentChatPhase> | null;
}

/** Um terminal com agente, numa leitura. */
export interface InboxObs {
  pane: number;
  phase: AgentChatPhase;
  onScreen: boolean;
  agent: string;
}

export function emptyInbox(): InboxState {
  return { items: {}, phases: null };
}

/** Transição que conta: para aguardando (de qualquer fase) ou rodando → pronto. */
function entered(prev: AgentChatPhase | undefined, now: AgentChatPhase): InboxKind | null {
  if (prev === undefined || prev === now) return null;
  if (now === "waiting") return "waiting";
  if (now === "ready" && prev === "running") return "ready";
  return null;
}

/** Aplica uma leitura das fases. Panes ausentes da leitura saem da lista. */
export function inboxStep(s: InboxState, obs: InboxObs[], now = Date.now()): InboxState {
  const items: Record<number, InboxItem> = {};
  const phases: Record<number, AgentChatPhase> = {};
  for (const o of obs) {
    phases[o.pane] = o.phase;
    let it: InboxItem | undefined = s.items[o.pane];
    if (it && it.agent !== o.agent) it = undefined;
    const kind = s.phases ? entered(s.phases[o.pane], o.phase) : null;
    if (kind && !o.onScreen) it = { pane: o.pane, kind, at: now, read: false, agent: o.agent };
    else if (kind && it) it = { ...it, kind, read: true };
    if (it && o.phase === "running") it = undefined;
    if (it && o.onScreen && !it.read) it = { ...it, read: true };
    if (it) items[o.pane] = it;
  }
  return { items: cap(items), phases };
}

function cap(items: Record<number, InboxItem>): Record<number, InboxItem> {
  const l = Object.values(items);
  if (l.length <= INBOX_MAX) return items;
  const keep = sortItems(l).slice(0, INBOX_MAX);
  return Object.fromEntries(keep.map((i) => [i.pane, i]));
}

function sortItems(l: InboxItem[]): InboxItem[] {
  const rank = (i: InboxItem) => (i.read ? 2 : 0) + (i.kind === "waiting" ? 0 : 1);
  return [...l].sort((a, b) => rank(a) - rank(b) || b.at - a.at || a.pane - b.pane);
}

/** Não lidos primeiro; aguardando antes de pronto; o mais recente primeiro. */
export function inboxList(s: InboxState): InboxItem[] {
  return sortItems(Object.values(s.items));
}

export function unreadCount(s: InboxState): number {
  return Object.values(s.items).filter((i) => !i.read).length;
}

export function markRead(s: InboxState, pane: number): InboxState {
  const it = s.items[pane];
  if (!it || it.read) return s;
  return { ...s, items: { ...s.items, [pane]: { ...it, read: true } } };
}

export function markAllRead(s: InboxState): InboxState {
  if (!Object.values(s.items).some((i) => !i.read)) return s;
  const items: Record<number, InboxItem> = {};
  for (const i of Object.values(s.items)) items[i.pane] = { ...i, read: true };
  return { ...s, items };
}

export function setPreview(s: InboxState, pane: number, preview: string, session?: string): InboxState {
  const it = s.items[pane];
  if (!it) return s;
  return { ...s, items: { ...s.items, [pane]: { ...it, preview, ...(session ? { session } : {}) } } };
}

/** Descarta itens de panes que não existem mais ou que rodam outro agente (depois do F5). */
export function pruneInbox(s: InboxState, alive: Map<number, string>): InboxState {
  const items: Record<number, InboxItem> = {};
  for (const i of Object.values(s.items)) if (alive.get(i.pane) === i.agent) items[i.pane] = i;
  return { ...s, items };
}

export function serializeInbox(s: InboxState): string {
  return JSON.stringify(inboxList(s).slice(0, INBOX_MAX));
}

export function parseInbox(raw: string | null | undefined): InboxState {
  const s = emptyInbox();
  if (!raw) return s;
  try {
    const v: unknown = JSON.parse(raw);
    if (!Array.isArray(v)) return s;
    for (const x of v.slice(0, INBOX_MAX)) {
      if (!x || typeof x !== "object") continue;
      const i = x as Partial<InboxItem>;
      if (typeof i.pane !== "number" || (i.kind !== "waiting" && i.kind !== "ready") || typeof i.agent !== "string") continue;
      s.items[i.pane] = {
        pane: i.pane,
        kind: i.kind,
        at: typeof i.at === "number" ? i.at : 0,
        read: !!i.read,
        agent: i.agent,
        ...(typeof i.session === "string" ? { session: i.session } : {}),
        ...(typeof i.preview === "string" ? { preview: i.preview.slice(0, 400) } : {}),
      };
    }
  } catch {
    /* ignora */
  }
  return s;
}

const LINE_MAX = 160;
const clip = (l: string) => (l.length > LINE_MAX ? l.slice(0, LINE_MAX - 1) + "…" : l);

/** Resposta do agente (markdown) → até 2 linhas simples, do fim da resposta. */
export function textPreview(md: string, max = 2): string {
  const t = (md ?? "")
    .replace(/```[\s\S]*?(```|$)/g, "\n")
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/`+/g, "")
    .replace(/(\*\*|__|~~)/g, "");
  const lines = t
    .split("\n")
    .map((l) =>
      l
        .replace(/^\s*(#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)/, "")
        .replace(/\s+/g, " ")
        .trim(),
    )
    .filter((l) => l !== "" && !/^[-*_|=:\s]+$/.test(l));
  return lines.slice(-max).map(clip).join("\n");
}

const FRAME = /^[\s─━│┃╭╮╰╯┌┐└┘├┤┬┴┼═║╔╗╚╝╟╢▔▁]+$/;
const FOOTER =
  /\? for shortcuts|esc to (?:interrupt|cancel|stop)|ctrl\+c to|shift\+tab|bypass permissions|auto-accept|accept edits|context left|tokens? (?:used|left)|\/help for help/i;

/** Últimas linhas úteis da tela: sem moldura, caixa de entrada vazia e rodapé do TUI. */
export function screenPreview(raw: string | undefined, max = 2): string {
  if (!raw) return "";
  const lines = stripAnsi(raw)
    .split("\n")
    .map((l) =>
      l
        .replace(/^[\s│┃║]+/, "")
        .replace(/[\s│┃║]+$/, "")
        .replace(/^[●⏺⎿]\s*/u, "")
        .trim(),
    )
    .filter((l) => l !== "" && !FRAME.test(l) && !FOOTER.test(l) && !/^[>❯]\s*$/.test(l));
  return lines.slice(-max).map(clip).join("\n");
}

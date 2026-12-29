// Ferramentas › "Mensagens da ponte" (ponte_tela.go no Go). Funções puras e os pedidos,
// testados em tests/ponteMensagens.test.ts.
import { matchRanges } from "./chatSearch.ts";
import type { Connection } from "./connection.ts";

export interface BridgeAgent {
  id: string;
  name: string;
  side: string;
  tool?: string;
  pc?: string;
  cwd?: string;
  online: boolean;
  seen?: number;
  /** pausado só este agente, desde */
  paused?: number;
  /** guardadas, ainda não entregues */
  stored: number;
  /** entregues, sem leitura confirmada */
  unread: number;
  oldest?: number;
  /** este está fora e outro com o mesmo nome está ligado */
  twin?: string;
  twin_cwd?: string;
  twin_same?: boolean;
  dup?: boolean;
}

export interface BridgeOverview {
  enabled: boolean;
  paused_all: number;
  history: boolean;
  history_count: number;
  /** guardadas que um grupo com a ponte fechada retém */
  held?: number;
  agents: BridgeAgent[];
}

export interface BridgeMsg {
  id: number;
  from: string;
  from_id?: string;
  from_side?: string;
  from_pc?: string;
  to: string;
  to_id: string;
  at: number;
  state: string;
  state_at?: number;
  text?: string;
  /** o texto veio cortado (o inteiro sai em fetchText) */
  cut?: boolean;
  secret?: boolean;
  kind?: string;
  in_box?: boolean;
  offered?: boolean;
  no_text?: boolean;
  /** retida: um grupo com a ponte fechada separa os dois */
  held?: boolean;
}

export interface BridgePage {
  messages: BridgeMsg[];
  total: number;
  more: boolean;
  newer: boolean;
}

export interface EraseSel {
  ids?: number[];
  agent?: string;
  older_ms?: number;
  waiting?: boolean;
}

export interface EraseCount {
  waiting: number;
  delivered: number;
  old_client: number;
  notices: number;
  history: number;
  remote: number;
}

export interface BridgeQuery {
  agent?: string;
  q?: string;
  state?: "" | "guardada" | "entregue";
  olderMs?: number;
  upto?: number;
  around?: number;
}

export const HOUR = 3_600_000;
export const DAY = 24 * HOUR;

type Api = Pick<Connection, "api">;
const BASE = "/api/ponte/mensagens";

export function conversationPath(q: BridgeQuery): string {
  const p = new URLSearchParams();
  if (q.q?.trim()) p.set("q", q.q.trim());
  // a busca é sempre em todos os agentes
  else if (q.agent) p.set("id", q.agent);
  if (q.state) p.set("state", q.state);
  if (q.olderMs) p.set("older_ms", String(q.olderMs));
  if (q.upto) p.set("upto", String(q.upto));
  if (q.around) p.set("around", String(q.around));
  const s = p.toString();
  return `${BASE}/conversa${s ? `?${s}` : ""}`;
}

export const fetchOverview = (c: Api) => c.api<BridgeOverview>(BASE);
export const fetchMessages = (c: Api, q: BridgeQuery, signal?: AbortSignal) => c.api<BridgePage>(conversationPath(q), undefined, signal);
export const fetchText = async (c: Api, id: number) => (await c.api<{ text: string }>(`${BASE}/texto?id=${id}`)).text;
export const eraseMessages = (c: Api, sel: EraseSel, dry: boolean) => c.api<EraseCount>(`${BASE}/apagar`, { ...sel, dry });
export const pauseBridge = (c: Api, agent: string, on: boolean) => c.api(`${BASE}/pausar`, { agent, on });
export const interruptBridge = (c: Api) => c.api(`${BASE}/pausar`, { on: true, interrupt: true });
export const moveBox = (c: Api, agent: string, to: string) => c.api<{ moved: number }>(`${BASE}/mover`, { agent, to });
export const setHistory = (c: Api, on: boolean) => c.api(`${BASE}/historico`, { on });
export const clearHistory = (c: Api) => c.api<{ cleared: number }>(`${BASE}/historico`, { clear: true });

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** "agora", "há 5 min", "há 3 horas", "há 2 dias" */
export function ageText(at: number, now: number): string {
  const d = Math.max(0, now - at);
  if (d < 60_000) return "agora";
  if (d < HOUR) return `há ${Math.floor(d / 60_000)} min`;
  if (d < 2 * DAY) return `há ${plural(Math.floor(d / HOUR), "hora", "horas")}`;
  return `há ${Math.floor(d / DAY)} dias`;
}

export function dateText(at: number): string {
  const t = new Date(at);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(t.getDate())}/${p(t.getMonth() + 1)} ${p(t.getHours())}:${p(t.getMinutes())}`;
}

export function sideText(a: Pick<BridgeAgent, "side" | "pc">): string {
  if (a.pc) return a.pc;
  return a.side === "wsl" ? "WSL" : a.side === "windows" ? "Windows" : a.side === "mac" ? "Mac" : a.side === "rede" ? "outro PC" : a.side;
}

/** O estado como a tela mostra; "warn" = ainda não chegou ao agente. */
export function stateText(m: Pick<BridgeMsg, "state" | "offered" | "kind" | "held">): { text: string; tone: "warn" | "info" | "off" } {
  if (m.kind) return { text: "aviso da ponte", tone: "off" };
  if (m.held) return { text: "retida: a ponte de um grupo está fechada", tone: "warn" };
  switch (m.state) {
    case "guardada":
    case "enviada":
      return { text: "não entregue", tone: "warn" };
    case "entregue":
      return { text: "entregue, sem leitura confirmada", tone: "info" };
    case "lida":
      return { text: "lida", tone: "off" };
    case "venceu":
      return { text: "venceu sem ser lida", tone: "off" };
    case "apagada":
      return { text: "apagada por você", tone: "off" };
    default:
      return { text: m.state, tone: "off" };
  }
}

export function totals(agents: BridgeAgent[]): { stored: number; storedAgents: number; unread: number; pausedAgents: number } {
  const t = { stored: 0, storedAgents: 0, unread: 0, pausedAgents: 0 };
  for (const a of agents) {
    t.stored += a.stored;
    if (a.stored) t.storedAgents++;
    t.unread += a.unread;
    if (a.paused) t.pausedAgents++;
  }
  return t;
}

export function summaryText(agents: BridgeAgent[]): string {
  const t = totals(agents);
  const head = t.stored ? `${plural(t.stored, "não entregue", "não entregues")} em ${plural(t.storedAgents, "agente", "agentes")}` : "Nenhuma mensagem esperando entrega";
  return t.unread ? `${head} · ${plural(t.unread, "entregue", "entregues")} sem leitura confirmada` : head;
}

/** O aviso das retidas por "Ponte só dentro deste grupo" ("" = nenhuma). */
export function heldText(n: number | undefined): string {
  if (!n) return "";
  return `${plural(n, "mensagem retida", "mensagens retidas")}: a ponte de um grupo está fechada para quem é de fora. Para entregar, desligue a opção ou libere o agente em Ferramentas › Grupos de agentes. O prazo de cada mensagem continua contando.`;
}

/** O sinal discreto no menu Ferramentas ("" = nada pausado). */
export function pauseSign(v: Pick<BridgeOverview, "paused_all" | "agents"> | null): string {
  if (!v) return "";
  if (v.paused_all) return "pausada";
  const n = totals(v.agents).pausedAgents;
  return n ? plural(n, "agente pausado", "agentes pausados") : "";
}

export const eraseTotal = (c: EraseCount) => c.waiting + c.delivered + c.notices + c.history;

/** O texto da confirmação, com o que muda para quem apaga. */
export function confirmLines(c: EraseCount): string[] {
  const parts: string[] = [];
  if (c.waiting) parts.push(plural(c.waiting, "ainda não entregue", "ainda não entregues"));
  if (c.delivered) parts.push(plural(c.delivered, "entregue sem leitura confirmada", "entregues sem leitura confirmada"));
  if (c.notices) parts.push(plural(c.notices, "aviso da ponte", "avisos da ponte"));
  if (c.history) parts.push(plural(c.history, "só no histórico", "só no histórico"));
  const out: string[] = [];
  if (parts.length) out.push(`Apagar ${plural(eraseTotal(c), "mensagem", "mensagens")}: ${parts.join(", ")}?`);
  else out.push("Nada para apagar aqui.");
  if (c.waiting) out.push("O agente não vai receber as não entregues. Quem mandou vê “apagada pelo usuário”.");
  if (c.old_client)
    out.push(
      `${plural(c.old_client, "pode aparecer mesmo assim", "podem aparecer mesmo assim")}: já ${c.old_client === 1 ? "está" : "estão"} com uma sessão que abriu a ponte antes desta versão. Reconecte a ponte nela (/mcp) para valer.`,
    );
  if (c.remote) out.push(`${plural(c.remote, "já foi para outro PC e não pode ser apagada", "já foram para outro PC e não podem ser apagadas")} daqui.`);
  return out;
}

/** O texto em pedaços, com as palavras da busca marcadas (sem maiúsculas nem acentos). */
export function highlight(text: string, q: string): { text: string; hit: boolean }[] {
  const ranges = q
    .split(/\s+/)
    .filter(Boolean)
    .flatMap((w) => matchRanges(text, w))
    .sort((a, b) => a[0] - b[0]);
  const out: { text: string; hit: boolean }[] = [];
  let at = 0;
  let open: [number, number] | null = null;
  const close = () => {
    if (!open) return;
    if (open[0] > at) out.push({ text: text.slice(at, open[0]), hit: false });
    out.push({ text: text.slice(open[0], open[1]), hit: true });
    at = open[1];
    open = null;
  };
  for (const [s, e] of ranges) {
    if (open && s <= open[1]) open[1] = Math.max(open[1], e);
    else {
      close();
      open = [s, e];
    }
  }
  close();
  if (at < text.length) out.push({ text: text.slice(at), hit: false });
  return out;
}

/** A conversa em que a mensagem está: a do destino (ou a do remetente, se o destino sumiu da lista). */
export function conversationOf(m: Pick<BridgeMsg, "to_id" | "from_id">, agents: Pick<BridgeAgent, "id">[]): string {
  const has = (id?: string) => !!id && agents.some((a) => a.id === id);
  return has(m.to_id) ? m.to_id : has(m.from_id) ? m.from_id! : "";
}

export function bridgeError(e: unknown): string {
  if ((e as { status?: number } | null)?.status === 404) return "O Studio aberto é antigo e não tem esta tela. Feche e abra o Beth Studio.";
  return e instanceof Error ? e.message : String(e);
}

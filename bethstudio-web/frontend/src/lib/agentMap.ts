// O mapa em tela cheia de um grupo de agentes (agent_map_api.go): dados, textos, disposição dos
// cartões e caminho das linhas. Testado em tests/agentMap.test.ts.
// Desenho aprovado: docs/superpowers/specs/2026-12-29-grupos-de-agentes-maquete.html.

import type { Connection } from "./connection";
import { canOpen, type AgentState, type GroupMember, type LostAgent } from "./agentGroups.ts";

export interface MapUsage {
  requests: number;
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
}

export interface MapAct {
  /** unix (s) */
  at: number;
  kind: "pedido" | "ferramenta" | "texto" | "fim" | "parou";
  text: string;
}

export interface MapUse {
  /** ok | sem_arquivo | wsl_parada | erro | entrando (ainda sem conversa) */
  state: string;
  /** ausente = ainda contando, ou sem dados (state) */
  today?: MapUsage;
  all?: MapUsage;
  progress?: number;
  missing?: number;
  subagents?: number;
  cut?: boolean;
  acts?: MapAct[];
  pending?: boolean;
  title?: string;
}

export interface MapAgent extends GroupMember {
  use: MapUse;
}

export interface MapLink {
  a: string;
  b: string;
  count: number;
  /** perguntas sem resposta */
  open: number;
}

export interface AgentMapData {
  id: string;
  name: string;
  agents: MapAgent[];
  links: MapLink[];
  /** agentes novos que não subiram */
  lost?: LostAgent[];
  /** unix (s) do Studio */
  now: number;
  today?: MapUsage;
  no_data: number;
  history: { off: boolean; full: boolean };
}

export interface MapMessage {
  id: number;
  from: string;
  to: string;
  /** unix ms */
  at: number;
  state: string;
  text?: string;
  cut?: boolean;
  secret?: boolean;
  open?: boolean;
}

type Api = Pick<Connection, "api">;
const q = encodeURIComponent;

export const fetchMap = (conn: Api, group: string, agent = "") => conn.api<AgentMapData>(`/api/agent-groups/mapa?grupo=${q(group)}${agent ? `&agente=${q(agent)}` : ""}`);
export const fetchTalk = (conn: Api, group: string, a: string, b: string) =>
  conn.api<{ messages: MapMessage[]; total: number }>(`/api/agent-groups/mapa/conversa?grupo=${q(group)}&a=${q(a)}&b=${q(b)}`);

// ---------- ações do agente escolhido ----------

export type CardAction = "chat" | "terminal" | "resume";

/** O que dá para fazer com o agente; hasChat = o terminal dele tem a visão Chat. */
export function cardActions(a: Pick<MapAgent, "state" | "pane">, hasChat: boolean): CardAction[] {
  if (a.pane >= 0) return hasChat && a.state !== "entrando" ? ["chat", "terminal"] : ["terminal"];
  // "abrindo": o botão de retomar fica à vista, desligado
  return canOpen(a as GroupMember) || a.state === "abrindo" ? ["resume"] : [];
}

/**
 * Onde fica a barrinha de ações, em pontos da tela dentro da vista: abaixo do cartão; se não couber,
 * acima. area = a parte da vista que o painel lateral não cobre; bottom = a faixa dos controles.
 * null = o cartão não está à vista.
 */
export function actionBarAt(card: Rect, bar: { w: number; h: number }, area: { w: number; h: number }, gap = 8, bottom = 62): Pt | null {
  if (card.x + card.w <= 0 || card.x >= area.w || card.y + card.h <= 0 || card.y >= area.h) return null;
  const x = Math.max(8, Math.min(card.x + card.w / 2 - bar.w / 2, area.w - bar.w - 8));
  const below = card.y + card.h + gap;
  const above = card.y - gap - bar.h;
  const floor = area.h - bottom - bar.h;
  return { x, y: below <= floor ? Math.max(8, below) : above >= 8 ? Math.min(above, floor) : Math.max(8, floor) };
}

// ---------- textos ----------

export const compact = (n: number) =>
  n >= 999_950_000
    ? `${(n / 1e9).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} bi`
    : n >= 999_500
      ? `${(n / 1e6).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} mi`
      : n >= 1000
        ? `${Math.round(n / 1000)} mil`
        : String(n);

/** Tokens novos: entrada, escrita no cache e resposta. O relido do cache vai à parte. */
export const newTokens = (u: MapUsage) => u.input + u.output + u.cache_write;
export const requestsText = (n: number) => `${n.toLocaleString("pt-BR")} ${n === 1 ? "requisição" : "requisições"}`;

export function usageText(u: MapUse): string {
  if (u.state === "entrando") return "Uso: só depois de entrar";
  if (!u.today) return u.state === "ok" ? "Contando o uso de hoje…" : "Uso: sem dados";
  return u.today.requests ? `${requestsText(u.today.requests)}, ${compact(newTokens(u.today))} tokens hoje` : "Sem uso hoje";
}

/** Por que não há números ("" = há). */
export function noDataReason(u: MapUse): string {
  if (u.state === "wsl_parada") return u.today ? "O WSL deste agente está desligado: os números são da última leitura." : "O WSL deste agente está desligado. O mapa não o liga só para contar.";
  if (u.state === "sem_arquivo") return "Não achei a conversa deste agente gravada neste PC.";
  if (u.state === "erro") return "Não consegui ler a conversa deste agente agora.";
  return "";
}

const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);

/** O que o agente está fazendo: a última ação registrada na conversa. */
export function doingText(a: MapAgent): string {
  if (a.state === "entrando") return "Entrando no grupo…";
  if (a.state === "falhou" || a.state === "abrindo") return a.note || (a.state === "abrindo" ? "Abrindo…" : "Não abriu");
  const last = a.use.acts?.[a.use.acts.length - 1];
  if (a.state === "esperando") return last && a.use.pending && last.kind === "ferramenta" ? `Espera você: ${lower(last.text)}` : "Espera sua resposta no terminal";
  if (!last) return a.use.state === "ok" ? "Nenhuma ação registrada" : "Última ação: sem dados";
  if (a.state === "trabalhando") return last.kind === "fim" || last.kind === "pedido" || last.kind === "parou" ? "Preparando a resposta" : last.text;
  if (last.kind === "fim") return last.text;
  return `Última: ${lower(last.text)}`;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** Hora; se não é de hoje, o dia também. ms = unix ms. */
export function whenText(ms: number, now: number): string {
  const d = new Date(ms);
  const t = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return d.toDateString() === new Date(now).toDateString() ? t : `${pad(d.getDate())}/${pad(d.getMonth() + 1)} ${t}`;
}

export function messageState(m: MapMessage): string {
  if (m.open) return "sem resposta";
  if (m.state === "venceu") return "venceu sem ser lida";
  if (m.state === "guardada" || m.state === "enviada") return "ainda não entregue";
  if (m.state === "entregue") return "entregue, ainda não lida";
  return m.state;
}

export const toolPlace = (a: { side: string }) => `Claude Code no ${a.side === "wsl" ? "WSL" : a.side === "windows" ? "Windows" : "PC"}`;

export type NodeLook = "working" | "waiting" | "idle" | "busy" | "err" | "closed";
export const nodeLook = (s: AgentState): NodeLook =>
  s === "trabalhando" ? "working" : s === "esperando" ? "waiting" : s === "abrindo" || s === "entrando" ? "busy" : s === "falhou" ? "err" : s === "fechado" ? "closed" : "idle";

const ORDER: Record<NodeLook, number> = { waiting: 0, err: 1, working: 2, busy: 3, idle: 4, closed: 5 };
/** Na lista (tela estreita): quem espera a pessoa vem primeiro. */
export const byUrgency = (l: MapAgent[]) => [...l].sort((a, b) => ORDER[nodeLook(a.state)] - ORDER[nodeLook(b.state)]);

/** Ainda há conta andando: pergunta de novo logo. */
export const counting = (d: AgentMapData, selected: string) =>
  d.agents.some((a) => a.use.state === "ok" && (!a.use.today || (a.id === selected && !a.use.all)));

// ---------- disposição ----------

export const NODE_W = 248;
export const NODE_H = 132;
const PITCH_X = 390;
const PITCH_Y = 260;
const ASPECT = 1.8;

export interface Pt {
  x: number;
  y: number;
}
export type Positions = Record<string, Pt>;
type Who = Pick<GroupMember, "id" | "coordinator">;

/** Quem coordena quem, sem coordenador que não existe nem volta (A coordena B que coordena A). */
export function parents(agents: Who[]): Map<string, string> {
  const ids = new Set(agents.map((a) => a.id));
  const up = new Map<string, string>();
  for (const a of agents) {
    if (!a.coordinator || !ids.has(a.coordinator)) continue;
    let at: string | undefined = a.coordinator;
    while (at && at !== a.id) at = up.get(at);
    if (!at) up.set(a.id, a.coordinator);
  }
  return up;
}

interface Block {
  /** largura e altura em casas */
  w: number;
  h: number;
  at: [string, number, number][];
}

const cols = (n: number) => Math.max(1, Math.min(n, Math.ceil(Math.sqrt((n * ASPECT * PITCH_Y) / PITCH_X))));

function grid(ids: string[]): Block {
  const w = cols(ids.length);
  return { w, h: Math.ceil(ids.length / w), at: ids.map((id, i) => [id, i % w, Math.floor(i / w)]) };
}

/** Lado a lado, quebrando em faixas quando passa de `max` casas. */
function shelves(blocks: Block[], max: number): Block {
  const out: Block = { w: 0, h: 0, at: [] };
  let x = 0;
  let y = 0;
  let rowH = 0;
  for (const b of blocks) {
    if (x && x + b.w > max) {
      x = 0;
      y += rowH;
      rowH = 0;
    }
    for (const [id, bx, by] of b.at) out.at.push([id, bx + x, by + y]);
    x += b.w;
    rowH = Math.max(rowH, b.h);
    out.w = Math.max(out.w, x);
    out.h = y + rowH;
  }
  return out;
}

/** De cima para baixo, quem coordena no meio dos seus; muitos sem subordinado viram uma grade. */
export function autoLayout(agents: Who[]): Positions {
  const up = parents(agents);
  const kids = new Map<string, string[]>();
  for (const a of agents) {
    const p = up.get(a.id);
    if (p) kids.set(p, [...(kids.get(p) ?? []), a.id]);
  }
  const tree = (id: string): Block => {
    const mine = kids.get(id) ?? [];
    if (!mine.length) return { w: 1, h: 1, at: [[id, 0, 0]] };
    const leaves = mine.filter((k) => !kids.has(k));
    const parts = leaves.length > 5 ? [...mine.filter((k) => kids.has(k)).map(tree), grid(leaves)] : mine.map(tree);
    const below = shelves(parts, Infinity);
    const tops = below.at.filter(([k]) => mine.includes(k)).map(([, x]) => x);
    const x = (Math.min(...tops) + Math.max(...tops)) / 2;
    return { w: below.w, h: below.h + 1, at: [[id, x, 0], ...below.at.map(([k, bx, by]): [string, number, number] => [k, bx, by + 1])] };
  };
  const roots = agents.filter((a) => !up.has(a.id));
  const trees = roots.filter((a) => kids.has(a.id)).map((a) => tree(a.id));
  const alone = roots.filter((a) => !kids.has(a.id)).map((a) => a.id);
  const area = trees.reduce((s, b) => s + b.w * b.h, 0);
  const all = shelves(trees, Math.max(cols(area), ...trees.map((b) => b.w)));
  const g = grid(alone);
  if (alone.length) for (const [id, x, y] of g.at) all.at.push([id, x + Math.max(0, (all.w - g.w) / 2), y + all.h]);
  return Object.fromEntries(all.at.map(([id, x, y]) => [id, { x: x * PITCH_X, y: y * PITCH_Y }]));
}

interface Rect extends Pt {
  w: number;
  h: number;
}
const box = (p: Pt, pad = 0): Rect => ({ x: p.x - pad, y: p.y - pad, w: NODE_W + 2 * pad, h: NODE_H + 2 * pad });
const hit = (a: Rect, b: Rect) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

export const isFree = (pos: Positions, id: string, at: Pt) => Object.entries(pos).every(([k, o]) => k === id || !hit(box(at, 24), box(o, 0)));

/** O lugar livre mais perto de `at`, para um cartão não ficar em cima de outro. */
export function settle(pos: Positions, id: string, at: Pt): Pt {
  for (let r = 0; r < 6000; r += 20)
    for (let a = 0; a < 16; a++) {
      const p = { x: Math.round((at.x + Math.cos((a * Math.PI) / 8) * r) / 10) * 10, y: Math.round((at.y + Math.sin((a * Math.PI) / 8) * r) / 10) * 10 };
      if (isFree(pos, id, p)) return p;
      if (!r) break;
    }
  return at;
}

/** A posição que a pessoa arrastou; quem ainda não tem uma vai para um lugar livre. */
export function placeAll(agents: Who[], saved: Positions | undefined): Positions {
  const auto = autoLayout(agents);
  if (!saved || !agents.some((a) => saved[a.id])) return auto;
  const pos: Positions = {};
  for (const a of agents) if (saved[a.id]) pos[a.id] = saved[a.id];
  // quem chega fica junto dos outros, por mais longe que eles tenham sido arrastados
  const old = Object.values(pos);
  const near = (v: number, l: number[]) => Math.max(Math.min(...l), Math.min(Math.max(...l), v));
  for (const a of agents)
    if (!pos[a.id]) pos[a.id] = settle(pos, a.id, { x: near(auto[a.id].x, old.map((p) => p.x)), y: near(auto[a.id].y, old.map((p) => p.y)) });
  return pos;
}

// Guardada nas preferências da página (uiPrefsSync.ts leva a cópia para o PC).
const SAVED = "bethstudio.agentMap";
const SAVED_GROUPS = 50;
type Store = Pick<Storage, "getItem" | "setItem">;

function readSaved(st: Store): Record<string, Positions> {
  try {
    const v: unknown = JSON.parse(st.getItem(SAVED) ?? "{}");
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, Positions>) : {};
  } catch {
    return {};
  }
}

export function savedPositions(st: Store, group: string): Positions | undefined {
  const g = readSaved(st)[group];
  if (!g || typeof g !== "object") return undefined;
  const ok = Object.entries(g).filter(([, p]) => p && Number.isFinite(p.x) && Number.isFinite(p.y));
  return ok.length ? Object.fromEntries(ok) : undefined;
}

/** undefined = volta à disposição automática. */
export function savePositions(st: Store, group: string, pos: Positions | undefined): void {
  const all = readSaved(st);
  delete all[group];
  if (pos) all[group] = pos;
  try {
    st.setItem(SAVED, JSON.stringify(Object.fromEntries(Object.entries(all).slice(-SAVED_GROUPS))));
  } catch {
    /* sem espaço: vale só enquanto a tela está aberta */
  }
}

// ---------- linhas ----------

type XY = [number, number];
interface Port extends Pt {
  /** 0 direita, 1 baixo, 2 esquerda, 3 cima */
  d: number;
  k: string;
}

export interface Geometry {
  tree: { from: string; to: string; pts: XY[] }[];
  links: { link: Pick<MapLink, "a" | "b">; pts: XY[] }[];
}

const CELL = 10;
/** Passos do desvio, no desenho inteiro: acima disto, as linhas que faltam vão direto. */
const MAX_STEPS = 900_000;

const crosses = (pts: XY[], pos: Positions, skip: string[]) =>
  pts.slice(1).some(([bx, by], k) => {
    const [ax, ay] = pts[k];
    const r = { x: Math.min(ax, bx) - 1, y: Math.min(ay, by) - 1, w: Math.abs(bx - ax) + 2, h: Math.abs(by - ay) + 2 };
    return Object.entries(pos).some(([id, p]) => !skip.includes(id) && hit(r, box(p, 4)));
  });

/** De quem coordena até o coordenado, em ângulo reto; null = há um cartão no caminho. */
function treePath(pos: Positions, from: string, to: string): XY[] | null {
  const p = pos[from];
  const c = pos[to];
  const px = p.x + NODE_W / 2;
  const cx = c.x + NODE_W / 2;
  if (c.y - (p.y + NODE_H) < 50) return null;
  const m = Math.min(p.y + NODE_H + 54, c.y - 24);
  const direct: XY[] = [[px, p.y + NODE_H], [px, m], [cx, m], [cx, c.y]];
  if (!crosses(direct, pos, [from, to])) return direct;
  const gap = (PITCH_X - NODE_W) / 2;
  for (const x of [c.x - gap, c.x + NODE_W + gap]) {
    const way: XY[] = [[px, p.y + NODE_H], [px, m], [x, m], [x, c.y - 24], [cx, c.y - 24], [cx, c.y]];
    if (!crosses(way, pos, [from, to])) return way;
  }
  return null;
}

/** Sem desvio: passa por trás dos cartões. */
function straight(a: Port, b: Port): XY[] {
  const m = (a.x + b.x) / 2;
  return [[a.x, a.y], [m, a.y], [m, b.y], [b.x, b.y]];
}

function ports(pos: Positions, id: string): Port[] {
  const p = pos[id];
  const out: Port[] = [];
  for (const dx of [-90, -60, -30, 30, 60, 90]) {
    out.push({ x: p.x + NODE_W / 2 + dx, y: p.y, d: 3, k: `${id}t${dx}` }, { x: p.x + NODE_W / 2 + dx, y: p.y + NODE_H, d: 1, k: `${id}b${dx}` });
  }
  for (const dy of [-36, 0, 36]) {
    out.push({ x: p.x, y: p.y + NODE_H / 2 + dy, d: 2, k: `${id}l${dy}` }, { x: p.x + NODE_W, y: p.y + NODE_H / 2 + dy, d: 0, k: `${id}r${dy}` });
  }
  return out;
}

/** Caminho das linhas, desviando dos cartões e separando as paralelas. quick = sem desvio (arrastando). */
export function route(agents: Who[], pos: Positions, links: Pick<MapLink, "a" | "b">[], quick = false): Geometry {
  const geo: Geometry = { tree: [], links: [] };
  const rs = agents.map((a) => pos[a.id]);
  if (!rs.length) return geo;
  const up = parents(agents);
  const x0 = Math.floor((Math.min(...rs.map((p) => p.x)) - 130) / CELL) * CELL;
  const y0 = Math.floor((Math.min(...rs.map((p) => p.y)) - 90) / CELL) * CELL;
  const W = Math.ceil((Math.max(...rs.map((p) => p.x)) + NODE_W + 130 - x0) / CELL) + 1;
  const H = Math.ceil((Math.max(...rs.map((p) => p.y)) + NODE_H + 90 - y0) / CELL) + 1;
  quick ||= W * H > 250_000; // cartões arrastados para muito longe
  const size = quick ? 0 : W * H;
  const block = new Int16Array(size);
  const occH = new Uint8Array(size);
  const occV = new Uint8Array(size);
  const cost = new Float64Array(size * 4);
  const prev = new Int32Array(size * 4);
  const src = new Int16Array(size * 4);
  const stamp = new Int32Array(size * 4); // de qual busca são os valores
  let round = 0;
  let steps = 0;
  const gx = (x: number) => Math.max(0, Math.min(W - 1, Math.round((x - x0) / CELL)));
  const gy = (y: number) => Math.max(0, Math.min(H - 1, Math.round((y - y0) / CELL)));
  const paint = (p: Pt, pad: number, v: number) => {
    for (let j = gy(p.y - pad); j <= gy(p.y + NODE_H + pad); j++)
      for (let i = gx(p.x - pad); i <= gx(p.x + NODE_W + pad); i++) {
        const x = x0 + i * CELL;
        const y = y0 + j * CELL;
        if (x > p.x - pad && x < p.x + NODE_W + pad && y > p.y - pad && y < p.y + NODE_H + pad) block[j * W + i] = Math.max(block[j * W + i], v);
      }
  };
  if (!quick)
    for (const p of rs) {
      paint(p, 18, 25);
      paint(p, 6, 2000);
    }
  const mark = (pts: XY[]) => {
    if (quick) return;
    for (let k = 1; k < pts.length; k++) {
      const [ax, ay] = pts[k - 1];
      const [bx, by] = pts[k];
      const horiz = Math.abs(ay - by) < 1;
      const n = Math.ceil(Math.hypot(bx - ax, by - ay) / CELL);
      for (let s = 0; s <= n; s++) {
        const i = gx(ax + ((bx - ax) * s) / (n || 1));
        const j = gy(ay + ((by - ay) * s) / (n || 1));
        for (let o = -1; o <= 1; o++) {
          if (horiz) {
            if (j + o >= 0 && j + o < H) occH[(j + o) * W + i] = 1;
          } else if (i + o >= 0 && i + o < W) occV[j * W + i + o] = 1;
        }
      }
    }
  };

  const DX = [1, 0, -1, 0];
  const DY = [0, 1, 0, -1];
  /** A* por casas de 10 px, com custo por curva, por encostar em cartão e por andar sobre outra linha. */
  const search = (from: Port[], to: Port[]): { pts: XY[]; a: Port; b: Port } | null => {
    if (quick || !from.length || !to.length) return null;
    round++;
    const stub = (p: Port) => ({ i: gx(p.x + DX[p.d] * 20), j: gy(p.y + DY[p.d] * 20) });
    const goal = new Map<number, Port>();
    for (const p of to) {
      const s = stub(p);
      goal.set(s.j * W + s.i, p);
    }
    const tx = to.reduce((s, p) => s + stub(p).i, 0) / to.length;
    const ty = to.reduce((s, p) => s + stub(p).j, 0) / to.length;
    const heap: [number, number, number][] = [];
    const push = (e: [number, number, number]) => {
      heap.push(e);
      let i = heap.length - 1;
      while (i) {
        const u = (i - 1) >> 1;
        if (heap[u][0] <= heap[i][0]) break;
        [heap[u], heap[i]] = [heap[i], heap[u]];
        i = u;
      }
    };
    const pop = () => {
      const t = heap[0];
      const l = heap.pop()!;
      if (heap.length) {
        heap[0] = l;
        for (let i = 0; ; ) {
          let m = i * 2 + 1;
          if (m >= heap.length) break;
          if (m + 1 < heap.length && heap[m + 1][0] < heap[m][0]) m++;
          if (heap[i][0] <= heap[m][0]) break;
          [heap[i], heap[m]] = [heap[m], heap[i]];
          i = m;
        }
      }
      return t;
    };
    const h = (i: number, j: number) => Math.max(0, Math.abs(i - tx) + Math.abs(j - ty) - 12);
    const costOf = (s: number) => (stamp[s] === round ? cost[s] : Infinity);
    const set = (s: number, g: number, p: number) => {
      stamp[s] = round;
      cost[s] = g;
      prev[s] = p;
    };
    from.forEach((p, n) => {
      const s = stub(p);
      const st = (s.j * W + s.i) * 4 + p.d;
      set(st, block[s.j * W + s.i], -1);
      src[st] = n;
      push([cost[st] + h(s.i, s.j), st, cost[st]]);
    });
    let best: { s: number; p: Port } | null = null;
    let bestC = Infinity;
    while (heap.length) {
      const [f, s, g] = pop();
      if (f >= bestC) break;
      if (g > costOf(s)) continue;
      if (++steps > MAX_STEPS) return null;
      const c = s >> 2;
      const d = s & 3;
      const i = c % W;
      const j = (c / W) | 0;
      const p = goal.get(c);
      if (p) {
        const total = g + (d === (p.d + 2) % 4 ? 0 : d === p.d ? 60 : 6);
        if (total < bestC) {
          bestC = total;
          best = { s, p };
        }
      }
      for (let nd = 0; nd < 4; nd++) {
        if (nd === (d + 2) % 4) continue;
        const ni = i + DX[nd];
        const nj = j + DY[nd];
        if (ni < 0 || nj < 0 || ni >= W || nj >= H) continue;
        const nc = nj * W + ni;
        const horiz = nd % 2 === 0;
        const ng = g + 1 + (nd !== d ? 7 : 0) + block[nc] + ((horiz ? occH : occV)[nc] ? 14 : 0) + ((horiz ? occV : occH)[nc] ? 3 : 0);
        const ns = nc * 4 + nd;
        if (ng < costOf(ns)) {
          set(ns, ng, s);
          push([ng + h(ni, nj), ns, ng]);
        }
      }
    }
    if (!best) return null;
    const cells: XY[] = [];
    let first = best.s;
    for (let s = best.s; s >= 0; s = prev[s]) {
      const c = s >> 2;
      cells.push([x0 + (c % W) * CELL, y0 + ((c / W) | 0) * CELL]);
      first = s;
    }
    cells.reverse();
    const a = from[src[first]];
    const b = best.p;
    // encaixa as pontas nas portas sem criar diagonais
    const snap = (arr: XY[], p: Port) => {
      const k = p.d % 2 === 0 ? 1 : 0;
      const old = arr[0][k];
      for (const c of arr) {
        if (c[k] !== old) break;
        c[k] = k ? p.y : p.x;
      }
    };
    snap(cells, a);
    cells.reverse();
    snap(cells, b);
    cells.reverse();
    return { pts: tidy([[a.x, a.y], ...cells, [b.x, b.y]], a.d % 2 === 1), a, b };
  };

  for (const a of agents) {
    const p = up.get(a.id);
    if (!p) continue;
    const from: Port = { x: pos[p].x + NODE_W / 2, y: pos[p].y + NODE_H, d: 1, k: "" };
    const to: Port = { x: pos[a.id].x + NODE_W / 2, y: pos[a.id].y, d: 3, k: "" };
    const pts = treePath(pos, p, a.id) ?? search([from], [to])?.pts ?? straight(from, to);
    geo.tree.push({ from: p, to: a.id, pts });
    mark(pts);
  }
  const used = new Set<string>();
  const dist = (l: Pick<MapLink, "a" | "b">) => Math.hypot(pos[l.a].x - pos[l.b].x, pos[l.a].y - pos[l.b].y);
  for (const l of links.filter((k) => pos[k.a] && pos[k.b]).sort((m, n) => dist(m) - dist(n))) {
    // muitas linhas no mesmo cartão: as portas se repetem
    const free = (id: string) => {
      const all = ports(pos, id);
      const left = all.filter((p) => !used.has(p.k));
      return left.length ? left : all;
    };
    const r = search(free(l.a), free(l.b));
    if (r) {
      used.add(r.a.k).add(r.b.k);
      mark(r.pts);
      geo.links.push({ link: l, pts: r.pts });
      continue;
    }
    const right = pos[l.a].x <= pos[l.b].x;
    const side = (id: string, d: number): Port => ({ x: pos[id].x + (d === 0 ? NODE_W : 0), y: pos[id].y + NODE_H / 2, d, k: "" });
    geo.links.push({ link: l, pts: straight(side(l.a, right ? 0 : 2), side(l.b, right ? 2 : 0)) });
  }
  return geo;
}

/** Tira os pontos no meio de uma reta e troca a diagonal pequena por um degrau. */
function tidy(pts: XY[], vertical: boolean): XY[] {
  const near = (a: number, b: number) => Math.abs(a - b) < 0.5;
  const out: XY[] = [pts[0]];
  for (let k = 1; k < pts.length - 1; k++) {
    const p = out[out.length - 1];
    const c = pts[k];
    const n = pts[k + 1];
    if ((near(p[0], c[0]) && near(c[0], n[0])) || (near(p[1], c[1]) && near(c[1], n[1])) || (near(p[0], c[0]) && near(p[1], c[1]))) continue;
    out.push(c);
  }
  out.push(pts[pts.length - 1]);
  for (let k = 1; k < out.length; k++) {
    const p = out[k - 1];
    const c = out[k];
    if (Math.abs(p[0] - c[0]) < 0.6 || Math.abs(p[1] - c[1]) < 0.6) continue;
    const m = vertical ? (p[1] + c[1]) / 2 : (p[0] + c[0]) / 2;
    out.splice(k, 0, ...(vertical ? ([[p[0], m], [c[0], m]] as XY[]) : ([[m, p[1]], [m, c[1]]] as XY[])));
    k += 2;
  }
  return out;
}

/** O traço, com os cantos arredondados. */
export function pathD(pts: XY[]): string {
  const f = (v: number) => Math.round(v * 10) / 10;
  let s = `M${f(pts[0][0])} ${f(pts[0][1])}`;
  for (let k = 1; k < pts.length - 1; k++) {
    const [p, c, n] = [pts[k - 1], pts[k], pts[k + 1]];
    const l1 = Math.hypot(c[0] - p[0], c[1] - p[1]) || 1;
    const l2 = Math.hypot(n[0] - c[0], n[1] - c[1]) || 1;
    const r = Math.min(9, l1 / 2, l2 / 2);
    s += `L${f(c[0] + ((p[0] - c[0]) / l1) * r)} ${f(c[1] + ((p[1] - c[1]) / l1) * r)}Q${f(c[0])} ${f(c[1])} ${f(c[0] + ((n[0] - c[0]) / l2) * r)} ${f(c[1] + ((n[1] - c[1]) / l2) * r)}`;
  }
  const e = pts[pts.length - 1];
  return `${s}L${f(e[0])} ${f(e[1])}`;
}

export const linkKey = (l: Pick<MapLink, "a" | "b">) => `${l.a}|${l.b}`;
export const wireWidth = (n: number) => Math.min(9, 1.5 + n * 0.26);
export const openText = (n: number) => `${n} sem resposta`;

/** Quanto o número cresce de longe, para continuar legível (1 = de perto, com o "sem resposta" escrito). */
export const labelScale = (k: number) => (k >= FAR_ZOOM ? 1 : Math.max(1, Math.ceil((0.85 / Math.max(k, FIT_ZOOM)) * 4) / 4));

/** O número de cada linha: sobre ela, sem tocar cartão nem outro número. */
export function placeLabels(pos: Positions, links: { link: MapLink; pts: XY[] }[], taken0: Rect[] = [], scale = 1): Rect[] {
  const taken = [...taken0];
  const nodes = Object.values(pos).map((p) => box(p, 4));
  const segs = links.flatMap((l, n) =>
    l.pts.slice(1).map((b, k) => {
      const a = l.pts[k];
      return { n, r: { x: Math.min(a[0], b[0]) - 4, y: Math.min(a[1], b[1]) - 4, w: Math.abs(b[0] - a[0]) + 8, h: Math.abs(b[1] - a[1]) + 8 } };
    }),
  );
  return links.map(({ link, pts }, n) => {
    const digits = String(link.count).length;
    const w = scale * ((link.open && scale === 1 ? 104 + 7 * String(link.open).length : 20) + 8 * digits);
    const h = 22 * scale;
    const samples: { x: number; y: number; at: number }[] = [];
    let len = 0;
    for (let k = 1; k < pts.length; k++) {
      const [a, b] = [pts[k - 1], pts[k]];
      const l = Math.hypot(b[0] - a[0], b[1] - a[1]);
      for (let s = 0; s < l; s += 8) samples.push({ x: a[0] + ((b[0] - a[0]) * s) / l, y: a[1] + ((b[1] - a[1]) * s) / l, at: len + s });
      len += l;
    }
    let best: Rect = { x: pts[0][0], y: pts[0][1], w, h };
    let score = Infinity;
    for (const step of [0, -16, 16, -32, 32, -64, 64]) {
      const off = step * scale;
      if (score < 1e4) break; // já há um lugar que não toca em nada
      for (const s of samples)
        for (const vert of off ? [false, true] : [false]) {
          const r = { x: s.x - w / 2 + (vert ? 0 : off), y: s.y - h / 2 + (vert ? off : 0), w, h };
          let v = Math.abs(s.at - len / 2) * 0.05 + Math.abs(off) * 3;
          for (const o of nodes) if (hit(r, o)) v += 1e6;
          for (const o of taken) if (hit(r, o)) v += 1e5;
          if (v < score) for (const g of segs) if (g.n !== n && hit(r, g.r)) v += 40;
          if (v < score) {
            score = v;
            best = r;
          }
        }
    }
    taken.push(best);
    return best;
  });
}

export interface View extends Pt {
  k: number;
}
export const MIN_ZOOM = 0.2;
export const MAX_ZOOM = 2;
/** Abaixo disto o texto normal não se lê: o cartão mostra só nome e situação, maiores. */
export const FAR_ZOOM = 0.62;

/** Enquadra tudo. */
/** Longe demais, os nomes não se leem: "Ajustar à tela" para aqui (o − vai além). */
export const FIT_ZOOM = 0.3;

export function fitView(pos: Positions, geo: Geometry, width: number, height: number): View {
  const pts: XY[] = [
    ...geo.links.flatMap((l) => l.pts),
    ...geo.tree.flatMap((l) => l.pts),
    ...Object.values(pos).flatMap((p): XY[] => [
      [p.x - 10, p.y - 10],
      [p.x + NODE_W + 10, p.y + NODE_H + 10],
    ]),
  ];
  if (!pts.length || width <= 0 || height <= 0) return { x: 0, y: 0, k: 1 };
  const x0 = Math.min(...pts.map((p) => p[0])) - 24;
  const x1 = Math.max(...pts.map((p) => p[0])) + 24;
  const y0 = Math.min(...pts.map((p) => p[1])) - 16;
  const y1 = Math.max(...pts.map((p) => p[1])) + 16;
  const k = Math.max(FIT_ZOOM, Math.min(1.15, width / (x1 - x0), height / (y1 - y0)));
  // o que não cabe nem assim começa pelo alto; o resto aparece arrastando
  return { k, x: (width - (x1 - x0) * k) / 2 - x0 * k, y: Math.max(0, (height - (y1 - y0) * k) / 2) - y0 * k };
}

/**
 * Deixa à vista os cartões que acabaram de entrar: a mesma vista se já aparecem inteiros; senão
 * centraliza neles, sem mudar o zoom (só afasta quando nem assim cabem juntos).
 */
export function reveal(v: View, cards: Pt[], width: number, height: number): View {
  if (!cards.length || width <= 0 || height <= 0) return v;
  const x0 = Math.min(...cards.map((p) => p.x));
  const x1 = Math.max(...cards.map((p) => p.x)) + NODE_W;
  const y0 = Math.min(...cards.map((p) => p.y));
  const y1 = Math.max(...cards.map((p) => p.y)) + NODE_H;
  if (v.x + x0 * v.k >= 0 && v.x + x1 * v.k <= width && v.y + y0 * v.k >= 0 && v.y + y1 * v.k <= height) return v;
  if ((x1 - x0) * v.k <= width && (y1 - y0) * v.k <= height) return { k: v.k, x: width / 2 - ((x0 + x1) / 2) * v.k, y: height / 2 - ((y0 + y1) / 2) * v.k };
  return fitView(Object.fromEntries(cards.map((p, i) => [String(i), p])), { tree: [], links: [] }, width, height);
}

/** Zoom em torno de um ponto da tela. */
export function zoomAt(v: View, factor: number, cx: number, cy: number): View {
  const k = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, v.k * factor));
  return { k, x: cx - ((cx - v.x) * k) / v.k, y: cy - ((cy - v.y) * k) / v.k };
}

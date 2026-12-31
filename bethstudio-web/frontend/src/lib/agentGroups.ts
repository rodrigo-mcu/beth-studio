// "Grupos de agentes" (agent_groups_api.go). Testado em tests/agentGroups.test.ts.

import type { Connection } from "./connection";
import { cwdFromPickedFolder } from "./agents.ts";
import { wslFromUNC } from "./folderBrowser.ts";
import { limitError } from "./limitStopped.ts";

export type AgentState = "fechado" | "abrindo" | "falhou" | "hibernado" | "trabalhando" | "esperando" | "parado" | "aberto" | "entrando";

export interface GroupMember {
  id: string;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** id do agente que coordena este */
  coordinator?: string;
  state: AgentState;
  /** o que está sendo feito, ou por que não abriu */
  note?: string;
  /** falhou só pelo tamanho da conversa: "Abrir mesmo assim" */
  can_force?: boolean;
  /** -1 = sem terminal */
  pane: number;
}

export interface AgentGroup {
  id: string;
  name: string;
  members: GroupMember[];
  /** abertos pela ponte por um membro, ou pela pessoa aqui, ainda sem conversa registrada */
  pending?: GroupMember[];
  /** agentes novos que não subiram */
  lost?: LostAgent[];
  /** "Ponte só dentro deste grupo" (ponte_grupos.go) */
  bridge_only?: boolean;
  /** quem de fora a pessoa liberou para falar com o grupo */
  guests?: GroupGuest[];
}

export interface LostAgent {
  id: string;
  text: string;
  /** -1 = o terminal não existe mais */
  pane: number;
}

/** Um lado em que dá para abrir um agente novo (agent_groups_new.go). */
export interface NewPlace {
  id: string;
  label: string;
  side: "windows" | "wsl" | "local";
  distro?: string;
  /** a pasta mais comum do grupo ("" = nenhuma) */
  folder: string;
  folders: string[];
  claudes: { id: string; label: string }[];
  /** o que a maioria do grupo usa */
  claude: string;
}

export interface NewAgent {
  place: string;
  cwd: string;
  name: string;
  claude: string;
}

export interface GroupGuest {
  id: string;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** -1 = fechado */
  pane: number;
  /** o grupo dele também é fechado e não liberou ninguém deste: ainda não se falam */
  other?: string;
}

/** Um agente aberto que pode entrar num grupo. */
export interface OpenAgent {
  pane: number;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** id do grupo em que já está */
  group?: string;
}

type Api = Pick<Connection, "api">;
type Answer = { ok: boolean; error?: string };

export const groupsError = limitError; // 404 = o Studio em execução ainda não tem a rota

export const fetchGroups = async (conn: Api): Promise<AgentGroup[]> => (await conn.api<{ groups: AgentGroup[] }>("/api/agent-groups")).groups;
export const fetchOpenAgents = async (conn: Api): Promise<OpenAgent[]> => (await conn.api<{ open: OpenAgent[] }>("/api/agent-groups?abertos=1")).open;

export type GroupAction = "criar" | "renomear" | "apagar" | "adicionar" | "remover" | "coordenador" | "abrir" | "ponte" | "liberar" | "bloquear";

export interface GroupRequest {
  group?: string;
  name?: string;
  panes?: number[];
  member?: string;
  members?: string[];
  coordinator?: string;
  force?: boolean;
  on?: boolean;
}

export async function groupAction(conn: Api, action: GroupAction, body: GroupRequest): Promise<void> {
  const r = await conn.api<Answer>(`/api/agent-groups/${action}`, body);
  if (!r.ok) throw new Error(r.error || "Não deu certo.");
}

export const fetchNewPlaces = (conn: Api, group: string) => conn.api<{ places: NewPlace[]; place: string }>(`/api/agent-groups/novo?grupo=${encodeURIComponent(group)}`);

/** Abre o terminal já com o lugar no grupo; o Claude sobe depois. */
export async function openNewAgent(conn: Api, group: string, a: NewAgent): Promise<{ pane: number; id: string; name: string }> {
  const r = await conn.api<Answer & { pane: number; id: string; name: string }>("/api/agent-groups/novo", { group, ...a });
  if (!r.ok) throw new Error((r.error || "Não deu certo.").replace(/^./, (c) => c.toUpperCase()));
  return r;
}

/** O nome que o agente novo recebe se a pessoa não der um: o da pasta. */
export const folderName = (path: string) => path.split(/[\\/]+/).filter(Boolean).pop() ?? "";

/** Já há alguém no grupo com este nome? */
export function nameInGroup(g: Pick<AgentGroup, "members" | "pending">, name: string): boolean {
  const key = (s: string) => s.trim().replace(/\s+/g, " ").toLowerCase();
  return !!key(name) && [...g.members, ...(g.pending ?? [])].some((m) => key(m.name) === key(name));
}

/** Pasta escolhida no Windows, como o lado a escreve; erro = é de outro WSL. */
export function pickedFolder(p: NewPlace, picked: string): string {
  const unc = wslFromUNC(picked);
  if (p.side === "wsl" && unc && unc.distro.toLowerCase() !== p.distro?.toLowerCase()) throw new Error(`Esta pasta é do WSL ${unc.distro}, não do ${p.distro}.`);
  if (p.side === "windows" && unc) throw new Error("Esta pasta é do WSL. Em “Onde”, escolha o WSL.");
  return cwdFromPickedFolder(picked, p.side === "wsl" ? "wsl.default" : p.side);
}

/** Agente que "Abrir grupo" vai abrir. */
export const canOpen = (m: GroupMember) => m.state === "fechado" || m.state === "falhou";

/** O botão que abre um agente sem terminal. */
export const resumeLabel = (m: GroupMember) => (m.can_force ? "Abrir mesmo assim" : canOpen(m) ? "Retomar conversa" : "Abrindo…");

/** Agentes abertos que ainda dá para liberar: nem do grupo, nem já liberados. */
export const guestChoices = (g: AgentGroup, open: OpenAgent[]) => open.filter((a) => a.group !== g.id && !g.guests?.some((x) => x.pane === a.pane));

/** A marca no cartão ("" = ponte aberta, o normal). */
export function bridgeMark(g: AgentGroup): string {
  if (!g.bridge_only) return "";
  const n = g.guests?.length ?? 0;
  return n ? `Ponte só no grupo, mais ${n} de fora` : "Ponte só no grupo";
}

export const agentsText = (n: number) => (n === 1 ? "1 agente" : `${n} agentes`);

export type StateTone = "ok" | "warn" | "err" | "busy" | "quiet" | "open" | "off";

const STATES: Record<AgentState, { one: string; many: string; tone: StateTone; help: string }> = {
  trabalhando: { one: "trabalhando", many: "trabalhando", tone: "ok", help: "O agente está respondendo ou usando ferramentas." },
  esperando: { one: "esperando você", many: "esperando você", tone: "warn", help: "O agente fez uma pergunta ou pediu permissão e espera sua resposta." },
  abrindo: { one: "abrindo", many: "abrindo", tone: "busy", help: "O Studio está abrindo o agente." },
  entrando: { one: "entrando…", many: "entrando…", tone: "busy", help: "Outro agente do grupo acabou de abri-lo. Ele entra no grupo quando a conversa dele for registrada." },
  parado: { one: "parado", many: "parados", tone: "quiet", help: "Terminou o que fazia e está pronto para um pedido novo." },
  aberto: { one: "aberto", many: "abertos", tone: "open", help: "O terminal está aberto, mas ainda não dá para saber o que o agente está fazendo." },
  hibernado: { one: "hibernado", many: "hibernados", tone: "quiet", help: "O agente está dormindo para poupar memória. A conversa está guardada." },
  falhou: { one: "não abriu", many: "não abriram", tone: "err", help: "Não abriu. O motivo aparece em “Agentes”." },
  fechado: { one: "fechado", many: "fechados", tone: "off", help: "Não há terminal aberto. “Abrir” retoma a conversa de onde parou." },
};

/** A explicação da situação, para a dica do mouse. */
export const stateHelp = (s: AgentState) => STATES[s]?.help ?? "";
export const stateText = (s: AgentState) => STATES[s]?.one ?? s;
export const stateTone = (s: AgentState): StateTone => STATES[s]?.tone ?? "quiet";

/** "2 trabalhando", "1 fechado"… só os que existem, na ordem de importância. */
export function groupCounts(g: { id?: string; name?: string; members: { state: AgentState }[] }): { state: AgentState; text: string }[] {
  return (Object.keys(STATES) as AgentState[]).flatMap((state) => {
    const n = g.members.filter((m) => m.state === state).length;
    return n ? [{ state, text: `${n} ${n === 1 ? STATES[state].one : STATES[state].many}` }] : [];
  });
}

export interface GroupSummary {
  /** quantos "Abrir grupo" vai abrir */
  closed: number;
  allClosed: boolean;
  opening: boolean;
  waiting: boolean;
  failed: boolean;
  callout: string;
}

export function groupSummary(g: AgentGroup): GroupSummary {
  const n = g.members.length;
  const closed = g.members.filter(canOpen).length;
  const opening = g.members.filter((m) => m.state === "abrindo").length;
  const waiting = g.members.filter((m) => m.state === "esperando");
  const failed = g.members.filter((m) => m.state === "falhou").length;
  const allClosed = n > 0 && closed === n;
  let callout = "";
  if (opening) callout = `Abrindo ${agentsText(opening)}, alguns por vez.`;
  else if (failed) callout = failed === 1 ? "1 agente não abriu. O motivo aparece abaixo, em “Agentes”." : `${failed} agentes não abriram. Os motivos aparecem abaixo, em “Agentes”.`;
  else if (waiting.length) callout = waiting.length === 1 ? `${waiting[0].name} espera sua resposta.` : `${waiting.length} agentes esperam sua resposta.`;
  else if (allClosed) callout = n === 1 ? "“Abrir grupo” retoma a conversa de onde parou." : `“Abrir grupo” retoma as ${n} conversas de onde pararam.`;
  return { closed, allClosed, opening: opening > 0, waiting: waiting.length > 0, failed: failed > 0, callout };
}

/** Quem pode coordenar este agente: todos, menos ele e quem está abaixo dele. */
export function coordinatorChoices(g: AgentGroup, member: string): GroupMember[] {
  const byId = new Map(g.members.map((m) => [m.id, m]));
  const below = (id: string) => {
    const seen = new Set<string>();
    for (let at: string | undefined = id; at && !seen.has(at); at = byId.get(at)?.coordinator) {
      if (at === member) return true;
      seen.add(at);
    }
    return false;
  };
  return g.members.filter((m) => !below(m.id));
}

export interface TreeNode {
  id: string;
  /** em colunas: cada agente sem subordinado ocupa uma, e quem coordena fica no meio dos seus */
  x: number;
  /** nível: 0 = sem coordenador */
  y: number;
  parent?: string;
}

/** A árvore de quem coordena quem; vazia se ninguém coordena. Sem linhas cruzadas. */
export function groupTree(g: AgentGroup): { nodes: TreeNode[]; columns: number; levels: number } {
  const byId = new Map(g.members.map((m) => [m.id, m]));
  const nodes: TreeNode[] = [];
  let columns = 0;
  let levels = 0;
  if (!g.members.some((m) => m.coordinator && byId.has(m.coordinator))) return { nodes, columns, levels };
  const seen = new Set<string>();
  const place = (m: GroupMember, y: number, parent?: string): number => {
    seen.add(m.id);
    levels = Math.max(levels, y + 1);
    const xs: number[] = [];
    for (const k of g.members) if (k.coordinator === m.id && !seen.has(k.id)) xs.push(place(k, y + 1, m.id));
    const x = xs.length ? (xs[0] + xs[xs.length - 1]) / 2 : columns++ + 0.5;
    nodes.push({ id: m.id, x, y, parent });
    return x;
  };
  for (const m of g.members) if (!m.coordinator || !byId.has(m.coordinator)) place(m, 0);
  for (const m of g.members) if (!seen.has(m.id)) place(m, 0); // cadastro em círculo: não some
  return { nodes, columns, levels };
}

export interface Drawing {
  width: number;
  height: number;
  boxW: number;
  boxH: number;
  /** x e y são o centro do retângulo */
  boxes: { id: string; x: number; y: number }[];
  /** caminhos em ângulo reto, de quem coordena até o coordenado */
  lines: { id: string; d: string }[];
}

/** O desenho do cartão: retângulos e linhas que cabem em qualquer tamanho de grupo. */
export function groupDrawing(g: AgentGroup): Drawing | null {
  const { nodes, columns, levels } = groupTree(g);
  if (!nodes.length) return null;
  const width = 280;
  const height = Math.min(220, Math.max(72, levels * 28));
  const colW = width / columns;
  const rowH = height / levels;
  const boxW = Math.min(36, colW * 0.75);
  const boxH = Math.min(14, rowH * 0.6);
  const at = new Map(nodes.map((n) => [n.id, { x: n.x * colW, y: (n.y + 0.5) * rowH }]));
  const r = (v: number) => Math.round(v * 10) / 10;
  const boxes = g.members.map((m) => ({ id: m.id, x: r(at.get(m.id)!.x), y: r(at.get(m.id)!.y) }));
  const lines = nodes.flatMap((n) => {
    if (!n.parent) return [];
    const p = at.get(n.parent)!;
    const c = at.get(n.id)!;
    return [{ id: n.id, d: `M${r(p.x)} ${r(p.y + boxH / 2)}V${r((p.y + c.y) / 2)}H${r(c.x)}V${r(c.y - boxH / 2)}` }];
  });
  return { width, height, boxW: r(boxW), boxH: r(boxH), boxes, lines };
}

/** As duas últimas pastas; o caminho inteiro vai na dica do mouse. */
export function shortPath(path: string): string {
  const sep = path.includes("\\") ? "\\" : "/";
  const parts = path.split(/[\\/]+/).filter(Boolean);
  return parts.length > 3 ? ["…", ...parts.slice(-2)].join(sep) : path;
}

/** Esc fecha primeiro o que foi aberto por último (confirmação, escolha, edição). */
export function escStack() {
  const layers: { close: () => void }[] = [];
  return {
    push(close: () => void) {
      const layer = { close };
      layers.push(layer);
      return () => {
        const i = layers.indexOf(layer);
        if (i >= 0) layers.splice(i, 1);
      };
    },
    /** false = nada aberto por dentro: quem chamou fecha a janela */
    pop() {
      const top = layers.pop();
      top?.close();
      return !!top;
    },
  };
}

/** Tab preso na janela: o índice para onde pular, ou null para o navegador seguir sozinho. */
export function trapTab(count: number, index: number, back: boolean): number | null {
  if (!count) return null;
  if (index < 0) return back ? count - 1 : 0;
  if (back && index === 0) return count - 1;
  if (!back && index === count - 1) return 0;
  return null;
}

/** De quanto em quanto tempo a tela se atualiza (só enquanto está aberta). */
export const pollEvery = (groups: AgentGroup[] | null) => (groups?.some((g) => [...g.members, ...(g.pending ?? [])].some((m) => m.state === "abrindo")) ? 1500 : 5000);

/** A busca da escolha de agentes: todas as palavras, no nome, na pasta ou no lado; sem acento. */
export function findAgents<T extends { name: string; cwd: string; side: string; distro?: string }>(list: T[], q: string): T[] {
  const plain = (s: string) => s.normalize("NFD").replace(/\p{Mn}+/gu, "").toLowerCase();
  const words = plain(q).split(/\s+/).filter(Boolean);
  return list.filter((a) => {
    const text = plain([a.name, a.cwd, a.side, a.distro ?? ""].join(" "));
    return words.every((w) => text.includes(w));
  });
}

// Página de início: aparece quando nenhuma aba tem terminal (start_page.go no Go).
// Oferece pôr de volta a organização de abas de antes, recriar terminais de uma lista
// guardada, abrir os terminais do host que não estão em aba nenhuma e mostra um resumo.
// Funções puras, testadas em tests/startPage.test.ts.
import * as L from "./layout.ts";
import type { PaneInfo } from "./types.ts";
import { cwdPath } from "./panes.ts";
import { lastFolder } from "./search.ts";

export interface StartLeaf {
  /** id no host em que a aba foi gravada */
  old: number;
  /** id de agora; -1 = não está no host */
  pane: number;
  title?: string;
  cwd?: string;
  tool?: string;
  /** host: o mesmo terminal · restaurado: recriado pela restauração · titulo: achado pelo título */
  how?: string;
}

export interface StartTab {
  id: string;
  name: string;
  /** a árvore com os ids de agora; folha que não está no host vem com gone */
  root: L.LayoutNode | null;
  leaves: StartLeaf[];
}

export interface StartLayout {
  id: string;
  source: string;
  saved_at: string;
  host_id?: string;
  tabs: StartTab[];
  terminals: number;
  found: number;
}

export interface StartSpec {
  pane_id: number;
  kind: string;
  distro?: string;
  cwd?: string;
  title?: string;
  tool?: string;
  agent?: boolean;
}

export interface StartList {
  id: string;
  label: string;
  saved_at: string;
  host_id: string;
  total: number;
  missing: StartSpec[];
}

export interface StartRestore {
  at: string;
  from: string;
  total: number;
  recreated: number;
  failed: number;
  pending: number;
}

export interface StartStats {
  host_id: string;
  host_started?: string;
  uptime_sec?: number;
  procs?: number;
  consoles?: number;
  restoring: boolean;
  last_restore?: StartRestore;
  restore_log: { at: string; text: string }[];
}

export interface StartView {
  layouts: StartLayout[];
  lists: StartList[];
  stats: StartStats;
}

/** O Go recusa mais que isso (layout.go maxTabs). */
export const MAX_TABS = 30;

/** Nenhuma aba aberta tem terminal vivo. */
export function layoutIsEmpty(l: L.Layout): boolean {
  return L.livePanes(l).size === 0;
}

/** A organização sugerida: a que acha mais terminais no host; no empate, a mais nova. */
export function defaultLayout(v: StartView): StartLayout | null {
  let best: StartLayout | null = null;
  for (const c of v.layouts) if (c.found > 0 && (!best || c.found > best.found)) best = c;
  return best;
}

/** As listas que ainda têm terminais faltando no host. */
export function usefulLists(v: StartView): StartList[] {
  return v.lists.filter((l) => l.missing.length > 0);
}

/** A lista sugerida: a do mesmo host da organização escolhida; senão a que mais falta. */
export function defaultList(v: StartView, layout: StartLayout | null): StartList | null {
  const lists = usefulLists(v);
  const same = layout?.host_id ? lists.find((l) => l.host_id === layout.host_id) : undefined;
  if (same) return same;
  let best: StartList | null = null;
  for (const l of lists) if (!best || l.missing.length > best.missing.length) best = l;
  return best;
}

/** Tira da árvore as folhas encerradas e as que não estão vivas. */
export function keepAlive(node: L.LayoutNode | null, alive: Set<number>): L.LayoutNode | null {
  if (!node) return null;
  if (node.type === "leaf") return node.gone || node.pane < 0 || !alive.has(node.pane) ? null : { type: "leaf", pane: node.pane, title: node.title, cwd: node.cwd, tool: node.tool };
  const kids: L.LayoutNode[] = [];
  const sizes: number[] = [];
  node.children.forEach((c, i) => {
    const k = keepAlive(c, alive);
    if (k) {
      kids.push(k);
      sizes.push(node.sizes[i] ?? 1);
    }
  });
  return L.normalize({ ...node, children: kids, sizes });
}

function withoutEmptyTabs(l: L.Layout): L.Layout {
  const tabs = l.tabs.filter((t) => t.root);
  return { ...l, tabs };
}

function finish(l: L.Layout, active: string | null, fallback: L.Layout): L.Layout {
  if (l.tabs.length === 0) return fallback;
  return { ...l, active: active && l.tabs.some((t) => t.id === active) ? active : l.tabs[0].id };
}

/**
 * Põe de volta as abas escolhidas de uma organização anterior. Cada terminal sai da aba em
 * que estiver agora; as abas vazias de agora somem; a primeira restaurada fica ativa.
 */
export function restoreTabs(current: L.Layout, cand: StartLayout, pick: Set<string>, alive: Set<number>): { layout: L.Layout; tabs: number; panes: number } {
  let l = current;
  const add: L.WebTab[] = [];
  let panes = 0;
  for (const t of cand.tabs) {
    if (!pick.has(t.id)) continue;
    const root = keepAlive(t.root, alive);
    if (!root) continue;
    for (const { leaf } of L.leaves(root)) l = L.detachPane(l, leaf.pane);
    add.push({ id: L.newTabId(), name: t.name ?? "", root });
    panes += L.countLeaves(root);
  }
  if (add.length === 0) return { layout: current, tabs: 0, panes: 0 };
  l = withoutEmptyTabs(l);
  const room = Math.max(0, MAX_TABS - l.tabs.length);
  const placed = add.slice(0, room);
  const next = finish({ ...l, tabs: [...l.tabs, ...placed] }, placed[0]?.id ?? null, current);
  return { layout: next, tabs: placed.length, panes: placed.reduce((n, t) => n + L.countLeaves(t.root), 0) };
}

/** Nome sem repetir um existente (sem diferenciar maiúscula): "ERP" vira "ERP (2)". Vazio fica vazio. */
export function uniqueTabName(name: string, existing: string[]): string {
  if (!name) return name;
  const taken = new Set(existing.map((n) => n.trim().toLowerCase()));
  if (!taken.has(name.trim().toLowerCase())) return name;
  for (let i = 2; ; i++) {
    const c = `${name} (${i})`;
    if (!taken.has(c.toLowerCase())) return c;
  }
}

/** Os terminais desta aba anterior que já estão numa aba aberta agora. */
export function inTabs(current: L.Layout, t: StartTab): Set<number> {
  const open = L.livePanes(current);
  const out = new Set<number>();
  for (const { leaf } of L.leaves(t.root)) if (!leaf.gone && leaf.pane >= 0 && open.has(leaf.pane)) out.add(leaf.pane);
  return out;
}

/**
 * Soma as abas escolhidas às de agora (página de início aberta com abas): não tira, não move
 * e não renomeia nada. Terminal que já está numa aba fica onde está e é pulado (`skipped`);
 * a aba que ficaria vazia não entra. Nome repetido ganha sufixo. A primeira restaurada fica ativa.
 */
export function addRestoredTabs(
  current: L.Layout,
  cand: StartLayout,
  pick: Set<string>,
  alive: Set<number>,
): { layout: L.Layout; tabs: number; panes: number; skipped: number } {
  const open = L.livePanes(current);
  const free = new Set([...alive].filter((p) => !open.has(p)));
  const names = current.tabs.map((t) => t.name);
  const add: L.WebTab[] = [];
  let skipped = 0;
  for (const t of cand.tabs) {
    if (!pick.has(t.id)) continue;
    skipped += inTabs(current, t).size;
    const root = keepAlive(t.root, free);
    if (!root) continue;
    const name = uniqueTabName(t.name ?? "", names);
    if (name) names.push(name);
    add.push({ id: L.newTabId(), name, root });
  }
  const room = Math.max(0, MAX_TABS - current.tabs.length);
  const placed = add.slice(0, room);
  if (placed.length === 0) return { layout: current, tabs: 0, panes: 0, skipped };
  return {
    layout: { ...current, tabs: [...current.tabs, ...placed], active: placed[0].id },
    tabs: placed.length,
    panes: placed.reduce((n, t) => n + L.countLeaves(t.root), 0),
    skipped,
  };
}

/** Os terminais vivos que não estão em nenhuma aba aberta. */
export function loosePanes(layout: L.Layout, panes: PaneInfo[]): PaneInfo[] {
  const inTabs = L.livePanes(layout);
  return panes.filter((p) => !inTabs.has(p.pane_id));
}

/** A pasta do terminal (caminho legível) e o nome curto dela. */
export function folderOf(p: PaneInfo): { key: string; name: string } {
  const path = p.cwd ? cwdPath(p.cwd).path : "";
  if (!path || path === "/" || path === "~") return { key: "", name: "Sem pasta" };
  return { key: path.toLowerCase(), name: lastFolder(path) || path };
}

/** Grade quase quadrada: linhas (col) de até `cols` terminais lado a lado (row). */
export function gridTree(ids: number[]): L.LayoutNode | null {
  if (ids.length === 0) return null;
  const cols = Math.ceil(Math.sqrt(ids.length));
  const rows: L.LayoutNode[] = [];
  for (let i = 0; i < ids.length; i += cols) {
    const part = ids.slice(i, i + cols).map((p) => L.leaf(p) as L.LayoutNode);
    rows.push(part.length === 1 ? part[0] : { type: "split", dir: "row", sizes: part.map(() => 1 / part.length), children: part });
  }
  return L.normalize(rows.length === 1 ? rows[0] : { type: "split", dir: "col", sizes: rows.map(() => 1 / rows.length), children: rows });
}

function chunks<T>(a: T[], n: number): T[][] {
  const out: T[][] = [];
  for (let i = 0; i < a.length; i += n) out.push(a.slice(i, i + n));
  return out;
}

export type LooseMode = "one" | "folder";

/**
 * Abre os terminais soltos: "one" = numa aba (em grade, até 12 por aba), "folder" = uma aba
 * por pasta. Para no limite de abas; `left` conta os que ficaram de fora.
 */
export function openLoose(current: L.Layout, loose: PaneInfo[], mode: LooseMode): { layout: L.Layout; tabs: number; placed: number; left: number } {
  const groups: { name: string; ids: number[] }[] = [];
  if (mode === "one") {
    groups.push({ name: "", ids: loose.map((p) => p.pane_id) });
  } else {
    const by = new Map<string, { name: string; ids: number[] }>();
    for (const p of loose) {
      const f = folderOf(p);
      const g = by.get(f.key) ?? { name: f.name, ids: [] };
      g.ids.push(p.pane_id);
      by.set(f.key, g);
    }
    groups.push(...[...by.values()].sort((a, b) => b.ids.length - a.ids.length || a.name.localeCompare(b.name)));
  }
  const base = withoutEmptyTabs(current);
  const add: L.WebTab[] = [];
  for (const g of groups) {
    const parts = chunks(g.ids, L.MAX_LEAVES_PER_TAB);
    parts.forEach((ids, i) => {
      const root = gridTree(ids);
      if (!root) return;
      const name = mode === "one" ? (parts.length > 1 ? `Terminais ${i + 1}` : "") : parts.length > 1 ? `${g.name} ${i + 1}` : g.name;
      add.push({ id: L.newTabId(), name, root });
    });
  }
  const room = Math.max(0, MAX_TABS - base.tabs.length);
  const placedTabs = add.slice(0, room);
  const placed = placedTabs.reduce((n, t) => n + L.countLeaves(t.root), 0);
  if (placedTabs.length === 0) return { layout: current, tabs: 0, placed: 0, left: loose.length };
  return {
    layout: finish({ ...base, tabs: [...base.tabs, ...placedTabs] }, placedTabs[0].id, current),
    tabs: placedTabs.length,
    placed,
    left: loose.length - placed,
  };
}

/** Terminais do host por tipo. */
export function terminalCounts(panes: PaneInfo[]): { total: number; windows: number; wsl: number; other: number } {
  let windows = 0;
  let wsl = 0;
  for (const p of panes) {
    if (p.kind === "wsl") wsl++;
    else if (p.kind === "powershell" || p.kind === "pwsh" || p.kind === "cmd" || p.kind === "gitbash") windows++;
  }
  return { total: panes.length, windows, wsl, other: panes.length - windows - wsl };
}

/** Agentes: os terminais com agente rodando e os que esperam o usuário. */
export function agentCounts(panes: PaneInfo[], waiting: Record<number, unknown>): { running: number; waiting: number } {
  const ids = new Set(panes.map((p) => p.pane_id));
  const running = panes.filter((p) => !!p.agent_name || p.agent === true).length;
  return { running, waiting: Object.keys(waiting).filter((k) => ids.has(Number(k))).length };
}

/** "45 min", "3 h 05 min", "2 dias 4 h". */
export function fmtUptime(sec: number | undefined): string {
  if (!sec || sec < 0) return "—";
  const m = Math.floor(sec / 60);
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h} h ${String(m % 60).padStart(2, "0")} min`;
  const d = Math.floor(h / 24);
  return `${d} ${d === 1 ? "dia" : "dias"} ${h % 24} h`;
}

/** Data curta em pt-BR ("04/12 10:46"); "" quando não dá para ler. */
export function fmtWhen(iso: string | undefined): string {
  if (!iso) return "";
  const t = new Date(iso.includes("T") ? iso : iso.replace(" ", "T"));
  if (Number.isNaN(t.getTime())) return iso;
  const p = (n: number) => String(n).padStart(2, "0");
  return `${p(t.getDate())}/${p(t.getMonth() + 1)} ${p(t.getHours())}:${p(t.getMinutes())}`;
}

/** Nome de uma aba anterior: o dado pelo usuário, senão o título do primeiro terminal. */
export function startTabName(t: StartTab, index: number): string {
  if (t.name.trim()) return t.name.trim();
  const first = t.leaves.find((l) => l.title)?.title ?? "";
  const clean = first.replace(/^[^\p{L}\p{N}]+/u, "").trim();
  return clean || `Aba ${index + 1}`;
}

/** Texto do que vai ser restaurado: "7 abas, 7 terminais (2 serão recriados)". */
export function restoreSummary(tabs: number, panes: number, recreate: number): string {
  const s = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
  let out = `${s(tabs, "aba", "abas")}, ${s(panes, "terminal", "terminais")}`;
  if (recreate > 0) out += ` (${s(recreate, "será recriado", "serão recriados")} antes)`;
  return out;
}

/**
 * Pedido do comando `bethstudio-tool restaurar abas` (restore_ctl.go): soma as abas
 * escolhidas da organização salva às de agora, como "Página de início / restaurar abas".
 */
export function applyStartTabsRequest(
  current: L.Layout,
  view: StartView,
  layoutId: string,
  tabs: string[],
  alive: Set<number>,
): { layout?: L.Layout; tabs: number; panes: number; skipped: number; error?: string } {
  const cand = view.layouts.find((l) => l.id === layoutId);
  if (!cand) return { tabs: 0, panes: 0, skipped: 0, error: "essa organização de abas não está mais na lista" };
  const pick = new Set(tabs.length > 0 ? tabs : cand.tabs.map((t) => t.id));
  const a = addRestoredTabs(current, cand, pick, alive);
  if (a.tabs === 0) {
    return {
      tabs: 0,
      panes: 0,
      skipped: a.skipped,
      error: a.skipped > 0 ? "os terminais dessas abas já estão em abas abertas" : "nenhum terminal dessas abas está no host",
    };
  }
  return a;
}

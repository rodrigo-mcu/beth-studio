// O que a lista nativa mostra: mesmas regras da lista da página
// (bethstudio-web/frontend/src/phone/AgentList.tsx), com as funções
// compartilhadas de src/shared. Puro e testado.

import { agentLabel, type AgentLabel } from "@/shared/agentNames";
import type { AgentState } from "@/shared/agentState";
import type { PaneInfo } from "@/shared/paneInfo";
import { paneLabel, shortCwd } from "@/shared/paneText";
import { orderPhonePanes } from "@/shared/phoneOrder";
import { byRecent, cleanTitle, detectAgent, filterPanes, kindChips, kindText, readsChat, waitedFor, type AgentKind, type KindFilter, type Recent } from "@/shared/phoneText";

export interface Row {
  id: number;
  name: string;
  meta: string;
  agent: AgentLabel | null;
  /** agente esperando a pessoa */
  waiting: boolean;
  /** "há 4 min" (só quem espera) */
  when: string | null;
}

export interface Section {
  key: "wait" | "rest";
  /** null = sem título (não há grupo "esperando") */
  title: string | null;
  data: Row[];
}

export interface ListView {
  sections: Section[];
  /** botões de tipo (só aparecem com mais de 2) */
  chips: KindFilter[];
  /** filtro em uso, já corrigido (um tipo que sumiu da lista volta para "all") */
  kind: KindFilter;
  /** terminais na lista, sem filtro; null = a lista ainda não chegou */
  total: number | null;
  /** quantos sobraram com o filtro */
  shown: number;
  filtering: boolean;
}

/** Nome dado à aba no Studio, ou o título do terminal sem o símbolo do agente. */
export function paneName(p: PaneInfo, names: Record<string, string> | null): string {
  return names?.[String(p.pane_id)]?.trim() || cleanTitle(paneLabel(p));
}

export function buildView(o: {
  panes: PaneInfo[] | null;
  agents: AgentState;
  names: Record<string, string> | null;
  recent: Recent;
  query: string;
  kind: KindFilter;
  now: number;
}): ListView {
  if (!o.panes) return { sections: [], chips: [], kind: "all", total: null, shown: 0, filtering: false };
  const label = (p: PaneInfo) => paneName(p, o.names);
  const all = orderPhonePanes(o.panes, o.agents, label);
  const chips = kindChips(all);
  const kind = chips.includes(o.kind) ? o.kind : "all";
  const list = filterPanes(all, o.query, kind, label);
  const row = (p: PaneInfo): Row => {
    const a = o.agents[p.pane_id];
    const cwd = shortCwd(p.cwd, 4);
    const k = kindText(p.kind_label, p.agent);
    return { id: p.pane_id, name: label(p), meta: cwd ? `${k} · ${cwd}` : k, agent: agentLabel(p.agent_name), waiting: !!a, when: a ? waitedFor(a.since, o.now) : null };
  };
  const waiting = list.filter((p) => o.agents[p.pane_id]).map(row);
  const rest = byRecent(
    list.filter((p) => !o.agents[p.pane_id]),
    o.recent,
  ).map(row);
  const sections: Section[] = [];
  if (waiting.length) sections.push({ key: "wait", title: waiting.length === 1 ? "Esperando você" : `${waiting.length} esperando você`, data: waiting });
  if (rest.length) sections.push({ key: "rest", title: waiting.length ? "Outros terminais" : null, data: rest });
  return { sections, chips, kind, total: all.length, shown: list.length, filtering: o.query.trim() !== "" || kind !== "all" };
}

/** Rota da tela do terminal (WebView da página aberta nele). */
export function terminalHref(id: number): string {
  return `/terminal/${id}`;
}

/** O Studio sabe ler a conversa do agente deste terminal? Sem a informação do processo, vale o título. */
export function paneReadsChat(p: PaneInfo): boolean {
  return readsChat((p.agent_name as AgentKind | undefined) ?? detectAgent(p.title, "", p.agent));
}

/**
 * Para onde o toque na lista leva. Com o chat nativo ligado, o terminal sem conversa já vai direto para a
 * página (?pagina=1), sem passar pela tela nativa.
 */
export function terminalRoute(id: number, panes: PaneInfo[] | null, nativeChat: boolean): string {
  const p = panes?.find((x) => x.pane_id === id);
  return nativeChat && p && !paneReadsChat(p) ? pageHref(id) : terminalHref(id);
}

/** O terminal na página do celular, mesmo com o chat nativo ligado. */
export function pageHref(id: number): string {
  return `${terminalHref(id)}?pagina=1`;
}

/** O que a rota /terminal/[id] abre na página: #pane=<id>, #launch ("Abrir agente"), #grid ou #painel. null = rota inválida. */
export function startFragment(id: string): string | null {
  if (id === "novo") return "launch";
  if (id === "grade") return "grid";
  if (id === "painel") return "painel";
  return /^\d{1,9}$/.test(id) ? `pane=${Number(id)}` : null;
}

/** "Visto pela última vez às 14:32 de 09/03", com o PC desligado. */
export function lastSeenText(iso: string | null): string | null {
  if (!iso) return null;
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  const z = (n: number) => String(n).padStart(2, "0");
  return `Visto pela última vez às ${z(d.getHours())}:${z(d.getMinutes())} de ${z(d.getDate())}/${z(d.getMonth() + 1)}`;
}

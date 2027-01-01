// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/chatView.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Funções puras da aparência do chat (estilo "Mensageiro com balões"): agrupar mensagens,
// separar dias, resumir ações do agente, medir o campo e o divisor. Testadas em
// tests/chatView.test.ts. Nada aqui lê ou guarda o conteúdo da conversa.
import type { ChatBlock, ChatItem } from "./chat";
import { patchLines } from "./chatPatch";
import { classifyUser, displayItem, type SystemNote } from "./chatSystem";

/** Pausa que encerra um grupo de mensagens do mesmo lado. */
export const GROUP_GAP_MS = 10 * 60 * 1000;

const MONTHS = ["janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"];

function parseTs(ts: string | undefined): Date | null {
  if (!ts) return null;
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? null : d;
}

const two = (n: number) => String(n).padStart(2, "0");

/** HH:MM no fuso local; vazio se o horário não existe. */
export function fmtTime(ts: string | undefined): string {
  const d = parseTs(ts);
  return d ? `${two(d.getHours())}:${two(d.getMinutes())}` : "";
}

function dayKey(d: Date): string {
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

/** "Hoje", "Ontem" ou "9 de março" (com o ano se não for o atual). */
export function dayLabel(ts: string | undefined, now: Date = new Date()): string {
  const d = parseTs(ts);
  if (!d) return "";
  if (dayKey(d) === dayKey(now)) return "Hoje";
  const y = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (dayKey(d) === dayKey(y)) return "Ontem";
  const base = `${d.getDate()} de ${MONTHS[d.getMonth()]}`;
  return d.getFullYear() === now.getFullYear() ? base : `${base} de ${d.getFullYear()}`;
}

export type Segment =
  | { kind: "text"; key: string; text: string }
  | { kind: "thinking"; key: string; text: string }
  /** keys: a chave de cada ação, na ordem de blocks (não muda quando séries se juntam) */
  | { kind: "actions"; key: string; blocks: ChatBlock[]; keys: string[] };

export type ChatRow =
  | { type: "day"; key: string; label: string }
  | { type: "note"; key: string; item: ChatItem; note: SystemNote }
  | { type: "sep"; key: string; item: ChatItem }
  | { type: "group"; key: string; side: "user" | "agent"; items: ChatItem[]; segments: Segment[]; time: string };

function segmentsOf(item: ChatItem): Segment[] {
  const out: Segment[] = [];
  (item.blocks ?? []).forEach((b, i) => {
    const key = `${item.id}:${i}`;
    if (b.kind === "tool") out.push({ kind: "actions", key, blocks: [b], keys: [key] });
    else if (b.kind === "thinking") {
      if ((b.text ?? "").trim()) out.push({ kind: "thinking", key, text: b.text ?? "" });
    } else if ((b.text ?? "").trim()) out.push({ kind: "text", key, text: b.text ?? "" });
  });
  return out;
}

/** Junta ações vizinhas (também entre mensagens do agente) numa série só. */
export function mergeActions(segs: Segment[]): Segment[] {
  const out: Segment[] = [];
  for (const s of segs) {
    const last = out[out.length - 1];
    if (s.kind === "actions" && last && last.kind === "actions") {
      last.blocks = [...last.blocks, ...s.blocks];
      last.keys = [...last.keys, ...s.keys];
    }
    else out.push(s.kind === "actions" ? { ...s, blocks: [...s.blocks], keys: [...s.keys] } : s);
  }
  return out;
}

/** Transforma a lista de mensagens nas linhas desenhadas: dias, separadores e grupos por lado. */
export function buildRows(items: ChatItem[], now: Date = new Date()): ChatRow[] {
  const rows: ChatRow[] = [];
  let lastDay = "";
  let cur: Extract<ChatRow, { type: "group" }> | null = null;
  let curTs: Date | null = null;
  for (let it of items) {
    const d = parseTs(it.ts);
    if (d && dayKey(d) !== lastDay) {
      lastDay = dayKey(d);
      rows.push({ type: "day", key: `day:${lastDay}:${it.id}`, label: dayLabel(it.ts, now) });
      cur = null;
    }
    if (it.kind === "separator") {
      rows.push({ type: "sep", key: it.id, item: it });
      cur = null;
      continue;
    }
    if (it.kind === "user") {
      const c = classifyUser(it);
      if (c.kind === "note") {
        rows.push({ type: "note", key: it.id, item: it, note: c.note });
        cur = null;
        continue;
      }
      it = displayItem(it);
    }
    const side = it.kind === "user" ? "user" : "agent";
    const segs = side === "agent" ? segmentsOf(it) : [];
    if (side === "agent" && segs.length === 0) continue; // item do agente ainda vazio: nada a desenhar
    const gap = d && curTs ? d.getTime() - curTs.getTime() : 0;
    if (!cur || cur.side !== side || gap > GROUP_GAP_MS) {
      cur = { type: "group", key: it.id, side, items: [], segments: [], time: "" };
      rows.push(cur);
    }
    cur.items.push(it);
    if (segs.length) cur.segments = mergeActions([...cur.segments, ...segs]);
    cur.time = fmtTime(it.ts) || cur.time;
    if (d) curTs = d;
  }
  return rows;
}

export type ToolKind = "read" | "edit" | "bash" | "search" | "web" | "task" | "other";

export function toolKind(name: string | undefined): ToolKind {
  switch ((name ?? "").toLowerCase()) {
    case "read":
      return "read";
    case "edit":
    case "multiedit":
    case "write":
    case "notebookedit":
      return "edit";
    case "bash":
    case "bashoutput":
    case "killshell":
      return "bash";
    case "grep":
    case "glob":
    case "ls":
      return "search";
    case "webfetch":
    case "websearch":
      return "web";
    case "task":
    case "agent":
    case "todowrite":
    case "skill":
      return "task";
  }
  return "other";
}

export type ToolStatus = "running" | "ok" | "err" | "none";

export function toolStatus(b: ChatBlock): ToolStatus {
  if (b.pending) return "running";
  if (b.err) return "err";
  return b.has_result ? "ok" : "none";
}

function trunc(s: string, n: number): string {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

/** O argumento principal da ação, curto para caber numa linha. */
export function shortArg(kind: ToolKind, brief: string | undefined): string {
  const s = (brief ?? "").trim();
  if (!s) return "";
  if (kind === "read" || kind === "edit") {
    const parts = s.split(/[\\/]/).filter(Boolean);
    return trunc(parts[parts.length - 1] ?? s, 80);
  }
  if (kind === "web") return trunc(s.replace(/^https?:\/\//i, "").replace(/\/$/, ""), 80);
  return trunc(s.split("\n")[0]!, 80);
}

const KIND_COUNT: Record<ToolKind, [string, string]> = {
  read: ["leitura", "leituras"],
  edit: ["edição", "edições"],
  bash: ["comando", "comandos"],
  search: ["busca", "buscas"],
  web: ["consulta web", "consultas web"],
  task: ["tarefa", "tarefas"],
  other: ["ação", "ações"],
};

/** "2 leituras, 1 edição" e o estado do conjunto (erro > executando > ok). */
export function actionsSummary(blocks: ChatBlock[]): { text: string; status: ToolStatus } {
  const counts = new Map<ToolKind, number>();
  for (const b of blocks) counts.set(toolKind(b.tool), (counts.get(toolKind(b.tool)) ?? 0) + 1);
  const text = [...counts.entries()].map(([k, n]) => `${n} ${KIND_COUNT[k][n === 1 ? 0 : 1]}`).join(", ");
  const sts = blocks.map(toolStatus);
  const status: ToolStatus = sts.includes("err") ? "err" : sts.includes("running") ? "running" : sts.includes("ok") ? "ok" : "none";
  return { text, status };
}

const lines = (s: unknown): number => (typeof s === "string" && s !== "" ? s.split("\n").length : 0);

/** Linhas postas e tiradas por uma edição, lidas do JSON da entrada; null se não der para saber. */
export function editStat(b: ChatBlock): { add: number; del: number } | null {
  if (toolKind(b.tool) !== "edit" || !b.input) return null;
  let m: Record<string, unknown>;
  try {
    m = JSON.parse(b.input) as Record<string, unknown>;
  } catch {
    return null; // entrada cortada no meio
  }
  if (!m || typeof m !== "object") return null;
  if (typeof m.patch === "string") {
    const ls = patchLines(m.patch);
    return { add: ls.filter((l) => l.kind === "add").length, del: ls.filter((l) => l.kind === "del").length };
  }
  if (typeof m.content === "string") return { add: lines(m.content), del: 0 };
  if (Array.isArray(m.edits)) {
    let add = 0;
    let del = 0;
    for (const e of m.edits as Record<string, unknown>[]) {
      add += lines(e?.new_string);
      del += lines(e?.old_string);
    }
    return { add, del };
  }
  if ("new_string" in m || "old_string" in m) return { add: lines(m.new_string), del: lines(m.old_string) };
  return null;
}

export function clipResult(s: string, max: number): { text: string; cut: boolean } {
  return s.length > max ? { text: s.slice(0, max), cut: true } : { text: s, cut: false };
}

/** Perto do fim da lista (a pessoa não rolou para cima de propósito). */
export function isNearBottom(scrollHeight: number, scrollTop: number, clientHeight: number, slack = 60): boolean {
  return scrollHeight - scrollTop - clientHeight <= slack;
}

/** Linhas do campo de texto: cresce com o conteúdo até o máximo. */
export function growRows(contentHeight: number, lineHeight: number, maxRows: number): number {
  return Math.max(1, Math.min(maxRows, Math.round(contentHeight / lineHeight)));
}

export const SPLIT_MIN = 25;
export const SPLIT_MAX = 70;
export const SPLIT_DEFAULT = 45;

/** Largura do chat em "Os dois", em % da área; mínimo e máximo para os dois lados caberem. */
export function clampSplitPct(pct: number, _containerWidth: number): number {
  if (!Number.isFinite(pct)) return SPLIT_DEFAULT;
  return Math.min(SPLIT_MAX, Math.max(SPLIT_MIN, pct));
}

/** Área estreita: terminal e chat ficam um sobre o outro em vez de espremidos. */
export function shouldStack(containerWidth: number): boolean {
  return containerWidth < 720;
}

/** Põe em cada bloco de código uma barra com a linguagem e o botão Copiar (o clique é tratado por delegação). */
export function decorateCode(html: string): string {
  return html
    .replace(/<pre>(<code(?: class="language-([\w+#.-]*)")?[^>]*>)/g, (_m, code: string, lang: string | undefined) => {
      const bar = `<div class="bc-code-bar"><span class="bc-lang">${lang ?? "código"}</span><button type="button" class="bc-copy" data-bc-copy>Copiar</button></div>`;
      return `<div class="bc-code">${bar}<pre>${code}`;
    })
    .replace(/<\/code><\/pre>/g, "</code></pre></div>");
}

/**
 * "Seguir o fim" com histerese. Subir (scrollTop diminuiu) solta o fim na hora, mesmo no meio de uma
 * rolagem nossa: a nossa só desce. Voltar a seguir exige chegar perto do fim. Crescimento do conteúdo
 * (scrollTop igual, distância maior) não solta quem já seguia.
 */
export function followEnd(prevStick: boolean, near: boolean, topDelta: number): boolean {
  if (topDelta < -1) return false;
  if (near) return true;
  return prevStick;
}

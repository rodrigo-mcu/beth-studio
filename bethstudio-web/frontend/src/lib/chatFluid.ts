// Estilo "Fluido" do chat: separa cada turno do agente em passos (narração, ações, pensamento) e resposta
// (o texto depois da última ação). Terminado o turno, os passos recolhem numa linha e a resposta fica.
// Funções puras, testadas em tests/chatFluid.test.ts.
import type { ChatBlock, ChatItem } from "./chat.ts";
import { editStat, mergeActions, toolKind, toolStatus, type ChatRow, type Segment } from "./chatView.ts";

export interface Changes {
  /** caminhos distintos, na ordem em que foram alterados */
  files: string[];
  /** linhas postas e tiradas; null = não dá para saber de todas as edições */
  add: number | null;
  del: number | null;
}

export interface WorkSummary extends Changes {
  actions: number;
  errors: number;
  /** quanto durou; null = os horários não dizem */
  ms: number | null;
  /** o começo do turno está fora da janela desenhada */
  partial: boolean;
}

/** Um trecho contínuo de um turno do agente. Aviso, dia ou mensagem sua no meio partem o turno em trechos. */
export interface TurnRow {
  type: "turn";
  key: string;
  items: ChatItem[];
  steps: Segment[];
  answer: Segment[];
  /** null = nenhuma ação: não há o que recolher */
  work: WorkSummary | null;
  /** é o trecho em que o agente trabalha agora */
  live: boolean;
  /** passos à vista por padrão: turno em andamento, ou que acabou sem resposta */
  open: boolean;
  time: string;
}

type GroupRow = Extract<ChatRow, { type: "group" }>;
export type FluidRow = Exclude<ChatRow, GroupRow> | (GroupRow & { side: "user" }) | TurnRow;

const ms = (it: ChatItem | undefined): number | null => {
  const t = it?.ts ? Date.parse(it.ts) : NaN;
  return Number.isNaN(t) ? null : t;
};

const isInterrupt = (row: ChatRow) => row.type === "note" && /^\[Request interrupted/i.test(row.note.raw);

/** O trecho parou numa ação concluída: o turno ainda pode continuar depois do que vier. */
function mayContinue(t: TurnRow): boolean {
  if (t.answer.length > 0) return false;
  const last = t.steps[t.steps.length - 1];
  const b = last?.kind === "actions" ? last.blocks[last.blocks.length - 1] : undefined;
  return !b || !!b.has_result;
}

/** No Windows C:\\x\\a.ts e c:/x/a.ts são o mesmo arquivo; no Linux maiúscula conta. */
function sameFileKey(path: string): string {
  const p = path.replace(/\\/g, "/");
  return /^[a-z]:\//i.test(p) || p.startsWith("//") ? p.toLowerCase() : p;
}

function editPath(b: ChatBlock): string {
  try {
    const m = JSON.parse(b.input ?? "") as Record<string, unknown>;
    const p = m?.file_path ?? m?.notebook_path;
    if (typeof p === "string" && p) return p;
  } catch {
    /* entrada cortada: o resumo da ação traz o caminho */
  }
  return (b.brief ?? "").trim();
}

/** O que as edições concluídas e sem erro mudaram. Uma soma que não dá para fechar vira null, nunca parcial. */
export function changedFiles(blocks: ChatBlock[]): Changes {
  const files = new Map<string, string>();
  let sum: { add: number; del: number } | null = { add: 0, del: 0 };
  for (const b of blocks) {
    if (toolKind(b.tool) !== "edit" || toolStatus(b) !== "ok") continue;
    const path = editPath(b);
    if (!path) {
      sum = null;
      continue;
    }
    if (!files.has(sameFileKey(path))) files.set(sameFileKey(path), path);
    // replace_all troca em vários lugares: o par antigo/novo não diz quantas linhas
    const st = /"replace_all"\s*:\s*true/.test(b.input ?? "") ? null : editStat(b);
    sum = sum && st ? { add: sum.add + st.add, del: sum.del + st.del } : null;
  }
  return { files: [...files.values()], add: sum?.add ?? null, del: sum?.del ?? null };
}

export const baseName = (path: string): string => path.split(/[\\/]/).filter(Boolean).pop() ?? path;

/** "e mais 2 (+48 −12)": o que vem depois do nome do primeiro arquivo. */
export function changesRest(c: Changes): string {
  const more = c.files.length > 1 ? ` e mais ${c.files.length - 1}` : "";
  return more + (c.add !== null && c.del !== null ? ` (+${c.add} −${c.del})` : "");
}

/** "alterou chat.ts e mais 2 (+48 −12)"; vazio sem edição. */
export function changesLabel(c: Changes): string {
  return c.files.length ? `alterou ${baseName(c.files[0])}${changesRest(c)}` : "";
}

function makeTurn(groups: GroupRow[], startMs: number | null, partial: boolean): TurnRow {
  const segs = mergeActions(groups.flatMap((g) => g.segments));
  let cut = segs.length;
  while (cut > 0 && segs[cut - 1].kind !== "actions") cut--;
  const tail = segs.slice(cut);
  const blocks = segs.flatMap((s) => (s.kind === "actions" ? s.blocks : []));
  const items = groups.flatMap((g) => g.items);
  const from = startMs ?? ms(items[0]);
  const to = ms(items[items.length - 1]);
  const span = !partial && from !== null && to !== null && to - from >= 1000 ? to - from : null;
  return {
    type: "turn",
    key: partial ? "cut" : groups[0].key, // cortado, o primeiro item muda a cada mensagem nova; só há um assim
    items,
    steps: [...segs.slice(0, cut), ...tail.filter((s) => s.kind !== "text")],
    answer: tail.filter((s) => s.kind === "text"),
    work: blocks.length ? { actions: blocks.length, errors: blocks.filter((b) => toolStatus(b) === "err").length, ms: span, partial, ...changedFiles(blocks) } : null,
    live: false,
    open: true,
    time: groups[groups.length - 1].time,
  };
}

/** `cut`: há mensagens antes da primeira linha que não estão sendo desenhadas. */
export function fluidRows(rows: ChatRow[], { busy, cut }: { busy: boolean; cut: boolean }): FluidRow[] {
  const out: FluidRow[] = [];
  let turn: TurnRow[] = []; // os trechos do turno ainda sem fim
  let groups: GroupRow[] = [];
  let start: number | null = null; // horário do que veio logo antes do trecho
  let first = cut;

  const endPart = () => {
    if (groups.length === 0) return;
    const t = makeTurn(groups, start, first);
    first = false;
    groups = [];
    out.push(t);
    turn.push(t);
  };
  const endTurn = () => {
    const answered = turn.length > 0 && turn[turn.length - 1].answer.length > 0;
    for (const t of turn) t.open = !answered;
    turn = [];
  };

  for (const row of rows) {
    if (row.type === "group" && row.side === "agent") {
      groups.push(row);
      continue;
    }
    const prev = groups[groups.length - 1];
    endPart();
    const last = turn[turn.length - 1];
    if (last && (isInterrupt(row) || !mayContinue(last))) endTurn();
    if (row.type === "day") {
      if (prev) start = ms(prev.items[prev.items.length - 1]);
    } else {
      first = false;
      start = ms(row.type === "group" ? row.items[0] : row.item);
    }
    out.push(row as FluidRow);
  }

  const trailing = groups.length > 0;
  endPart();
  if (!busy) endTurn();
  else if (trailing) turn[turn.length - 1].live = true;
  return out;
}

/** "8 s", "6 min", "2 h 5 min". */
export function fmtSpan(span: number): string {
  if (span < 60_000) return `${Math.max(1, Math.floor(span / 1000))} s`;
  const min = Math.round(span / 60_000);
  if (min < 60) return `${min} min`;
  return min % 60 ? `${Math.floor(min / 60)} h ${min % 60} min` : `${min / 60} h`;
}

/** "Trabalhou 6 min, 12 ações". Os erros vão à parte, para terem a cor deles. */
export function workLabel(w: WorkSummary, live: boolean): string {
  const count = `${w.partial ? "mais de " : ""}${w.actions} ${w.actions === 1 && !w.partial ? "ação" : "ações"}`;
  if (live) return `Trabalhando, ${count}`;
  return w.ms === null ? `Trabalhou, ${count}` : `Trabalhou ${fmtSpan(w.ms)}, ${count}`;
}

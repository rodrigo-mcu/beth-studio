// "Comentar mudanças e enviar ao agente" (Mudanças > diff): funções puras, testadas em
// tests/diffComments.test.ts. Opcional, desligada por padrão (Configurações).
//
// Um comentário guarda o TEXTO das linhas comentadas (não só o número): se o diff mudar, o
// comentário é achado de novo pelo conteúdo; se o trecho sumiu, fica "desatualizado" em vez de
// ser apagado. O texto dos comentários é privado: nunca vai para log, só contagens.

import { folderKey, type DiffLine } from "./worktree.ts";

export const MAX_RANGE_LINES = 40; // linhas por faixa selecionada
export const MAX_QUOTE_LINES = 12; // linhas citadas por comentário no prompt
export const MAX_QUOTE_COL = 240; // colunas por linha citada no prompt
export const MAX_TEXT = 2000; // caracteres por comentário
export const MAX_PER_FOLDER = 200; // comentários guardados por pasta
export const MAX_PROMPT_CHARS = 60000; // prompt inteiro

export const PROMPT_INSTRUCTION = "Revise estes comentários sobre as mudanças atuais e corrija o que fizer sentido:";

export interface QuotedLine {
  side: "new" | "old";
  no: number;
  text: string;
  kind: "add" | "del" | "ctx";
}

export interface DiffComment {
  id: string;
  /** caminho relativo ao repositório (como o diff mostra) */
  file: string;
  text: string;
  lines: QuotedLine[];
  at: number;
  /** o trecho não está mais no diff atual */
  stale?: boolean;
}

export const isCodeRow = (l: DiffLine | undefined): l is DiffLine => !!l && (l.kind === "add" || l.kind === "del" || l.kind === "ctx");

/** Linhas de código entre dois índices da grade (qualquer ordem), sem cabeçalhos, no máximo MAX_RANGE_LINES. */
export function selectRange(lines: DiffLine[], a: number, b: number): number[] {
  const lo = Math.max(0, Math.min(a, b));
  const hi = Math.min(lines.length - 1, Math.max(a, b));
  const out: number[] = [];
  for (let i = lo; i <= hi && out.length < MAX_RANGE_LINES; i++) if (isCodeRow(lines[i])) out.push(i);
  return out;
}

export function quoteRows(lines: DiffLine[], idxs: number[]): QuotedLine[] {
  const out: QuotedLine[] = [];
  for (const i of idxs) {
    const l = lines[i];
    if (!isCodeRow(l)) continue;
    const isNew = l.newNo !== undefined;
    out.push({ side: isNew ? "new" : "old", no: (isNew ? l.newNo : l.oldNo) ?? 0, text: l.text, kind: l.kind as QuotedLine["kind"] });
  }
  return out;
}

export function makeComment(file: string, lines: QuotedLine[], text: string, at: number, id: string): DiffComment {
  return { id, file, text: text.trim().slice(0, MAX_TEXT), lines, at };
}

function span(nos: number[]): string {
  const lo = Math.min(...nos);
  const hi = Math.max(...nos);
  return lo === hi ? String(lo) : `${lo}-${hi}`;
}

/** `arquivo:12` ou `arquivo:12-15` (números do arquivo novo; só removidas: números antigos). */
export function commentLabel(c: DiffComment): string {
  const news = c.lines.filter((l) => l.side === "new").map((l) => l.no);
  if (news.length) return `${c.file}:${span(news)}`;
  const olds = c.lines.map((l) => l.no);
  if (!olds.length) return c.file;
  return `${c.file}:${span(olds)} (${olds.length > 1 ? "linhas removidas" : "linha removida"})`;
}

const sameText = (a: string, b: string) => a.trimEnd() === b.trimEnd();

/** Índice (na grade) da primeira linha do trecho comentado, ou -1 se o conteúdo não está mais no diff. */
export function locateComment(lines: DiffLine[], c: DiffComment): number {
  const n = c.lines.length;
  if (!n) return -1;
  const code: number[] = [];
  lines.forEach((l, i) => {
    if (isCodeRow(l)) code.push(i);
  });
  let best = -1;
  let bestDist = Infinity;
  for (let s = 0; s + n <= code.length; s++) {
    let ok = true;
    for (let k = 0; k < n; k++) {
      if (!sameText(lines[code[s + k]].text, c.lines[k].text)) {
        ok = false;
        break;
      }
    }
    if (!ok) continue;
    const row = lines[code[s]];
    const no = (c.lines[0].side === "new" ? row.newNo : row.oldNo) ?? Infinity;
    const dist = Math.abs(no - c.lines[0].no);
    if (dist < bestDist) {
      best = code[s];
      bestDist = dist;
    }
  }
  return best;
}

/** Reencontra cada comentário no diff atual: atualiza os números ou marca `stale` (nunca descarta). */
export function reanchor(comments: DiffComment[], lines: DiffLine[]): DiffComment[] {
  return comments.map((c) => {
    const start = locateComment(lines, c);
    if (start < 0) return { ...c, stale: true };
    const idxs: number[] = [];
    for (let i = start; i < lines.length && idxs.length < c.lines.length; i++) if (isCodeRow(lines[i])) idxs.push(i);
    const { stale: _drop, ...rest } = c;
    void _drop;
    return { ...rest, stale: false, lines: quoteRows(lines, idxs) };
  });
}

/** Comentários ancorados (por índice da última linha da faixa) e os desatualizados. Use depois de `reanchor`. */
export function commentsByRow(comments: DiffComment[], lines: DiffLine[]): { rows: Map<number, DiffComment[]>; stale: DiffComment[] } {
  const rows = new Map<number, DiffComment[]>();
  const stale: DiffComment[] = [];
  for (const c of comments) {
    const start = c.stale ? -1 : locateComment(lines, c);
    if (start < 0) {
      stale.push(c);
      continue;
    }
    let last = start;
    let seen = 0;
    for (let i = start; i < lines.length && seen < c.lines.length; i++) {
      if (isCodeRow(lines[i])) {
        last = i;
        seen++;
      }
    }
    rows.set(last, [...(rows.get(last) ?? []), c]);
  }
  return { rows, stale };
}

// --- loja (por pasta + arquivo) ---------------------------------------------

export interface CommentStore {
  v: 1;
  folders: Record<string, DiffComment[]>;
}

export const emptyStore = (): CommentStore => ({ v: 1, folders: {} });

function validQuoted(q: unknown): q is QuotedLine {
  const l = q as QuotedLine;
  return !!l && (l.side === "new" || l.side === "old") && typeof l.no === "number" && typeof l.text === "string" && (l.kind === "add" || l.kind === "del" || l.kind === "ctx");
}

function validComment(c: unknown): c is DiffComment {
  const d = c as DiffComment;
  return (
    !!d &&
    typeof d.id === "string" &&
    typeof d.file === "string" &&
    typeof d.text === "string" &&
    typeof d.at === "number" &&
    Array.isArray(d.lines) &&
    d.lines.length > 0 &&
    d.lines.every(validQuoted)
  );
}

export function parseStore(raw: string | null | undefined): CommentStore {
  if (!raw) return emptyStore();
  try {
    const j = JSON.parse(raw) as { folders?: Record<string, unknown> };
    const out = emptyStore();
    if (!j || typeof j.folders !== "object" || !j.folders) return out;
    for (const [k, list] of Object.entries(j.folders)) {
      if (!Array.isArray(list)) continue;
      const ok = list.filter(validComment).slice(0, MAX_PER_FOLDER).map((c) => ({ ...c, text: c.text.slice(0, MAX_TEXT) }));
      if (ok.length) out.folders[k] = ok;
    }
    return out;
  } catch {
    return emptyStore();
  }
}

const key = (folder: string) => folderKey(folder);

export function folderComments(s: CommentStore, folder: string, file?: string): DiffComment[] {
  const all = s.folders[key(folder)] ?? [];
  return file === undefined ? all : all.filter((c) => c.file === file);
}

export const countFolder = (s: CommentStore, folder: string): number => folderComments(s, folder).length;

function setFolder(s: CommentStore, folder: string, list: DiffComment[]): CommentStore {
  const folders = { ...s.folders };
  if (list.length) folders[key(folder)] = list;
  else delete folders[key(folder)];
  return { v: 1, folders };
}

export function addComment(s: CommentStore, folder: string, c: DiffComment): CommentStore {
  const cur = folderComments(s, folder);
  if (cur.length >= MAX_PER_FOLDER) return s;
  return setFolder(s, folder, [...cur, c]);
}

export function updateComment(s: CommentStore, folder: string, id: string, text: string): CommentStore {
  const t = text.trim().slice(0, MAX_TEXT);
  if (!t) return s;
  return setFolder(s, folder, folderComments(s, folder).map((c) => (c.id === id ? { ...c, text: t } : c)));
}

export function removeComment(s: CommentStore, folder: string, id: string): CommentStore {
  return setFolder(s, folder, folderComments(s, folder).filter((c) => c.id !== id));
}

/** Grava o resultado de `reanchor` de um arquivo (números novos / desatualizado). */
export function replaceFile(s: CommentStore, folder: string, file: string, next: DiffComment[]): CommentStore {
  const others = folderComments(s, folder).filter((c) => c.file !== file);
  return setFolder(s, folder, [...others, ...next]);
}

export const clearFolder = (s: CommentStore, folder: string): CommentStore => setFolder(s, folder, []);

// --- prompt -----------------------------------------------------------------

export const plural = (n: number): string => (n === 1 ? "1 comentário" : `${n} comentários`);

function firstNo(c: DiffComment): number {
  return c.lines[0]?.no ?? 0;
}

function clip(s: string, max: number): string {
  return s.length > max ? s.slice(0, max - 1) + "…" : s;
}

function entry(n: number, c: DiffComment): string {
  const head = `${n}. ${commentLabel(c)}${c.stale ? " [desatualizado: o trecho mudou desde o comentário]" : ""}`;
  const shown = c.lines.slice(0, MAX_QUOTE_LINES).map((l) => `> ${clip(l.text, MAX_QUOTE_COL)}`);
  if (c.lines.length > MAX_QUOTE_LINES) shown.push(`> … (+${c.lines.length - MAX_QUOTE_LINES} linhas)`);
  return `${head}\n${shown.join("\n")}\nComentário: ${clip(c.text, MAX_TEXT)}`;
}

/** Um prompt só: instrução, depois cada comentário (arquivo:linhas, código citado, texto). */
export function buildPrompt(comments: DiffComment[]): { text: string; omitted: number } {
  const sorted = [...comments];
  // arquivos em ordem alfabética: previsível para o agente e para quem lê
  sorted.sort((a, b) => (a.file < b.file ? -1 : a.file > b.file ? 1 : 0) || firstNo(a) - firstNo(b) || a.at - b.at);
  let text = PROMPT_INSTRUCTION;
  let used = 0;
  for (const c of sorted) {
    const e = entry(used + 1, c);
    if (text.length + 2 + e.length > MAX_PROMPT_CHARS) break;
    text += "\n\n" + e;
    used++;
  }
  const omitted = sorted.length - used;
  if (omitted > 0) text += `\n\n(${omitted} ${omitted === 1 ? "comentário ficou de fora" : "comentários ficaram de fora"} por tamanho; envie de novo para mandar o resto.)`;
  return { text, omitted };
}

// --- envio ------------------------------------------------------------------

export interface SendChoice {
  now: boolean;
  queue: boolean;
  note: string;
}

/** O que oferecer conforme a fase do agente (msgQueue.ts) e a fila estar ligada. */
export function sendOptions(phase: string | undefined, queueEnabled: boolean): SendChoice {
  if (phase === "waiting") {
    return queueEnabled
      ? { now: false, queue: true, note: "O agente espera uma permissão sua: entra na fila, ou responda lá primeiro." }
      : { now: false, queue: false, note: "O agente espera uma permissão sua: responda no terminal e envie depois." };
  }
  return { now: true, queue: queueEnabled && phase === "running", note: "" };
}

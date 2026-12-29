// Arquivos alterados num turno do agente (estilo Fluido do chat): o que cada edição gravada na conversa
// mudou. Só enxerga as ferramentas de edição; o que um comando do terminal alterou não aparece aqui.
// Funções puras, testadas em tests/chatFiles.test.ts.
import type { ChatBlock } from "./chat.ts";
import { patchLines, type EditLine } from "./chatPatch.ts";
import { toolKind, toolStatus } from "./chatView.ts";
import { folderKey, folderSep } from "./worktree.ts";

export interface Stat {
  add: number;
  del: number;
}

export interface FileChange {
  /** como o agente escreveu */
  path: string;
  /** linhas postas e tiradas; null = não dá para saber de todas as edições dele */
  add: number | null;
  del: number | null;
  edits: ChatBlock[];
}

/** No Windows C:\\x\\a.ts e c:/x/a.ts são o mesmo arquivo; no Linux maiúscula conta. */
function sameFileKey(path: string): string {
  const p = path.replace(/\\/g, "/");
  return /^[a-z]:\//i.test(p) || p.startsWith("//") ? p.toLowerCase() : p;
}

function inputOf(b: ChatBlock): Record<string, unknown> | null {
  try {
    const m = JSON.parse(b.input ?? "") as unknown;
    return m && typeof m === "object" ? (m as Record<string, unknown>) : null;
  } catch {
    return null; // o servidor corta entradas longas no meio
  }
}

const linesOf = (s: unknown): string[] => (typeof s === "string" && s !== "" ? s.replace(/\n$/, "").split("\n") : []);

function editPath(b: ChatBlock): string {
  const m = inputOf(b);
  const p = m?.file_path ?? m?.notebook_path;
  if (typeof p === "string" && p) return p;
  const cut = /"(?:file_path|notebook_path)"\s*:\s*("(?:\\.|[^"\\])*")/.exec(b.input ?? "");
  if (cut) {
    try {
      return JSON.parse(cut[1]) as string;
    } catch {
      /* segue para o resumo */
    }
  }
  return (b.brief ?? "").trim();
}

/**
 * Linhas trocadas por uma edição, ou null quando a conta não seria certa. O contexto que o agente repete no
 * trecho antigo e no novo não conta (editStat, dos Balões, soma os dois trechos inteiros).
 */
export function editStatOf(b: ChatBlock): Stat | null {
  const m = inputOf(b);
  if (!m || toolKind(b.tool) !== "edit" || /"replace_all"\s*:\s*true/.test(b.input ?? "")) return null; // replace_all: troca em vários lugares
  if (typeof m.patch === "string") return statOf(patchLines(m.patch));
  // escrever por cima de um arquivo que existia: a conversa não guarda o que saiu
  if (typeof m.content === "string" && !/^File created/i.test((b.result ?? "").trim())) return null;
  if (!["content", "edits", "new_string", "old_string"].some((k) => k in m)) return null;
  return statOf(recordedEdits([b]).parts.flat());
}

const statOf = (all: EditLine[]): Stat => ({ add: all.filter((l) => l.kind === "add").length, del: all.filter((l) => l.kind === "del").length });

// os blocos são os mesmos objetos entre consultas: cada edição é lida uma vez só
const cache = new WeakMap<ChatBlock, { path: string; stat: Stat | null }>();
function readEdit(b: ChatBlock) {
  let r = cache.get(b);
  if (!r) cache.set(b, (r = { path: editPath(b), stat: editStatOf(b) }));
  return r;
}

/** Os arquivos das edições concluídas e sem erro, na ordem em que foram alterados. `lost`: houve edição sem caminho. */
export function fileChanges(blocks: ChatBlock[]): { files: FileChange[]; lost: boolean } {
  const files = new Map<string, FileChange>();
  let lost = false;
  for (const b of blocks) {
    if (toolKind(b.tool) !== "edit" || toolStatus(b) !== "ok") continue;
    const { path, stat } = readEdit(b);
    if (!path) {
      lost = true;
      continue;
    }
    const key = sameFileKey(path);
    const f = files.get(key);
    if (!f) files.set(key, { path, add: stat?.add ?? null, del: stat?.del ?? null, edits: [b] });
    else {
      f.edits.push(b);
      f.add = f.add !== null && stat ? f.add + stat.add : null;
      f.del = f.del !== null && stat ? f.del + stat.del : null;
    }
  }
  return { files: [...files.values()], lost };
}

export function sameFiles(a: FileChange[], b: FileChange[]): boolean {
  return a === b || (a.length === b.length && a.every((f, i) => f.path === b[i].path && f.edits.length === b[i].edits.length && f.edits.every((e, j) => e === b[i].edits[j])));
}

/** Comparação linha a linha (maior sequência comum). Os trechos têm no máximo 4 KB: o servidor corta acima disso. */
function pairLines(from: unknown, to: unknown): EditLine[] {
  const a = linesOf(from);
  const b = linesOf(to);
  const n = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) for (let j = b.length - 1; j >= 0; j--) n[i][j] = a[i] === b[j] ? n[i + 1][j + 1] + 1 : Math.max(n[i + 1][j], n[i][j + 1]);
  const out: EditLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ kind: "ctx", text: a[i++] });
      j++;
    } else if (j >= b.length || (i < a.length && n[i + 1][j] >= n[i][j + 1])) out.push({ kind: "del", text: a[i++] });
    else out.push({ kind: "add", text: b[j++] });
  }
  return out;
}

/** As edições como ficaram gravadas na conversa. `missing`: quantas não couberam no registro que o chat recebe. */
export function recordedEdits(edits: ChatBlock[]): { parts: EditLine[][]; missing: number } {
  const parts: EditLine[][] = [];
  let missing = 0;
  for (const b of edits) {
    const m = inputOf(b);
    if (!m || m.patch_cut) {
      missing++;
      continue;
    }
    if (typeof m.patch === "string") {
      parts.push(patchLines(m.patch));
      continue;
    }
    if (Array.isArray(m.edits)) for (const e of m.edits as Array<Record<string, unknown>>) parts.push(pairLines(e?.old_string, e?.new_string));
    else parts.push(pairLines(m.old_string, m.content ?? m.new_source ?? m.new_string));
  }
  return { parts: parts.filter((p) => p.length > 0), missing };
}

/** A pasta do arquivo: relativa à do terminal quando está dentro dela; senão, o fim do caminho. */
export function dirLabel(path: string, folder: string): string {
  const dir = path.replace(/[\\/][^\\/]*$/, "");
  const base = folder.replace(/[\\/]+$/, "");
  if (base && folderKey(dir) === folderKey(base)) return "";
  const slashed = dir.replace(/\\/g, "/");
  if (base && folderKey(dir).startsWith(folderKey(base) + folderSep(base))) return slashed.slice(base.length + 1);
  const parts = slashed.split("/").filter(Boolean);
  return parts.length > 3 ? `…/${parts.slice(-2).join("/")}` : slashed;
}

/** Por que o painel Mudanças não abre para este arquivo. null = o git respondeu e não há diferença. */
export function diffReason(error: string | null): string {
  if (error === null) return "Sem mudança pendente: já está num commit, foi desfeita ou o git ignora este arquivo.";
  if (/não está num repositório|repositório git não encontrado/i.test(error)) return "O Studio não achou um repositório git para este arquivo.";
  if (/fora do repositório/i.test(error)) return "Este arquivo está fora do repositório git.";
  return `Não consegui ler as mudanças: ${error.split("\n")[0].replace(/\.$/, "").slice(0, 160)}.`;
}

// "Buscar nas sessões" (session_search.go): procura um texto em todas as sessões de Claude
// Code abertas agora e devolve os trechos, agrupados por terminal. Testado em
// tests/sessionSearch.test.ts.

import type { Connection } from "./connection";

export interface SessScopes {
  conversa: boolean;
  memoria: boolean;
  instrucoes: boolean;
  estado: boolean;
}

export interface SessSearchReq {
  term: string;
  fold: boolean;
  word: boolean;
  regex: boolean;
  scopes: SessScopes;
  /** também as sessões encerradas dos terminais */
  closed?: boolean;
}

export interface SessHit {
  scope: string; // conversa | memoria | instrucoes | estado
  file: string;
  line: number;
  role: string;
  date?: string;
  snippet: string;
}

export type SessState = "ativa" | "hibernada" | "parada" | "encerrada";

export interface SessGroup {
  pane: number;
  side?: string;
  profile?: string;
  cwd?: string;
  session?: string;
  sess_short?: string;
  count: number;
  note?: string;
  hits: SessHit[];
  /** ausente: Studio antigo, ou não deu para ler os processos */
  state?: SessState;
  open?: boolean;
  can_delete?: boolean;
}

export interface SessSearchResult {
  groups: SessGroup[];
  scanned: number;
  panes: number;
  closed?: number;
  elapsed_ms: number;
  partial: boolean;
  note?: string;
}

type Api = Pick<Connection, "api">;

export const defaultScopes: SessScopes = { conversa: true, memoria: true, instrucoes: true, estado: true };

/** O Go manda lista vazia como null nos Studios até 2026-12-28; aqui ela é sempre uma lista. */
export async function searchSessions(conn: Api, req: SessSearchReq): Promise<SessSearchResult> {
  const r = await conn.api<SessSearchResult>("/api/busca-sessoes", req);
  return { ...r, groups: (r.groups ?? []).map((g) => ({ ...g, hits: g.hits ?? [] })) };
}

export const deleteSession = (conn: Api, g: Pick<SessGroup, "session" | "pane">) =>
  conn.api<{ undo: string }>("/api/busca-sessoes/apagar", { session: g.session, pane: g.pane });

export const undoDelete = (conn: Api, undo: string) => conn.api<unknown>("/api/busca-sessoes/desfazer", { undo });

const STATE_HELP: Record<SessState, string> = {
  ativa: "O Claude está aberto nesta sessão. Para apagar, saia dele antes.",
  hibernada: "O Studio fechou o Claude para poupar memória; ele volta ao abrir o terminal.",
  parada: "O terminal está aberto, mas sem o Claude desta sessão.",
  encerrada: "O Claude desta sessão já saiu.",
};

export const stateHelp = (s: SessState): string => STATE_HELP[s] ?? "";

/** "43 terminais abertos, 11 sessões encerradas" */
export function coverText(r: Pick<SessSearchResult, "panes" | "closed">): string {
  const open = `${r.panes} ${r.panes === 1 ? "terminal aberto" : "terminais abertos"}`;
  return r.closed ? `${open}, ${r.closed} ${r.closed === 1 ? "sessão encerrada" : "sessões encerradas"}` : open;
}

/** A linha de resumo. Busca cortada no limite não afirma que o termo não existe. */
export function foundText(r: Pick<SessSearchResult, "groups" | "partial">): string {
  const n = r.groups.filter((g) => g.count > 0).length;
  if (n > 0) return `${n} ${n === 1 ? "sessão" : "sessões"} com o termo`;
  return r.partial ? "Nada encontrado no que deu tempo de ler" : "Nenhuma sessão tem esse termo";
}

/** dobra para busca sem acento/maiúscula, igual ao backend (foldRune). */
export function foldText(s: string): string {
  return s.normalize("NFD").replace(/\p{Mn}+/gu, "").toLowerCase();
}

export const scopeLabel = (scope: string): string =>
  scope === "conversa" ? "Conversa" : scope === "memoria" ? "Memória" : scope === "instrucoes" ? "Instruções" : scope === "estado" ? "Estado salvo" : scope;

/**
 * Dobra o trecho mantendo, para cada caractere dobrado, o intervalo de origem no texto
 * original — igual ao backend (foldText). Assim o destaque funciona mesmo com acento.
 */
function foldWithMap(s: string, fold: boolean): { folded: string; start: number[]; end: number[] } {
  let folded = "";
  const start: number[] = [];
  const end: number[] = [];
  let i = 0;
  for (const ch of s) {
    const next = i + ch.length;
    const f = fold ? ch.normalize("NFD").replace(/\p{Mn}+/gu, "").toLowerCase() : ch.toLowerCase();
    for (const c of f) {
      folded += c;
      start.push(i);
      end.push(next);
    }
    i = next;
  }
  return { folded, start, end };
}

/**
 * Parte o trecho em pedaços, marcando o que casa o termo (destaque na UI). Faz a mesma
 * dobra do backend; no modo regex tenta compilar o padrão sobre o texto dobrado.
 */
export function highlightParts(snippet: string, req: { term: string; fold: boolean; word: boolean; regex: boolean }): { text: string; hit: boolean }[] {
  const { folded, start, end } = foldWithMap(snippet, req.fold);
  const ranges: [number, number][] = []; // em índice de caractere dobrado
  if (req.regex) {
    try {
      const src = req.fold ? foldText(req.term) : req.term.toLowerCase();
      const re = new RegExp(src, "gu");
      for (let m = re.exec(folded); m; m = re.exec(folded)) {
        if (m[0].length === 0) {
          re.lastIndex++;
          continue;
        }
        ranges.push([m.index, m.index + m[0].length]);
      }
    } catch {
      return [{ text: snippet, hit: false }];
    }
  } else {
    const pat = req.fold ? foldText(req.term) : req.term.toLowerCase();
    if (!pat) return [{ text: snippet, hit: false }];
    const word = (c: string | undefined) => !!c && /[\p{L}\p{N}_]/u.test(c);
    for (let i = folded.indexOf(pat); i >= 0; i = folded.indexOf(pat, i + pat.length)) {
      if (req.word && (word(folded[i - 1]) || word(folded[i + pat.length]))) continue;
      ranges.push([i, i + pat.length]);
    }
  }
  if (ranges.length === 0) return [{ text: snippet, hit: false }];
  const parts: { text: string; hit: boolean }[] = [];
  let at = 0; // em índice do texto original
  for (const [a, b] of ranges) {
    const os = start[a];
    const oe = end[b - 1];
    if (os > at) parts.push({ text: snippet.slice(at, os), hit: false });
    parts.push({ text: snippet.slice(os, oe), hit: true });
    at = oe;
  }
  if (at < snippet.length) parts.push({ text: snippet.slice(at), hit: false });
  return parts;
}

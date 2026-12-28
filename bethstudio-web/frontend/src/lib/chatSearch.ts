// Ctrl+F na conversa do chat: acha o texto nas mensagens e nos chips de ação, sem diferenciar
// maiúsculas nem acentos. Funções puras, testadas em tests/chatSearch.test.ts.
import type { ChatBlock, ChatItem } from "./chat.ts";
import { replyBody } from "./chatReply.ts";
import { classifyUser } from "./chatSystem.ts";
import { shortArg, toolKind } from "./chatView.ts";

/** Texto sem acento e em minúsculas, com o índice original de cada unidade (para marcar o trecho certo). */
export function fold(s: string): { text: string; map: number[] } {
  let text = "";
  const map: number[] = [];
  for (let i = 0; i < s.length; i++) {
    const f = s[i].normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
    for (let k = 0; k < f.length; k++) {
      text += f[k];
      map.push(i);
    }
  }
  return { text, map };
}

/** Trechos [início, fim) do texto original onde a busca aparece (sem sobrepor). */
export function matchRanges(hay: string, query: string): Array<[number, number]> {
  const q = fold(query.trim()).text;
  if (!q) return [];
  const h = fold(hay);
  const out: Array<[number, number]> = [];
  let from = 0;
  for (;;) {
    const i = h.text.indexOf(q, from);
    if (i < 0) break;
    out.push([h.map[i], h.map[i + q.length - 1] + 1]);
    from = i + q.length;
  }
  return out;
}

export interface SearchUnit {
  itemId: string;
  /** chave da mensagem/bloco na tela (data-seg): id da mensagem do usuário ou `${id}:${bloco}` */
  key: string;
  text: string;
  block?: ChatBlock;
}

export interface Hit {
  itemId: string;
  key: string;
  /** o n-ésimo trecho dentro da mesma unidade */
  ordinal: number;
  block?: ChatBlock;
}

/** O que a busca lê: texto do usuário (já sem avisos injetados), textos do agente e o argumento de cada ação. */
export function searchUnits(items: ChatItem[]): SearchUnit[] {
  const out: SearchUnit[] = [];
  for (const it of items) {
    if (it.kind === "user") {
      const c = classifyUser(it);
      if (c.kind === "text" && c.text.trim()) out.push({ itemId: it.id, key: it.id, text: replyBody(c.text) });
    } else if (it.kind === "assistant") {
      (it.blocks ?? []).forEach((b, i) => {
        const key = `${it.id}:${i}`;
        if (b.kind === "text" && (b.text ?? "").trim()) out.push({ itemId: it.id, key, text: b.text ?? "" });
        else if (b.kind === "tool") {
          const arg = shortArg(toolKind(b.tool), b.brief);
          if (arg) out.push({ itemId: it.id, key, text: arg, block: b });
        }
      });
    }
  }
  return out;
}

export function findHits(items: ChatItem[], query: string): Hit[] {
  if (!query.trim()) return [];
  const hits: Hit[] = [];
  for (const u of searchUnits(items)) {
    matchRanges(u.text, query).forEach((_, ordinal) => hits.push({ itemId: u.itemId, key: u.key, ordinal, block: u.block }));
  }
  return hits;
}

/** Próximo/anterior, com volta nas pontas. */
export function stepHit(cur: number, n: number, dir: 1 | -1): number {
  return n <= 0 ? 0 : (((cur + dir) % n) + n) % n;
}

export function hitLabel(cur: number, n: number, query: string): string {
  if (!query.trim()) return "";
  return n === 0 ? "Nada encontrado" : `${cur + 1} de ${n}`;
}

/** Quantas mensagens desenhar para o item `itemId` entrar na janela (nunca menos que o atual). */
export function shownFor(items: ChatItem[], itemId: string, shown: number): number {
  const idx = items.findIndex((i) => i.id === itemId);
  if (idx < 0) return shown;
  return Math.max(shown, items.length - idx + 2);
}

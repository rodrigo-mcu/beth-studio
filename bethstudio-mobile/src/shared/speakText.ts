// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/speakText.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

import { isWriteOption, optionCheck, type AgentMenu } from "./agentMenu";
import type { ChatItem } from "./chat";

// "Ouvir" no celular: o que se lê da resposta do agente. Tira a marcação, resume código,
// tabelas, links e caminhos, e corta em frases curtas (a voz do aparelho engasga com texto
// longo, e é pela frase que Pausar e Continuar funcionam). Funções puras: tests/speakText.test.ts.
// Sem lookbehind nas expressões: iPhone antigo não abre a página com ele.

const MAX_CHUNK = 220;

const fileName = (p: string) => p.replace(/:\d+(?::\d+)?$/, "").split(/[\\/]/).filter(Boolean).pop() ?? p;

/** Trecho entre crases: caminho vira só o nome do arquivo; o resto fica. */
function inlineCode(s: string): string {
  return /^(?:[A-Za-z]:|~|\.{1,2})?[\\/]?(?:[^\s\\/]+[\\/])+[^\s\\/]*$/.test(s) ? fileName(s) : s;
}

function cleanInline(s: string): string {
  return s
    .replace(/!\[[^\]]*\]\([^)]*\)/g, "imagem")
    .replace(/\[([^\]]+)\]\([^)]*\)/g, "$1")
    .replace(/<?https?:\/\/[^\s>)]+>?/g, "link")
    .replace(/`+([^`]+)`+/g, (_, c: string) => inlineCode(c.trim()))
    .replace(/(^|[\s("'])((?:[A-Za-z]:[\\/]|~\/|\.{1,2}\/|\/)(?:[^\s\\/"')]+[\\/])+[^\s\\/"'),;]*)/g, (_, a: string, p: string) => {
      const end = /[.!?:]+$/.exec(p)?.[0] ?? "";
      return a + fileName(p.slice(0, p.length - end.length)) + end;
    })
    .replace(/\*\*|__|~~/g, "")
    .replace(/(^|[\s(])[*_]([^*_\s][^*_]*)[*_]/g, "$1$2")
    .replace(/<\/?[a-z][^>]*>/gi, " ")
    .replace(/\s+(?:→|->|=>|>|·|\|)\s+/g, ", ")
    .replace(/[→←↑↓│─]/g, " ")
    .replace(/\p{Extended_Pictographic}\uFE0F?/gu, "")
    .replace(/\s+/g, " ")
    .trim();
}

/** Uma frase por pedaço; frase comprida quebra na vírgula ou no espaço. */
export function splitSentences(text: string, max = MAX_CHUNK): string[] {
  const out: string[] = [];
  let from = 0;
  const push = (s: string) => {
    let t = s.trim();
    while (t.length > max) {
      const head = t.slice(0, max);
      const comma = Math.max(head.lastIndexOf(", "), head.lastIndexOf("; "));
      const space = head.lastIndexOf(" ");
      const cut = comma > max / 3 ? comma + 1 : space > 0 ? space : max;
      out.push(t.slice(0, cut).trim());
      t = t.slice(cut).trim();
    }
    if (/[\p{L}\p{N}]/u.test(t)) out.push(t);
  };
  for (let i = 0; i < text.length; i++) {
    if (!".!?…".includes(text[i]!) || (i + 1 < text.length && text[i + 1] !== " ")) continue;
    // "1. " e "ex. " não terminam frase
    if (text[i] === "." && /(?:^|\s)(?:\d+|ex|etc|Sr|Sra|Dr|Dra|nº)$/.test(text.slice(from, i))) continue;
    push(text.slice(from, i + 1));
    from = i + 1;
  }
  push(text.slice(from));
  return out;
}

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many.replace("%", String(n)));

/** Markdown da resposta -> frases para falar. */
export function speechChunks(md: string): string[] {
  const out: string[] = [];
  const lines = md.replace(/\r\n?/g, "\n").split("\n");
  let para: string[] = [];
  const flush = () => {
    const t = cleanInline(para.join(" "));
    para = [];
    if (t) out.push(...splitSentences(t));
  };
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i]!;
    const fence = /^\s*(`{3,}|~{3,})/.exec(l);
    if (fence) {
      flush();
      const close = fence[1]!;
      for (i++; i < lines.length && !lines[i]!.trim().startsWith(close); i++);
      if (out[out.length - 1] !== "Trecho de código.") out.push("Trecho de código.");
      continue;
    }
    if (/^\s*\|/.test(l) && /^\s*\|?\s*:?-{2,}/.test(lines[i + 1] ?? "")) {
      flush();
      let rows = 0;
      for (i += 2; i < lines.length && /^\s*\|/.test(lines[i]!); i++) rows++;
      i--;
      out.push(`Tabela com ${plural(rows, "uma linha", "% linhas")}.`);
      continue;
    }
    if (!l.trim() || /^\s*([-*_])(?:\s*\1){2,}\s*$/.test(l)) {
      flush();
      continue;
    }
    const block = /^\s*(?:#{1,6}\s+|>\s?|[-*+]\s+(?:\[[ xX]\]\s+)?|(\d+)[.)]\s+)(.*)$/.exec(l);
    if (block) {
      flush();
      para.push(block[1] ? `${block[1]}, ${block[2]}` : block[2]!);
      if (/^\s*#/.test(l)) flush();
      continue;
    }
    para.push(l.trim());
  }
  flush();
  return out;
}

/** A última resposta do agente: o texto depois da última ação dele no turno. */
export function lastReply(items: ChatItem[]): { id: string; text: string } | null {
  let end = items.length - 1;
  while (end >= 0 && items[end]!.kind !== "assistant") end--;
  let id = "";
  const parts: string[] = [];
  for (let i = end; i >= 0 && items[i]!.kind === "assistant"; i--) {
    const blocks = items[i]!.blocks ?? [];
    for (let b = blocks.length - 1; b >= 0; b--) {
      const t = blocks[b]!.kind === "text" ? (blocks[b]!.text ?? "").trim() : "";
      if (t) {
        parts.unshift(t);
        id ||= items[i]!.id;
      } else if (blocks[b]!.kind === "tool" && parts.length) return { id, text: parts.join("\n\n") };
    }
  }
  return parts.length ? { id, text: parts.join("\n\n") } : null;
}

/** Uma resposta do chat: o texto depois da última ação; terminou numa ação, todo o texto. */
export function afterLastAction(segments: { kind: string; text?: string }[]): string {
  const join = (s: typeof segments) => s.flatMap((x) => (x.kind === "text" && x.text?.trim() ? [x.text] : [])).join("\n\n");
  let from = segments.length;
  while (from > 0 && segments[from - 1]!.kind !== "actions") from--;
  return join(segments.slice(from)) || join(segments);
}

/** A pergunta na tela e as opções. */
export function menuChunks(menu: AgentMenu): string[] {
  const ask = cleanInline(menu.question || menu.title || (menu.kind === "permission" ? "O agente pede permissão" : "Escolha uma opção"));
  const out = splitSentences(ask);
  if (menu.kind === "permission") out.unshift("O agente pede permissão.");
  menu.options.forEach((o, i) => {
    const { checked, label } = optionCheck(o);
    if (isWriteOption(o)) out.push("Ou escreva outra resposta.");
    else out.push(...splitSentences(`Opção ${o.num ?? i + 1}: ${cleanInline(label)}${checked ? ", marcada" : ""}.`));
  });
  return out;
}

/** O que o "Ouvir" lê de um terminal: a última resposta e, se houver, a pergunta na tela. */
export function answerChunks(m: { state: string; items: ChatItem[] }, menu: AgentMenu | null): string[] {
  const reply = m.state === "ok" ? lastReply(m.items) : null;
  return [...(reply ? speechChunks(reply.text) : []), ...(menu ? menuChunks(menu) : [])];
}

/** Identidade da pergunta: mover o cursor ou marcar uma caixa não é pergunta nova. */
export function menuSignature(menu: AgentMenu | null): string {
  return menu ? JSON.stringify([menu.title.replace(/[✔☐☒✓]/g, "").replace(/\s+/g, " "), menu.question ?? "", menu.options.map((o) => optionCheck(o).label)]) : "";
}

// "Responder" do chat: cita a mensagem do agente como num e-mail (linhas com "> "), acha o que a pessoa
// escreveu entre as linhas citadas e monta o que o agente recebe. Também reconhece uma resposta já enviada,
// para o chat mostrar a citação separada. Funções puras, testadas em tests/chatReply.test.ts.
import { insertAtSelection } from "./chatAttach.ts";
import { fmtTime } from "./chatView.ts";

const START_CHARS = 200; // resposta só no fim: começo da mensagem
const START_LINES = 3;
const PIECE_CHARS = 1200; // trecho escolhido pela pessoa, ou item respondido

const QUOTED = /^>/;
const unquote = (line: string) => line.replace(/^> ?/, "");
const quoteLines = (text: string) =>
  text
    .split("\n")
    .map((l) => (l.trim() ? `> ${l}` : ">"))
    .join("\n");
const norm = (s: string) => s.replace(/\r\n?/g, "\n").replace(/\s+/g, " ").trim();

/** O texto com que a janela abre: a citação e uma linha vazia, onde fica o cursor. */
export function quoteDraft(text: string): string {
  return `${quoteLines(text.replace(/\r\n?/g, "\n").trim())}\n`;
}

/** Mais um trecho num rascunho que já existe. */
export function addQuote(draft: string, text: string): string {
  return `${draft.replace(/\s+$/u, "")}\n${quoteDraft(text)}`;
}

export function isQuotedLine(line: string): boolean {
  return QUOTED.test(line);
}

export interface ReplyPart {
  /** o trecho citado logo acima ("" = nenhum) */
  quote: string;
  text: string;
}

const trimBlank = (lines: string[]) => lines.join("\n").replace(/^(?:[^\S\n]*\n)+/, "").replace(/\s+$/u, "");

/** O que foi escrito, cada parte com a citação que vem antes dela; `after`: sobrou citação depois da última. */
function split(draft: string): { parts: ReplyPart[]; after: boolean } {
  const parts: ReplyPart[] = [];
  let run: string[] = [];
  let own: string[] = [];
  const close = () => {
    const text = trimBlank(own);
    if (text) {
      parts.push({ quote: trimBlank(run), text });
      run = [];
    } else if (run.length && own.length) run.push("");
    own = [];
  };
  for (const line of draft.replace(/\r\n?/g, "\n").split("\n")) {
    if (QUOTED.test(line)) {
      close();
      run.push(unquote(line));
    } else own.push(line);
  }
  close();
  return { parts, after: trimBlank(run) !== "" };
}

const FENCE = /^\s*(```|~~~)/;
const ITEM = /^(\s*)(?:[-*+•]|\d+[.)])\s/;

/** O item, parágrafo ou bloco de código que fica logo acima da resposta. */
export function lastPiece(quote: string): string {
  const l = quote.split("\n");
  let i = l.length - 1;
  if (FENCE.test(l[i])) {
    let open = i - 1;
    while (open >= 0 && !FENCE.test(l[open])) open--;
    if (open >= 0) return l.slice(open).join("\n");
  }
  for (; i > 0; i--) {
    const item = ITEM.exec(l[i]);
    if (item && item[1].length < 2) break;
    const up = l[i - 1];
    if (up.trim() === "") {
      if (!/^\s{2,}\S/.test(l[i])) break; // parágrafo solto; recuado, ainda é do item de cima
      while (i - 1 > 0 && l[i - 1].trim() === "") i--;
    } else if (FENCE.test(up)) break;
  }
  return l.slice(i).join("\n");
}

function cut(line: string, max: number): string {
  if (line.length <= max) return line;
  const s = line.slice(0, max + 1);
  const sp = s.lastIndexOf(" ");
  return `${(sp > max / 2 ? s.slice(0, sp) : s).replace(/[\s,;:.]+$/u, "")}…`;
}

/** O começo do texto, sem passar do limite; "…" quando ficou coisa de fora. */
export function startOf(quote: string, max: number, maxLines = Infinity): string {
  const out: string[] = [];
  let left = max;
  let n = 0;
  const lines = quote.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (!line.trim()) {
      if (out.length) out.push("");
      continue;
    }
    if (n >= maxLines || left < 20 || (n > 0 && line.length > left)) {
      const t = trimBlank(out);
      return t.endsWith("…") ? t : `${t} …`;
    }
    out.push(cut(line, left));
    if (line.length > left) return trimBlank(out);
    left -= line.length;
    n++;
  }
  return trimBlank(out);
}

export type ReplyMode = "empty" | "end" | "between" | "plain";

export interface ReplyPlan {
  mode: ReplyMode;
  parts: ReplyPart[];
}

/** O que será enviado. `original`: a mensagem inteira do agente, para saber se a pessoa escolheu o trecho. */
export function planReply(draft: string, original: string): ReplyPlan {
  const { parts, after } = split(draft);
  if (parts.length === 0) return { mode: "empty", parts };
  if (parts.every((p) => !p.quote)) return { mode: "plain", parts };
  if (parts.length === 1 && !after) {
    const chosen = norm(parts[0].quote) !== norm(original);
    const quote = chosen ? startOf(parts[0].quote, PIECE_CHARS) : startOf(parts[0].quote, START_CHARS, START_LINES);
    return { mode: "end", parts: [{ quote, text: parts[0].text }] };
  }
  return { mode: "between", parts: parts.map((p) => ({ quote: p.quote && startOf(lastPiece(p.quote), PIECE_CHARS), text: p.text })) };
}

/** A frase da janela: o que vai para o agente. */
export function planLine(plan: ReplyPlan, draft: string, opened: string): string {
  switch (plan.mode) {
    case "empty":
      return draft.trim() === opened.trim() ? "Escreva embaixo de cada trecho ou só no final." : "Para responder a um trecho, aperte Enter no fim dele e escreva embaixo.";
    case "plain":
      return "Vai só a sua resposta, sem citação.";
    case "end":
      return plan.parts[0].quote.endsWith("…") ? "Vai a sua resposta com o começo da mensagem citada." : "Vai a sua resposta com o trecho citado.";
    case "between":
      return plan.parts.length === 1 ? "Vai a sua resposta com o trecho logo acima dela." : `Vão ${plan.parts.length} respostas, cada uma com o trecho logo acima dela.`;
  }
}

/** O aviso padrão de texto ditado (voice.go), no fim: é para o agente, não faz parte da resposta. */
const VOICE_NOTICE = /\n\n\[Mensagem ditada por voz [^\]]*\]\s*$/;
const HEAD = /^Em resposta à sua mensagem(?: das (\d{2}:\d{2})| de (\d{2}\/\d{2}) às (\d{2}:\d{2}))?:\n\n/;

function heading(ts: string | undefined, now: Date): string {
  const time = fmtTime(ts);
  if (!ts || !time) return "Em resposta à sua mensagem:";
  const d = new Date(ts);
  if (d.toDateString() === now.toDateString()) return `Em resposta à sua mensagem das ${time}:`;
  const two = (n: number) => String(n).padStart(2, "0");
  return `Em resposta à sua mensagem de ${two(d.getDate())}/${two(d.getMonth() + 1)} às ${time}:`;
}

/**
 * O texto que o agente recebe; null = nada escrito. A primeira linha é sempre nossa: uma resposta que comece
 * com "/" ou "!" não vira comando do agente. `notice`: o aviso de texto ditado, no fim.
 */
export function composeReply(plan: ReplyPlan, o: { ts?: string; now?: Date; notice?: string }): string | null {
  if (plan.mode === "empty") return null;
  const body = plan.parts.map((p) => (p.quote ? `${quoteLines(p.quote)}\n\n${p.text}` : p.text));
  const notice = o.notice?.trim();
  return [heading(o.ts, o.now ?? new Date()), ...body, ...(notice ? [notice] : [])].join("\n\n");
}

export interface SentReply {
  /** "14:32", "27/12, 14:32" ou "" */
  when: string;
  parts: ReplyPart[];
}

/** Uma mensagem da pessoa que saiu desta janela; null = mensagem comum. */
export function parseReply(text: string): SentReply | null {
  const t = text.replace(/\r\n?/g, "\n");
  const m = HEAD.exec(t);
  if (!m) return null;
  const { parts } = split(t.slice(m[0].length).replace(VOICE_NOTICE, ""));
  if (parts.length === 0) return null;
  return { when: m[1] ?? (m[2] ? `${m[2]}, ${m[3]}` : ""), parts };
}

/** Só o que a pessoa escreveu: o índice e a busca não leem a citação. */
export function replyBody(text: string): string {
  const r = parseReply(text);
  return r ? r.parts.map((p) => p.text).join("\n\n") : text;
}

/** A citação como texto corrido, sem as marcas de negrito e código. */
export function plainQuote(quote: string): string {
  return quote
    .split("\n")
    .filter((l) => l.trim() && !FENCE.test(l))
    .map((l) => l.replace(/\*\*|__|`/g, "").replace(/^#+\s+/, ""))
    .join("\n");
}

// --- edição ---------------------------------------------------------------------------------------

export interface TextEdit {
  /** troca [from, to) por text e põe o cursor em `cursor` */
  from: number;
  to: number;
  text: string;
  cursor: number;
}

/**
 * Enter numa linha citada: abre uma linha de resposta. No meio da linha, o resto continua citado embaixo;
 * no começo, a resposta fica acima. null = Enter comum.
 */
export function enterEdit(value: string, start: number, end: number): TextEdit | null {
  const from = value.lastIndexOf("\n", start - 1) + 1;
  const nl = value.indexOf("\n", start);
  const to = nl < 0 ? value.length : nl;
  const line = value.slice(from, to);
  if (start !== end || !isQuotedLine(line)) return null;
  const mark = /^> ?/.exec(line)?.[0].length ?? 0;
  if (start === to) return null; // no fim, a quebra comum já sai da citação
  if (start - from <= mark) return { from, to: from, text: "\n", cursor: from };
  return { from: start, to: start, text: "\n\n> ", cursor: start + 1 };
}

/** Texto ditado no cursor. Com o cursor numa linha citada, entra embaixo dela. */
export function dictateInto(value: string, start: number, end: number, text: string): { value: string; cursor: number } {
  const from = value.lastIndexOf("\n", start - 1) + 1;
  const nl = value.indexOf("\n", start);
  const to = nl < 0 ? value.length : nl;
  if (!isQuotedLine(value.slice(from, to))) return insertAtSelection(value, start, end, text);
  const head = `${value.slice(0, to)}\n${text}`;
  return { value: head + value.slice(to), cursor: head.length };
}

// --- rascunho por mensagem ------------------------------------------------------------------------

export const REPLY_DRAFTS_KEY = "bethstudio.replyDrafts";
const MAX_DRAFTS = 30;

export interface ReplyDraft {
  text: string;
  /** aviso de texto ditado, quando houve ditado */
  notice?: string;
}
type Stored = Record<string, ReplyDraft & { at: number }>;
type Store = { getItem(k: string): string | null; setItem(k: string, v: string): void };

function readAll(st: Store): Stored {
  try {
    const v = JSON.parse(st.getItem(REPLY_DRAFTS_KEY) ?? "{}") as Stored;
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter(([, d]) => d && typeof d.text === "string" && typeof d.at === "number"));
  } catch {
    return {};
  }
}

export function readReply(st: Store, key: string): ReplyDraft | null {
  const d = readAll(st)[key];
  return d ? { text: d.text, notice: d.notice } : null;
}

/** Vale guardar? Sem mudança, ou com tudo apagado, a janela reabre com a citação. */
export function keepable(text: string, opened: string): boolean {
  return text.trim() !== "" && text.trim() !== opened.trim();
}

/** null apaga. Devolve false se não coube (a janela então não fecha sozinha). */
export function writeReply(st: Store, key: string, d: ReplyDraft | null, now: number): boolean {
  const all = readAll(st);
  if (d) all[key] = { ...d, at: now };
  else if (key in all) delete all[key];
  else return true;
  const old = Object.keys(all).sort((a, b) => all[b].at - all[a].at).slice(MAX_DRAFTS);
  for (const k of old) delete all[k];
  try {
    st.setItem(REPLY_DRAFTS_KEY, JSON.stringify(all));
    return true;
  } catch {
    return false;
  }
}

/** As mensagens desta conversa com resposta começada (o prefixo das chaves). */
export function replyKeys(st: Store, prefix: string): Set<string> {
  return new Set(Object.keys(readAll(st)).filter((k) => k.startsWith(prefix)).map((k) => k.slice(prefix.length)));
}

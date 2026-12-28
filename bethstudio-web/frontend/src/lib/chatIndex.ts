// Índice das mensagens da pessoa no chat Fluido: a lista, o ponto em que a leitura está e o passo dos atalhos.
// Funções puras, testadas em tests/chatIndex.test.ts.
import type { ChatItem } from "./chat.ts";
import { extractUserImages, hideImageMarkdown } from "./chatImages.ts";
import { replyBody } from "./chatReply.ts";
import { shownFor } from "./chatSearch.ts";
import { classifyUser } from "./chatSystem.ts";
import { dayLabel, fmtTime } from "./chatView.ts";

export interface OwnMessage {
  id: string;
  /** o texto numa linha só */
  text: string;
  time: string;
  day: string;
}

const MAX = 200;

/** As mensagens escritas pela pessoa, na ordem. Avisos do sistema ficam fora. */
export function userMessages(items: ChatItem[], now: Date = new Date()): OwnMessage[] {
  const out: OwnMessage[] = [];
  for (const it of items) {
    if (it.kind !== "user") continue;
    const c = classifyUser(it);
    if (c.kind !== "text") continue;
    const line = hideImageMarkdown(replyBody(c.text), () => true).slice(0, MAX * 4).replace(/\s+/g, " ").trim();
    const imgs = it.images || extractUserImages(c.text).length;
    const text = line || (imgs ? `${imgs} ${imgs === 1 ? "imagem" : "imagens"}` : "(sem texto)");
    out.push({ id: it.id, text: text.length > MAX ? text.slice(0, MAX - 1) + "…" : text, time: fmtTime(it.ts), day: dayLabel(it.ts, now) });
  }
  return out;
}

/**
 * Em qual mensagem a leitura está (-1 = não há nenhuma). `drawn`: as que estão na tela, com o topo de cada uma;
 * `line`: a altura de leitura; `pinned`: a que a pessoa acabou de escolher, que vale até ela rolar (perto do fim
 * a escolhida pode não alcançar o topo).
 */
export function currentMessage(msgs: OwnMessage[], drawn: { id: string; top: number }[], o: { line: number; atEnd: boolean; pinned: string | null }): number {
  if (msgs.length === 0) return -1;
  const pin = o.pinned ? msgs.findIndex((m) => m.id === o.pinned) : -1;
  if (pin >= 0) return pin;
  if (o.atEnd || drawn.length === 0) return msgs.length - 1;
  const tops = new Map(drawn.map((d) => [d.id, d.top]));
  let cur = -1;
  let first = -1;
  msgs.forEach((m, i) => {
    const top = tops.get(m.id);
    if (top === undefined) return;
    if (first < 0) first = i;
    if (top <= o.line) cur = i;
  });
  return cur >= 0 ? cur : Math.max(0, first - 1);
}

/**
 * Para onde vai o atalho. `past`: o começo da mensagem atual já saiu por cima, então "anterior" volta a ele.
 * "start"/"end": não há outra para esse lado.
 */
export function stepMessage(n: number, cur: number, dir: 1 | -1, past: boolean): number | "start" | "end" | null {
  if (n === 0 || cur < 0) return null;
  if (dir < 0 && past) return cur;
  const to = cur + dir;
  return to < 0 ? "start" : to >= n ? "end" : to;
}

/** Valor de `shown` para o item entrar na janela, que no Fluido tem `perPage` mensagens por unidade. */
export function drawCount(items: ChatItem[], id: string, shown: number, perPage: number): number {
  return Math.max(shown, Math.ceil(shownFor(items, id, 0) / perPage));
}

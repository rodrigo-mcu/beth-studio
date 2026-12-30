// Sugestão de próxima mensagem do Claude Code no campo do chat do PC.
//
// O Claude Code só a mostra na tela do terminal, apagada, depois do "❯" (no PC se aceita com Tab):
// não vai para a conversa gravada nem para gancho; a saída própria (--prompt-suggestions) só existe
// com -p. Aqui ela sai da tela que o Studio já recebe daquele terminal (lastScreens), então vale igual
// no Windows e no WSL e com o terminal coberto pelo chat, sem pedir nada ao programa.
//
// Mesma regra de cor da hibernação e do celular (sgrMuted.ts); aqui a sugestão pode ocupar mais de
// uma linha (terminal estreito), e qualquer trecho com cor normal quer dizer texto digitado.

import { stripAnsi } from "./search.ts";
import { sgrMuted, type Muted } from "./sgrMuted.ts";

const PROMPT = /^\s*[│|]?\s*[>❯]/u;
const BORDER = /^\s*[╭╰┌└]?[─━═]{6,}(?:.*[─━═])?[╮╯┐┘]?\s*$/u;
const CSI = /^\x1b\[([0-9;:?<=>!]*)[ -/]*([@-~])/u;
const OTHER_ESCAPE = /^\x1b(?:\][^\x07\x1b]*(?:\x07|\x1b\\)|[()*+][0-9A-Za-z]|[@-Z\\-_=>78])/u;
// Dicas que o Claude Code põe apagadas no mesmo lugar e não são mensagem para mandar.
const HINT = /^(?:Try "[^"]*"|Press up to edit queued messages.*|Message @\S+)$/u;
/** a caixa fica perto do fim; embaixo dela só o rodapé e a lista de agentes */
const TAIL = 24;
const MAX = 1000;

/** As linhas da caixa (com cores), do "❯" até antes da borda de baixo; null = sem caixa à vista. */
function boxLines(screen: string): string[] | null {
  const lines = screen.split("\n");
  let end = lines.length;
  while (end > 0 && !stripAnsi(lines[end - 1]).trim()) end--;
  const plain = new Map<number, string>();
  const at = (i: number) => {
    let s = plain.get(i);
    if (s === undefined) plain.set(i, (s = stripAnsi(lines[i])));
    return s;
  };
  for (let i = end - 1; i > Math.max(0, end - TAIL); i--) {
    if (!PROMPT.test(at(i)) || !BORDER.test(at(i - 1))) continue;
    let j = i + 1;
    while (j < end && !BORDER.test(at(j))) j++;
    return j < end ? lines.slice(i, j) : null;
  }
  return null;
}

/** A sugestão na caixa do Claude (tela da ponte, com escapes SGR); "" = não há. */
export function claudeSuggestion(screen: string | undefined): string {
  if (!screen) return "";
  const box = boxLines(screen);
  if (!box) return "";
  let mut: Muted = { faint: false, gray: false };
  let prompt = false;
  const out: string[] = [];
  for (const line of box) {
    let text = "";
    for (let i = 0; i < line.length; ) {
      if (line[i] === "\x1b") {
        const rest = line.slice(i, i + 4096);
        const m = CSI.exec(rest) ?? OTHER_ESCAPE.exec(rest);
        if (m?.[2] === "m") mut = sgrMuted(m[1], mut);
        i += m ? m[0].length : 1;
        continue;
      }
      const c = line[i++];
      if (!prompt) {
        if (c === ">" || c === "❯") {
          prompt = true;
          mut = { ...mut, gray: false }; // com o turno rodando o próprio ❯ é cinza
        }
        continue;
      }
      if (/\s/u.test(c)) text += " ";
      else if (c === "│" || c === "|") text += c; // lateral da caixa: sai abaixo
      else if (mut.faint || mut.gray) text += c;
      else return ""; // cor normal: alguém digitou
    }
    text = text.replace(/\s*│\s*$/u, "").replace(/^\s*│/u, "").trim();
    if (text) out.push(text);
  }
  const all = out.join(" ").replace(/ {2,}/gu, " ");
  return !all || all.length > MAX || HINT.test(all) ? "" : all;
}

export interface SuggestSource {
  onScreen: (pane: number, fn: (s: { text: string; offset?: number }) => void) => () => void;
}

/** Espera entre duas leituras: a tela pode chegar dezenas de vezes por segundo. */
export const SUGGEST_GAP = 200;

/**
 * Acompanha a sugestão do terminal e avisa só quando ela muda. A primeira leitura é na hora (a última
 * tela já está na página); depois, no máximo uma a cada SUGGEST_GAP. Tela rolada para o histórico não
 * mostra a caixa: fica o que se sabia.
 */
export function watchSuggestion(src: SuggestSource, pane: number, onChange: (text: string) => void): () => void {
  let latest: string | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let last = "";
  const read = () => {
    if (latest === null) return;
    const t = claudeSuggestion(latest);
    latest = null;
    if (t !== last) onChange((last = t));
  };
  const stop = src.onScreen(pane, (s) => {
    if (s.offset) return;
    latest = s.text;
    if (timer !== undefined) return;
    read();
    timer = setTimeout(function tick() {
      timer = undefined;
      if (latest === null) return;
      read();
      timer = setTimeout(tick, SUGGEST_GAP);
    }, SUGGEST_GAP);
  });
  return () => {
    stop();
    clearTimeout(timer);
  };
}

/** Tab ou seta para a direita, sem modificador, com o campo vazio: aceita a sugestão. */
export function acceptsSuggestion(e: { key: string; shiftKey: boolean; ctrlKey: boolean; altKey: boolean; metaKey: boolean; isComposing: boolean }): boolean {
  return (e.key === "Tab" || e.key === "ArrowRight") && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey && !e.isComposing;
}

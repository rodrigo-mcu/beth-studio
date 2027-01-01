// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/replyText.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Uma resposta que saiu do "Responder" do chat (lib/chatReply.ts): o que foi citado e o que a pessoa escreveu. Puro.

export const QUOTED = /^>/;

export const unquote = (line: string) => line.replace(/^> ?/, "");

export interface ReplyPart {
  /** o trecho citado logo acima ("" = nenhum) */
  quote: string;
  text: string;
}

export const trimBlank = (lines: string[]) => lines.join("\n").replace(/^(?:[^\S\n]*\n)+/, "").replace(/\s+$/u, "");

/** O que foi escrito, cada parte com a citação que vem antes dela; `after`: sobrou citação depois da última. */
export function splitReply(draft: string): { parts: ReplyPart[]; after: boolean } {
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

export const FENCE = /^\s*(```|~~~)/;

/** O aviso padrão de texto ditado (voice.go), no fim: é para o agente, não faz parte da resposta. */
const VOICE_NOTICE = /\n\n\[Mensagem ditada por voz [^\]]*\]\s*$/;
const HEAD = /^Em resposta à sua mensagem(?: das (\d{2}:\d{2})| de (\d{2}\/\d{2}) às (\d{2}:\d{2}))?:\n\n/;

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
  const { parts } = splitReply(t.slice(m[0].length).replace(VOICE_NOTICE, ""));
  if (parts.length === 0) return null;
  return { when: m[1] ?? (m[2] ? `${m[2]}, ${m[3]}` : ""), parts };
}

/** A citação como texto corrido, sem as marcas de negrito e código. */
export function plainQuote(quote: string): string {
  return quote
    .split("\n")
    .filter((l) => l.trim() && !FENCE.test(l))
    .map((l) => l.replace(/\*\*|__|`/g, "").replace(/^#+\s+/, ""))
    .join("\n");
}

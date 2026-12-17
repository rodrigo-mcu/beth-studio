// "Perguntas do Claude em painel" (claude_questions_api.go): tipos e funções puras da janela,
// testadas em tests/claudeQuestions.test.ts. Opcional, desligada por padrão.

export interface ClaudeQuestion {
  text: string;
  context?: string;
  options?: string[];
}

export interface ChatQuestions {
  state: string;
  session?: string;
  id?: string;
  phase?: string;
  asking?: boolean;
  items: ClaudeQuestion[];
}

export const EMPTY_QUESTIONS: ChatQuestions = { state: "", items: [] };

/** Resposta de uma pergunta: texto livre ou opção escolhida; vazio = pulada. */
export type QuestionAnswers = Record<number, string>;

/** Chave da resposta do Claude (uma por sessão e mensagem): respondida ou dispensada some. */
export function questionsKey(q: ChatQuestions | null | undefined): string {
  if (!q || !q.id || !q.session) return "";
  return `${q.session}:${q.id}`;
}

/** Perguntas a mostrar: só com o turno terminado, sem menu nativo na tela e fora das já tratadas. */
export function visibleQuestions(q: ChatQuestions | null | undefined, done: ReadonlySet<string>): ClaudeQuestion[] {
  if (!q || q.state !== "ok" || q.asking || q.phase !== "ready") return [];
  const key = questionsKey(q);
  if (!key || done.has(key)) return [];
  return q.items ?? [];
}

/** "3 perguntas" / "1 pergunta". */
export function questionsBadge(n: number): string {
  return n === 1 ? "1 pergunta" : `${n} perguntas`;
}

/** A pergunta resumida que vai na resposta (uma linha, até max caracteres). */
export function shortQuestion(text: string, max = 120): string {
  const one = text.replace(/\s+/g, " ").trim();
  const chars = Array.from(one);
  if (chars.length <= max) return one;
  return chars.slice(0, max - 1).join("").trimEnd() + "…";
}

/**
 * A mensagem única que vai ao terminal, só com as respondidas:
 *
 *   Respostas às suas perguntas:
 *   1. «pergunta» → resposta
 *
 * "" = nenhuma respondida.
 */
export function answersMessage(items: ClaudeQuestion[], answers: QuestionAnswers): string {
  const lines: string[] = [];
  items.forEach((q, i) => {
    const a = (answers[i] ?? "").replace(/\s+/g, " ").trim();
    if (!a) return;
    lines.push(`${lines.length + 1}. «${shortQuestion(q.text)}» → ${a}`);
  });
  if (!lines.length) return "";
  return ["Respostas às suas perguntas:", ...lines].join("\n");
}

/** Quantas têm resposta. */
export function answeredCount(items: ClaudeQuestion[], answers: QuestionAnswers): number {
  return items.reduce((n, _q, i) => n + ((answers[i] ?? "").trim() ? 1 : 0), 0);
}

/** Lembra as respostas já tratadas (respondidas ou dispensadas), com teto. */
export function rememberDone(done: ReadonlySet<string>, key: string, max = 200): Set<string> {
  const next = new Set(done);
  if (!key) return next;
  next.delete(key);
  next.add(key);
  while (next.size > max) {
    const first = next.values().next().value;
    if (first === undefined) break;
    next.delete(first);
  }
  return next;
}

const DONE_KEY = "bethstudio.claudeQuestions.done";

export function loadDone(store?: Pick<Storage, "getItem"> | null): Set<string> {
  try {
    const raw = (store ?? localStorage).getItem(DONE_KEY);
    const arr = raw ? (JSON.parse(raw) as unknown) : [];
    return new Set(Array.isArray(arr) ? arr.filter((x): x is string => typeof x === "string") : []);
  } catch {
    return new Set();
  }
}

export function saveDone(done: ReadonlySet<string>, store?: Pick<Storage, "setItem"> | null): void {
  try {
    (store ?? localStorage).setItem(DONE_KEY, JSON.stringify([...done]));
  } catch {
    /* sem armazenamento */
  }
}

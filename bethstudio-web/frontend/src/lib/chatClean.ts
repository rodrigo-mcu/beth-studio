// Estilo "Limpo" do chat: uma linha por ação, com o verbo no tempo certo; rodapé da resposta com o modelo e os
// tokens; cartão de permissão. Os turnos são os do Fluido (chatFluid.ts). Testado em tests/chatClean.test.ts.
import type { ChatBlock, ChatItem } from "./chat.ts";
import { contextLine, modelLabel, type ChatUsage, type ContextWindow } from "./chatContext.ts";
import type { FluidRow } from "./chatFluid.ts";
import { toolKind, toolStatus, type ToolKind } from "./chatView.ts";

const SHOWN = 5;

/** Quantas ações do começo de uma série ficam juntas numa linha só; as últimas aparecem uma a uma. */
export const groupedCount = (n: number): number => (n > SHOWN + 1 ? n - SHOWN : 0); // juntar uma só não economiza nada

const VERBS: Record<Exclude<ToolKind, "other">, [now: string, done: string, ask: string]> = {
  read: ["Lendo", "Leu", "Ler"],
  edit: ["Editando", "Editou", "Editar"],
  bash: ["Executando", "Executou", "Executar"],
  search: ["Buscando", "Buscou", "Buscar"],
  web: ["Consultando", "Consultou", "Consultar"],
  task: ["Tarefa", "Tarefa", "Tarefa"],
};

/** "Lendo", "Leu", ou "Ler" enquanto o agente espera a pessoa liberar. Ferramenta desconhecida: o nome dela. */
export function actionVerb(b: ChatBlock, waiting: boolean): string {
  const kind = toolKind(b.tool);
  if (kind === "other") return b.tool || "Ferramenta";
  const [now, done, ask] = VERBS[kind];
  const st = toolStatus(b);
  // sem resultado e sem estar em curso: foi interrompida, não dá para dizer que terminou
  return st === "running" ? (waiting ? ask : now) : st === "none" ? ask : done;
}

/** A ação parada na pergunta do agente. Com mais de uma em curso não dá para saber qual é: null. */
export function askedAction(items: ChatItem[]): { verb: string; text: string } | null {
  const pending = (items[items.length - 1]?.blocks ?? []).filter((b) => b.kind === "tool" && b.pending);
  const text = (pending[0]?.brief ?? "").trim();
  return pending.length === 1 && text ? { verb: actionVerb(pending[0], true), text } : null;
}

export interface ReplyMeta {
  model: string;
  /** tokens que o agente escreveu na última mensagem; 0 = a conversa não diz */
  output: number;
}

/** A conversa só traz a contagem da última resposta: o rodapé com modelo e tokens é só do último turno, já acabado. */
export function replyMeta(rows: FluidRow[], usage: ChatUsage | null): { key: string; meta: ReplyMeta } | null {
  if (!usage) return null;
  for (let i = rows.length - 1; i >= 0; i--) {
    const r = rows[i];
    if (r.type !== "turn") continue;
    const meta = { model: modelLabel(usage.model), output: usage.output && usage.output > 0 ? usage.output : 0 };
    return r.live || r.answer.length === 0 || (!meta.model && !meta.output) ? null : { key: r.key, meta };
  }
  return null;
}

/** "1.204 tokens" */
export const tokensLabel = (n: number): string => `${String(Math.round(n)).replace(/\B(?=(\d{3})+$)/g, ".")} ${n === 1 ? "token" : "tokens"}`;

/** O contexto junto do campo: o modelo e a contagem separados, para o modelo sair em painel estreito. */
export function contextParts(u: ChatUsage | null, setting: ContextWindow, provider = 0, guess = true): { model: string; count: string } | null {
  const line = contextLine(u, setting, provider, guess);
  if (!u || !line) return null;
  const model = modelLabel(u.model);
  return { model, count: (model ? line.slice(0, -` · ${model}`.length) : line).replace(/^contexto /, "") };
}

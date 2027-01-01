// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/chat.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Chat nativo do agente (chat_api.go): tipos e funções puras da janela, testadas em
// tests/chat.test.ts. Opcional: o padrão é "Só terminal" e nada é lido nem montado.

import { agentLabel } from "./agentNames";

export type ChatMode = "terminal" | "chat" | "both";

export interface ChatBlock {
  kind: "text" | "thinking" | "tool";
  text?: string;
  tool?: string;
  brief?: string;
  input?: string;
  result?: string;
  has_result?: boolean;
  err?: boolean;
  big?: boolean;
  pending?: boolean;
}

export interface ChatItem {
  id: string;
  seq: number;
  kind: "user" | "assistant" | "separator";
  text?: string;
  detail?: string;
  images?: number;
  ts?: string;
  done?: boolean;
  blocks?: ChatBlock[];
  rev: number;
}

export interface ChatPaneState {
  session: string;
  view: string;
  /** codex | opencode; ausente = Claude (chat_agents.go) */
  agent?: string;
}

export interface ChatState {
  default: string;
  internal: boolean;
  /** "Perguntas do Claude em painel" (claude_questions_api.go); desligada por padrão */
  questions?: boolean;
  max_readers: number;
  panes: Record<string, ChatPaneState>;
}

export const EMPTY_CHAT_STATE: ChatState = { default: "terminal", internal: false, max_readers: 6, panes: {} };

/** Mensagem que o Claude ainda não leu (transcript_queue.go). Só o celular usa. */
export interface ChatQueued {
  id: string;
  text: string;
  ts?: string;
}

export interface ChatPoll {
  state: string;
  session?: string;
  epoch: number;
  rev: number;
  reset: boolean;
  items: ChatItem[];
  phase?: string;
  has_older: boolean;
  /** contexto da última resposta do agente: só contagens e o nome do modelo */
  usage?: { tokens: number; output?: number; model?: string; limit?: number };
  /** codex | opencode; ausente = Claude */
  agent?: string;
  /** a fila inteira; ausente = vazia, ou exe antigo */
  queued?: ChatQueued[];
  stats: { lines: number; skipped: number; read_kb: number };
}

export interface ChatModel {
  state: string;
  session: string;
  epoch: number;
  rev: number;
  items: ChatItem[];
  phase: string;
  hasOlder: boolean;
  usage: { tokens: number; output?: number; model?: string; limit?: number } | null;
  queued: ChatQueued[];
  /** a conversa trocou de sessão (/clear, /resume): a janela mostra "nova sessão" */
  switched: boolean;
  /** "" = Claude */
  agent: string;
}

export const EMPTY_CHAT: ChatModel = { state: "", session: "", epoch: 0, rev: 0, items: [], phase: "", hasOlder: false, usage: null, queued: [], switched: false, agent: "" };

export function isChatMode(v: string | undefined): v is ChatMode {
  return v === "terminal" || v === "chat" || v === "both";
}

/** A visão efetiva do terminal: sem sessão do agente gravada, só terminal. */
export function effectiveMode(state: ChatState, pane: number): ChatMode {
  const p = state.panes[String(pane)];
  if (!p) return "terminal";
  if (isChatMode(p.view)) return p.view;
  return isChatMode(state.default) ? state.default : "terminal";
}

/** O botão e o atalho: Terminal -> Chat -> Os dois -> Terminal. */
export function cycleMode(m: ChatMode): ChatMode {
  return m === "terminal" ? "chat" : m === "chat" ? "both" : "terminal";
}

/** O atalho: alterna entre Terminal e Chat (de "Os dois" volta ao terminal). */
export function toggleMode(m: ChatMode): ChatMode {
  return m === "terminal" ? "chat" : "terminal";
}

export const MODE_LABEL: Record<ChatMode, string> = { terminal: "Só terminal", chat: "Chat", both: "Os dois" };

/** O leitor só roda com o chat à vista. */
export function wantsReader(m: ChatMode): boolean {
  return m !== "terminal";
}

function sameUsage(a: ChatModel["usage"], b: ChatModel["usage"]): boolean {
  return a === b || (!!a && !!b && a.tokens === b.tokens && a.model === b.model && a.limit === b.limit);
}

function sameQueue(a: ChatQueued[], b: ChatQueued[]): boolean {
  return a.length === b.length && a.every((q, i) => q.id === b[i]!.id);
}

/** Junta a resposta do servidor ao que a janela já tem (mensagens por id, ordem por seq). */
export function applyPoll(prev: ChatModel, poll: ChatPoll): ChatModel {
  const agent = poll.agent ?? "";
  // Codex e OpenCode: o terminal passou a mostrar outra conversa (ou não dá para saber qual). A de
  // antes não fica na tela. "erro" e "limite" são passageiros e não mexem nela.
  if (poll.state !== "ok" && agent && poll.state !== "erro" && poll.state !== "limite") {
    return { ...EMPTY_CHAT, state: poll.state, session: poll.session ?? "", agent, switched: prev.items.length > 0 || prev.switched };
  }
  if (poll.state !== "ok") {
    return { ...prev, state: poll.state, session: poll.session ?? prev.session, agent };
  }
  const session = poll.session ?? "";
  const queued = sameQueue(poll.queued ?? [], prev.queued) ? prev.queued : (poll.queued ?? []);
  // nada mudou: devolve o mesmo objeto, para o React não redesenhar a conversa a cada consulta
  if (!poll.reset && poll.items.length === 0 && prev.agent === agent && prev.state === "ok" && poll.rev === prev.rev && poll.epoch === prev.epoch && session === prev.session && (poll.phase ?? "") === prev.phase && poll.has_older === prev.hasOlder && queued === prev.queued && sameUsage(poll.usage ?? null, prev.usage)) return prev;
  const switched = prev.session !== "" && session !== prev.session ? true : prev.switched;
  let items: ChatItem[];
  if (poll.reset) {
    items = poll.items.slice();
  } else if (poll.items.length === 0) {
    items = prev.items;
  } else {
    const byId = new Map(prev.items.map((i) => [i.id, i]));
    for (const it of poll.items) byId.set(it.id, it);
    items = [...byId.values()];
  }
  if (items !== prev.items) items.sort((a, b) => a.seq - b.seq);
  return { state: "ok", session, epoch: poll.epoch, rev: poll.rev, items, phase: poll.phase ?? "", hasOlder: poll.has_older, usage: poll.usage ?? null, queued, switched, agent };
}

/** Logo depois de um envio (15 s no máximo): a mensagem da pessoa entra na conversa sem esperar o ciclo comum. */
export const JUST_SENT_POLL_MS = 250;

/** Quando consultar de novo: rápido com o agente ocupado, devagar com ele pronto. */
export function pollDelayMs(model: ChatModel, hidden: boolean, justSent = false): number {
  if (hidden) return 5000;
  if (justSent) return JUST_SENT_POLL_MS;
  if (model.state !== "ok") return 3000;
  return model.phase === "busy" ? 700 : 2000;
}

/** O agente espera uma resposta que só dá para dar no terminal (permissão, escolha). */
export function needsTerminal(waiting: boolean, screenLooksPrompt: boolean): boolean {
  return waiting || screenLooksPrompt;
}

/** Texto de quando o chat não pode mostrar a conversa. */
export function stateMessage(state: string, agent = ""): string {
  const name = agent && agentLabel(agent)?.label;
  if (name) {
    switch (state) {
      case "sem_arquivo":
        return `Conversa nova do ${name}: ela aparece aqui depois da primeira mensagem.`;
      case "sessao_ambigua":
        return `O ${name} está aberto neste terminal, mas o Studio não conseguiu saber com certeza qual conversa é a dele, e não mostra outra no lugar. Use a tela do terminal.`;
      case "sem_sessao":
        return `Ainda não achei a conversa do ${name} deste terminal. Tentando de novo.`;
      case "erro":
        return `Não consegui ler a conversa do ${name} agora. Tentando de novo.`;
    }
  }
  switch (state) {
    case "sem_sessao":
      return "Este terminal ainda não tem uma conversa gravada para o chat. Ela aparece depois que o Claude começa uma sessão com o Retomar sessões ligado.";
    case "sem_arquivo":
      return "A conversa deste terminal ainda não foi gravada em disco: o Claude só grava depois da primeira mensagem. Escreva algo no Claude deste terminal que ela aparece aqui. Tentando de novo.";
    case "sem_terminal":
      return "Há sessões do Claude abertas sem terminal (em segundo plano ou abertas fora do Studio), e nenhuma está ligada a este terminal. Abra o Claude neste terminal (ou use claude --resume <id>) para o chat acompanhar a conversa daqui.";
    case "sessao_trocada":
      return "Este terminal registrou uma sessão que ainda não tem conversa gravada, e há outra sessão mais nova na mesma pasta sem terminal registrado. Não dá para saber se é a deste terminal. Mande uma mensagem no Claude daqui, ou reabra a conversa com claude --resume, para o chat achar a certa.";
    case "wsl_parada":
      return "A distro do WSL deste terminal não está ligada; o chat espera ela ligar.";
    case "limite":
      return "Há conversas ao vivo demais abertas (limite de 6). Volte outro terminal para Só terminal.";
    case "erro":
      return "Não consegui ler a conversa agora. Tentando de novo.";
    case "":
      return "Carregando a conversa…";
  }
  return "Conversa indisponível.";
}

/** Rótulo curto do item da ferramenta. */
export function toolTitle(b: ChatBlock): string {
  const name = b.tool || "ferramenta";
  return b.brief ? `${name}: ${b.brief}` : name;
}

/** Texto digitado: começa com "/"? O resultado pode abrir uma tela do agente que o chat não mostra. */
export function isSlashCommand(text: string): boolean {
  return /^\/[A-Za-z]/.test(text.trimStart());
}

/** Pausa entre colar e o Enter (a mesma do celular: texto grande leva mais tempo para passar). */
export function chatEnterDelayMs(text: string): number {
  return Math.min(1500, 400 + Math.floor(text.length / 10));
}

/** Resumo do que o agente fez no turno, para o cabeçalho do item recolhido. */
export function toolsSummary(blocks: ChatBlock[] | undefined): string {
  const tools = (blocks ?? []).filter((b) => b.kind === "tool");
  if (tools.length === 0) return "";
  const counts = new Map<string, number>();
  for (const t of tools) counts.set(t.tool || "ferramenta", (counts.get(t.tool || "ferramenta") ?? 0) + 1);
  return [...counts.entries()].map(([n, c]) => (c > 1 ? `${n} ×${c}` : n)).join(", ");
}

/** Mensagens do usuário que podem ser reenviadas (texto de verdade, não "[imagem]"). */
export function resendable(it: ChatItem): boolean {
  return it.kind === "user" && !!it.text && it.text.trim() !== "" && it.text.trim() !== "[imagem]";
}

/** Atalho do chat: alterna Terminal e Chat. O padrão evita as teclas do terminal e do Studio. */
export function chatShortcutDefault(mac: boolean): string {
  return mac ? "meta+shift+k" : "ctrl+shift+k";
}

export interface ComposerKey {
  key: string;
  shiftKey: boolean;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey?: boolean;
  isComposing?: boolean;
}

/** O que o Enter faz no campo do chat: Enter puro envia; Shift/Alt/Ctrl+Enter quebram a linha; durante composição (IME) nada. */
export function composerKeyAction(e: ComposerKey): "send" | "newline" | "none" {
  if (e.key !== "Enter" || e.isComposing) return "none";
  if (e.shiftKey) return "none"; // o próprio textarea quebra a linha
  if (e.altKey || e.ctrlKey || e.metaKey) return "newline"; // o textarea não quebra sozinho: inserimos
  return "send";
}

/** Insere "\n" na seleção; devolve o novo texto e a posição do cursor. */
export function insertNewline(value: string, start: number, end: number): { value: string; cursor: number } {
  const s = Math.max(0, Math.min(start, value.length));
  const e = Math.max(s, Math.min(end, value.length));
  return { value: value.slice(0, s) + "\n" + value.slice(e), cursor: s + 1 };
}

export type ChatWidth = "comfort" | "wide" | "full";
export const CHAT_WIDTH_LABEL: Record<ChatWidth, string> = { comfort: "Confortável", wide: "Larga", full: "Tela cheia" };
export function parseChatWidth(v: string | null | undefined): ChatWidth {
  return v === "comfort" || v === "full" ? v : "wide";
}

export type ChatBubble = "neutral" | "accent" | "amber";
export const CHAT_BUBBLE_LABEL: Record<ChatBubble, string> = { neutral: "Neutro", accent: "Destaque do tema", amber: "Âmbar" };
/** Cor dos balões: o padrão é Neutro (sem azul). */
export function parseChatBubble(v: string | null | undefined): ChatBubble {
  return v === "accent" || v === "amber" ? v : "neutral";
}

export type ChatStyle = "bubbles" | "fluid" | "margin" | "clean";
export const CHAT_STYLE_LABEL: Record<ChatStyle, string> = { bubbles: "Balões", fluid: "Fluido", margin: "Margem", clean: "Limpo" };
/** Estilo do chat: o padrão é Balões (o original). */
export function parseChatStyle(v: string | null | undefined): ChatStyle {
  return v === "fluid" || v === "margin" || v === "clean" ? v : "bubbles";
}

/** Passos do agente no estilo Fluido, depois que ele responde. */
export type ChatSteps = "auto" | "open";
export const CHAT_STEPS_LABEL: Record<ChatSteps, string> = { auto: "Recolher no fim", open: "Sempre abertos" };
export function parseChatSteps(v: string | null | undefined): ChatSteps {
  return v === "open" ? "open" : "auto";
}

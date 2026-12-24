// Menus do agente como botões no celular e a lista do botão "/" (agent_menu.go,
// claude_menu.go, agent_commands.go). Funções puras: tests/agentMenu.test.ts.

export interface AgentMenuOption {
  label: string;
  detail?: string;
  num?: number;
  group?: string;
}

export interface AgentMenu {
  /** "permission" = pedido de permissão do agente */
  kind: "menu" | "permission";
  title: string;
  question?: string;
  context?: string[];
  options: AgentMenuOption[];
  /** opção no cursor */
  selected: number;
  numbered?: boolean;
  more_above?: number;
  more_below?: number;
  hint?: string;
}

export interface AgentMenuEvent {
  ev: "agent_menu";
  pane_id: number;
  menu: AgentMenu | null;
}

export interface MenuPickEvent {
  ev: "menu_pick";
  pane_id: number;
  ok: boolean;
  label?: string;
  error?: string;
}

export interface AgentCommand {
  /** com a barra: "/mcp" */
  name: string;
  desc: string;
  source: "builtin" | "project" | "user";
  hint?: string;
  /** now = vai com Enter na hora; box = vai para a caixa de texto */
  send: "now" | "box";
}

/** Grupos na ordem em que aparecem (título do grupo uma vez, antes da primeira opção dele). */
export function menuRows(menu: AgentMenu): { group?: string; option: AgentMenuOption; index: number }[] {
  let last: string | undefined;
  return menu.options.map((option, index) => {
    const g = option.group && option.group !== last ? option.group : undefined;
    last = option.group;
    return { group: g, option, index };
  });
}

/** Título do cartão: a pergunta, se houver, senão o título do menu. */
export function menuHeading(menu: AgentMenu): { title: string; sub?: string } {
  if (menu.question) return { title: menu.question, sub: menu.title || undefined };
  return { title: menu.title || (menu.kind === "permission" ? "Permissão" : "Escolha uma opção") };
}

/** Chave para saber se o menu mudou (o celular limpa "escolhendo…" quando muda). */
export function menuKey(menu: AgentMenu | null): string {
  if (!menu) return "";
  return JSON.stringify([menu.title, menu.question ?? "", menu.selected, menu.options.map((o) => o.label)]);
}

/** Quanto o cartão espera a resposta do PC antes de liberar os botões (a escolha no Go leva até ~6 s). */
export const MENU_REPLY_MS = 8000;

/** A opção de escrever a própria resposta ("Type something else"): o texto vem do campo do celular. */
export function isWriteOption(o: AgentMenuOption): boolean {
  return /^(?:\[.\]\s*)?type something\b/i.test(o.label);
}

/** Múltipla escolha: "[ ] Rótulo" / "[✔] Rótulo" vira caixa de marcar. checked undefined = não é de marcar. */
export function optionCheck(o: AgentMenuOption): { checked?: boolean; label: string } {
  const m = /^\[(.)\]\s+(.*)$/.exec(o.label);
  return m ? { checked: m[1] !== " ", label: m[2] } : { label: o.label };
}

function norm(s: string): string {
  return s
    .toLowerCase()
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "");
}

/** Filtra a lista do "/": nome primeiro (começa com, depois contém), depois a descrição. */
export function filterCommands(list: AgentCommand[], query: string): AgentCommand[] {
  const q = norm(query.trim().replace(/^\//, ""));
  if (!q) return list;
  const starts: AgentCommand[] = [];
  const inName: AgentCommand[] = [];
  const inDesc: AgentCommand[] = [];
  for (const c of list) {
    const n = norm(c.name.slice(1));
    if (n.startsWith(q)) starts.push(c);
    else if (n.includes(q)) inName.push(c);
    else if (norm(c.desc).includes(q)) inDesc.push(c);
  }
  return [...starts, ...inName, ...inDesc];
}

/** Texto que vai para a caixa de texto: o nome e um espaço para o argumento. */
export function commandDraft(c: AgentCommand): string {
  return `${c.name} `;
}

export const SOURCE_LABEL: Record<AgentCommand["source"], string> = {
  builtin: "Claude Code",
  project: "Projeto",
  user: "Seus",
};

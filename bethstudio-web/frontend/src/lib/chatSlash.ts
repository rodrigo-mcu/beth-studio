// Menu do "/" no campo do chat do PC: o que mostrar enquanto a pessoa digita, o que o Enter faz e quais comandos
// só respondem na tela do terminal. A lista de nomes vem do programa (agent_commands.go). Testado em
// tests/chatSlash.test.ts.
//
// Conferido em 2026-12-30: documentação oficial (code.claude.com/docs/en/commands) e o que as conversas deste
// PC gravaram com o Claude Code 2.1.x (o "dialog dismissed" de /mcp, /config, /permissions, /theme...).
import type { AgentCommand } from "./agentMenu.ts";

/** Abrem uma tela, ou respondem, só no terminal. "bare": só quando vão sem argumento (/model abre a lista; /model sonnet não). */
const TERMINAL: Record<string, "always" | "bare"> = {
  "/mcp": "bare",
  "/model": "bare",
  "/resume": "bare",
  "/context": "always",
  "/usage": "always",
  "/config": "bare",
  "/permissions": "always",
  "/memory": "always",
  "/help": "always",
  "/effort": "bare",
  "/status": "always",
  "/list-agents": "always",
  "/tasks": "always",
  "/skills": "always",
  "/plugin": "bare",
  "/hooks": "always",
  "/theme": "always",
  "/output-style": "bare",
  "/rewind": "always",
  "/diff": "always",
  "/export": "bare",
  "/copy": "always",
  "/add-dir": "always",
  "/btw": "always",
  "/recap": "always",
  "/fast": "bare",
  "/autocompact": "bare",
  "/keybindings": "always",
  "/terminal-setup": "always",
  "/ide": "always",
  "/remote-control": "always",
  "/privacy-settings": "always",
  "/feedback": "always",
  "/login": "always",
  "/logout": "always",
  "/exit": "always",
};

const ALIASES: Record<string, string[]> = {
  "/usage": ["/cost", "/stats"],
  "/clear": ["/new"],
  "/exit": ["/quit"],
  "/rewind": ["/checkpoint", "/undo"],
  "/code-review": ["/review"],
  "/remote-control": ["/rc"],
  "/schedule": ["/routines"],
  "/list-agents": ["/peers"],
  "/tasks": ["/bashes"],
};

/** Sem o resto da frase não fazem nada de útil: ficam no campo, com um espaço, à espera dele. */
const NEEDS_TEXT = new Set(["/add-dir", "/btw", "/goal", "/loop", "/rename"]);

const FIRST = ["/compact", "/clear", "/context", "/usage", "/model", "/rename", "/resume", "/effort"];
/** Texto da lista do chat, quando a do celular diz demais. */
const DESC: Record<string, string> = { "/compact": "Compactar a conversa: resume e libera contexto" };

export interface SlashItem extends AgentCommand {
  aliases: string[];
  /** responde só na tela do terminal */
  terminal: boolean;
  needsText: boolean;
}

export function slashItems(list: AgentCommand[]): SlashItem[] {
  const rank = (n: string) => {
    const i = FIRST.indexOf(n);
    return i < 0 ? FIRST.length : i;
  };
  return list
    .map((c) => {
      const own = c.source === "builtin";
      return {
        ...c,
        desc: (own && DESC[c.name]) || c.desc,
        aliases: own ? (ALIASES[c.name] ?? []) : [],
        terminal: own && !!TERMINAL[c.name],
        needsText: own ? NEEDS_TEXT.has(c.name) : /<[^>]+>/.test(c.hint ?? ""),
      };
    })
    .sort((a, b) => rank(a.name) - rank(b.name)); // sort estável: o resto fica na ordem que veio
}

/** O que está sendo digitado, quando a mensagem é só o começo de um comando ("/", "/com"); null = não é hora da lista. */
export function slashQuery(text: string): string | null {
  return /^\/[\w:.-]*$/.test(text) ? text.slice(1) : null;
}

const norm = (s: string) =>
  s
    .toLowerCase()
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "");

export interface SlashMatch {
  items: SlashItem[];
  /** posição marcada ao abrir; -1 = nenhuma (o que foi digitado não é começo de nome nenhum) */
  start: number;
}

/** Nome ou apelido que começa assim, depois o que contém, depois a descrição. */
export function matchSlash(items: SlashItem[], query: string): SlashMatch {
  const q = norm(query);
  if (!q) return { items, start: items.length ? 0 : -1 };
  const by: SlashItem[][] = [[], [], [], []];
  for (const c of items) {
    const names = [c.name, ...c.aliases].map((n) => norm(n.slice(1)));
    const at = names.includes(q) ? 0 : names.some((n) => n.startsWith(q)) ? 1 : names.some((n) => n.includes(q)) ? 2 : q.length > 2 && norm(c.desc).includes(q) ? 3 : -1;
    if (at >= 0) by[at].push(c);
  }
  const named = by[0].length + by[1].length + by[2].length;
  return { items: by.flat(), start: named ? 0 : -1 };
}

/** O comando da lista que o texto chama ("/cost", "/model sonnet"); null = não é um comando conhecido (um caminho, por exemplo). */
export function slashCommandOf(items: SlashItem[], text: string): SlashItem | null {
  const m = /^(\/[\w:.-]+)(?:[ \t][^\n]*)?$/.exec(text.trim());
  return m ? (items.find((c) => c.name === m[1] || c.aliases.includes(m[1])) ?? null) : null;
}

/** Enter com a lista aberta: manda o que já está completo; senão completa no campo. */
export function enterOnSlash(text: string, picked: SlashItem | null): "send" | "fill" {
  if (!picked) return "send";
  const done = text === picked.name || picked.aliases.includes(text);
  return done && !picked.needsText ? "send" : "fill";
}

/** O que a escolha deixa no campo. */
export function slashFill(c: SlashItem): string {
  return c.needsText || c.hint ? `${c.name} ` : c.name;
}

/** Este envio só mostra o resultado na tela do terminal? */
export function answersInTerminal(c: SlashItem, text: string): boolean {
  if (!c.terminal) return false;
  return TERMINAL[c.name] === "always" || !/\s\S/.test(text.trim());
}

/** Agente ocupado e fila do Studio ligada: o Claude tem a sua própria espera para comandos, então vai direto, se não passar na frente de ninguém. */
export function commandSkipsQueue(o: { command: boolean; waiting: number; asking: boolean }): boolean {
  return o.command && o.waiting === 0 && !o.asking;
}

export const COMPACT_FROM = 50;
export const showCompact = (pct: number | null, kind: string): boolean => !kind && pct !== null && pct >= COMPACT_FROM;

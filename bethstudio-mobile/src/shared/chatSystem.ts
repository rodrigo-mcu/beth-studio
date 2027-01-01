// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/chatSystem.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Turnos de "usuário" que, na verdade, são avisos injetados pelo Claude Code (notificação de tarefa,
// lembretes do sistema, saída de comando local, interrupção). Aparecem no chat como UMA linha discreta,
// nunca como balão "Você". O texto nunca vai a log.
import type { ChatItem } from "./chat";

export interface SystemNote {
  /** a linha que o chat mostra */
  title: string;
  /** o texto original, mostrado em mono ao expandir */
  raw: string;
}

export type UserClass = { kind: "note"; note: SystemNote } | { kind: "text"; text: string };

const START_TAGS = [
  "task-notification",
  "system-reminder",
  "command-name",
  "command-message",
  "command-args",
  "local-command-stdout",
  "local-command-stderr",
  "local-command-caveat",
  "bash-input",
  "bash-stdout",
  "bash-stderr",
  "user-prompt-submit-hook",
  "result",
  "usage",
  "task-id",
  "status",
];
const START_RE = new RegExp(String.raw`^<(?:${START_TAGS.join("|")})[\s>/]`, "i");
const REMINDER_RE = /<system-reminder>[\s\S]*?<\/system-reminder>/gi;

function tag(s: string, name: string): string {
  const m = new RegExp(String.raw`<${name}>([\s\S]*?)</${name}>`, "i").exec(s);
  return m ? m[1]!.replace(/\s+/g, " ").trim() : "";
}

function clip(s: string, n: number): string {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

/** "Agent "X" completed" -> `Agente "X" terminou`. */
export function summaryTitle(summary: string): string {
  const s = summary.trim();
  let m = /^Agent\s+"(.+)"\s+(completed|finished)\b.*$/i.exec(s);
  if (m) return `Agente "${m[1]}" terminou`;
  m = /^Agent\s+"(.+)"\s+(failed|errored)\b.*$/i.exec(s);
  if (m) return `Agente "${m[1]}" falhou`;
  m = /^Agent\s+"(.+)"\s+(was stopped|stopped|killed)\b.*$/i.exec(s);
  if (m) return `Agente "${m[1]}" foi parado`;
  m = /^Background command\s+"(.+)"\s+(completed|finished)\b.*$/i.exec(s);
  if (m) return `Comando em segundo plano "${clip(m[1]!, 60)}" terminou`;
  m = /^Background command\s+"(.+)"\s+(failed)\b.*$/i.exec(s);
  if (m) return `Comando em segundo plano "${clip(m[1]!, 60)}" falhou`;
  return clip(s, 140);
}

function noteTitle(t: string): string {
  if (/^\[Request interrupted by user for tool use/i.test(t)) return "Você interrompeu (ferramenta recusada)";
  if (/^\[Request interrupted/i.test(t)) return "Você interrompeu o agente";
  if (/^Caveat:/i.test(t)) return "Aviso do sistema";
  if (/^<task-notification/i.test(t)) {
    const sum = tag(t, "summary");
    return sum ? summaryTitle(sum) : "Aviso de tarefa em segundo plano";
  }
  if (/^<local-command-std(out|err)/i.test(t)) return "Saída de comando local";
  if (/^<local-command-caveat/i.test(t)) return "Aviso do sistema";
  if (/^<bash-input/i.test(t)) return "Comando no terminal";
  if (/^<bash-std(out|err)/i.test(t)) return "Saída do comando no terminal";
  if (/^<command-(name|message|args)/i.test(t)) {
    const n = tag(t, "command-name");
    return n ? `Comando ${clip(n, 60)}` : "Comando";
  }
  if (/^<user-prompt-submit-hook/i.test(t)) return "Aviso de um hook";
  if (/^<system-reminder/i.test(t)) return "Aviso do sistema";
  return "Aviso do sistema";
}

const cache = new WeakMap<ChatItem, UserClass>();

/** Classifica o texto de um turno de usuário: aviso do sistema ou mensagem de verdade. */
export function classifyUserText(text: string | undefined): UserClass {
  const raw = text ?? "";
  const t = raw.trim();
  if (t === "") return { kind: "text", text: raw };
  if (/^\[Request interrupted/i.test(t) || /^Caveat:/i.test(t) || START_RE.test(t)) {
    return { kind: "note", note: { title: noteTitle(t), raw: t } };
  }
  if (/<system-reminder>/i.test(t)) {
    const rest = t.replace(REMINDER_RE, "").trim();
    if (rest === "") return { kind: "note", note: { title: "Aviso do sistema", raw: t } };
    return { kind: "text", text: rest }; // a mensagem de verdade fica; o lembrete injetado sai
  }
  return { kind: "text", text: raw };
}

/** Igual a classifyUserText para um item, guardado por item (os itens são estáveis entre consultas). */
export function classifyUser(it: ChatItem): UserClass {
  let c = cache.get(it);
  if (!c) {
    c = it.kind === "user" ? classifyUserText(it.text) : { kind: "text", text: it.text ?? "" };
    cache.set(it, c);
  }
  return c;
}

const derived = new WeakMap<ChatItem, ChatItem>();

/** O item com o texto já sem os lembretes injetados (o mesmo objeto quando nada muda, para o memo do React). */
export function displayItem(it: ChatItem): ChatItem {
  if (it.kind !== "user") return it;
  const c = classifyUser(it);
  if (c.kind !== "text" || c.text === (it.text ?? "")) return it;
  let d = derived.get(it);
  if (!d) {
    d = { ...it, text: c.text };
    derived.set(it, d);
  }
  return d;
}

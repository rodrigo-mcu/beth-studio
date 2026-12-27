/**
 * Contas Claude logadas no Studio (Configurações › Provedores de IA,
 * /api/claude-accounts, claude_accounts.go). O token fica no cofre do sistema e
 * nunca chega à página: aqui só apelido, estado do login e o uso.
 * Funções puras (textos e validação); a tela é ClaudeAccountsSettings.tsx.
 */
import type { AiWindow } from "./aiAccounts.ts";

export interface ClaudeUsage {
  status: "allowed" | "allowed_warning" | "exhausted" | string;
  windows: AiWindow[];
  at: number;
}

export interface ClaudeStoredAccount {
  id: string;
  nick: string;
  added_at: number;
  usage?: ClaudeUsage;
  error?: string;
  pending?: boolean;
}

export type LoginState = "starting" | "link" | "code" | "done" | "error" | "canceled";

export interface ClaudeLogin {
  nick: string;
  state: LoginState;
  url?: string;
  error?: string;
  /** Últimas linhas da tela do Claude quando o login dá erro (sem token). */
  tail?: string[];
  id?: string;
  started: number;
  deadline: number;
}

export interface ClaudeAccountsResp {
  now: number;
  accounts: ClaudeStoredAccount[];
  login: ClaudeLogin | null;
  has_claude: boolean;
  vault: string;
  terminal: boolean;
}

/** Apelido: 1 a 40 caracteres visíveis, sem repetir (sem diferença de maiúsculas). */
export function nickError(nick: string, accounts: ClaudeStoredAccount[], except = ""): string | null {
  const n = nick.trim();
  if (!n) return "Dê um apelido à conta (ex.: trabalho, pessoal).";
  if ([...n].length > 40) return "Apelido com no máximo 40 caracteres.";
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(n)) return "Apelido inválido.";
  if (accounts.some((a) => a.id !== except && a.nick.toLowerCase() === n.toLowerCase())) return "Já existe uma conta com esse apelido.";
  return null;
}

/** O código da página de autorização (código#estado), sem espaços. */
export function cleanCode(raw: string): string {
  return raw.replace(/\s+/g, "");
}

export function codeLooksValid(raw: string): boolean {
  return /^[A-Za-z0-9_\-#.~]{8,1000}$/.test(cleanCode(raw));
}

/** Login ainda em andamento (bloqueia um segundo). */
export function loginActive(l: ClaudeLogin | null | undefined): boolean {
  return !!l && (l.state === "starting" || l.state === "link" || l.state === "code");
}

/** Erro de login que dá para tentar de novo com o mesmo apelido. */
export function loginCanRetry(l: ClaudeLogin | null | undefined): boolean {
  return !!l && l.state === "error" && !!l.nick;
}

/** O passo do login em uma frase. */
export function loginStepText(l: ClaudeLogin, now: number): string {
  const left = Math.max(0, l.deadline - now);
  const mins = Math.ceil(left / 60);
  const prazo = left > 0 ? ` Prazo: ${mins} min.` : "";
  switch (l.state) {
    case "starting":
      return "Abrindo o Claude para gerar o link de autorização…";
    case "link":
      return `Abra o link, autorize e cole o código que a página mostrar.${prazo}`;
    case "code":
      return "Código enviado. Esperando o Claude entregar o token…";
    case "done":
      return `Conta "${l.nick}" adicionada. O token ficou no cofre do sistema.`;
    case "canceled":
      return "Login cancelado.";
    default:
      return l.error || "O login não deu certo.";
  }
}

/** "esgotada", "perto do limite" ou "". */
export function statusText(u: ClaudeUsage | undefined): string {
  if (!u) return "";
  if (u.status === "exhausted") return "esgotada";
  if (u.status === "allowed_warning") return "perto do limite";
  return "";
}

/**
 * "Contas de IA" na lateral (opt-in, desligado por padrão): as cotas de todas as
 * contas das ferramentas de agente deste PC (/api/ai-accounts, ai_accounts.go).
 * Aqui ficam só as funções puras: faixas, textos e agrupamento.
 */
import { limitLevel, resetText, ageText } from "./usageLimits.ts";
import type { AgentTool } from "../shared/paneIdentity.ts";

/**
 * As ferramentas com conta aqui. O OpenCode fica fora de AgentTool: lá ele
 * mudaria a detecção do agente e o ícone das abas.
 */
export type AccountTool = AgentTool | "opencode";

export interface AiWindow {
  key: "5h" | "semana" | "mes" | "outro" | string;
  label: string;
  used_pct: number;
  resets_at?: number; // unix s
  idle?: boolean; // janela ainda não começou (0%)
  expired?: boolean; // renovou desde a leitura
}

export interface AiAccount {
  tool: AccountTool;
  id: string;
  profile: string;
  where: string;
  label: string;
  email?: string;
  name?: string;
  plan?: string;
  active?: boolean;
  windows?: AiWindow[];
  at?: number;
  source?: string;
  no_data?: string;
  /** conta Claude ou chave do OpenCode Go guardada no Studio (Configurações › Provedores de IA) */
  stored?: boolean;
  /** leitura do uso em andamento */
  pending?: boolean;
  /** contas guardadas e OpenCode Go: "exhausted" (cota acabou) ou "warning" (perto do limite) */
  status?: "exhausted" | "warning" | string;
  /** perfil detectado sem login nenhum: vai para o rodapé recolhido */
  no_login?: boolean;
  /** a conta guardada no Studio por trás do cartão (Remover apaga o token) */
  stored_id?: string;
  /** perfil detectado que também é uma conta guardada (mesmo e-mail) */
  also_stored?: boolean;
}

/** Perfil detectado que a pessoa tirou da lista (/api/ai-accounts/hidden). */
export interface AiHiddenProfile {
  id: string;
  tool: AccountTool;
  label: string;
  where?: string;
  email?: string;
  at: number;
}

export interface AiAccountsResp {
  now: number;
  accounts: AiAccount[];
}

export type Level = "ok" | "warn" | "err" | "none";

export const AI_TOOL_NAME: Record<AccountTool, string> = { claude: "Claude", codex: "Codex", cursor: "Cursor", grok: "Grok", gemini: "Gemini", opencode: "OpenCode" };
const TOOL_ORDER: AccountTool[] = ["claude", "codex", "cursor", "grok", "gemini", "opencode"];

/** A janela de 5 h, a semanal (ou a primeira longa que a ferramenta expõe) e a do mês, se houver. */
export function mainWindows(a: AiAccount): { short?: AiWindow; week?: AiWindow; month?: AiWindow } {
  const ws = a.windows ?? [];
  return { short: ws.find((w) => w.key === "5h"), week: ws.find((w) => w.key === "semana") ?? ws.find((w) => w.key !== "5h" && w.key !== "mes"), month: ws.find((w) => w.key === "mes") };
}

/** Percentual mostrado; null = sem leitura válida (renovou e ainda não leu de novo). */
export function windowPct(w: AiWindow | undefined): number | null {
  if (!w || w.expired) return null;
  if (w.idle) return 0;
  return Math.max(0, Math.min(100, Math.round(w.used_pct)));
}

/** Mesmas faixas do Medidor de limites: atenção a partir de 70%, urgente de 90%. */
export function windowLevel(w: AiWindow | undefined): Level {
  const p = windowPct(w);
  return p === null ? "none" : limitLevel(p);
}

/** A pior janela da conta (o indicador da lateral recolhida). */
export function accountPeak(a: AiAccount): { pct: number | null; level: Level } {
  let best: number | null = null;
  for (const w of a.windows ?? []) {
    const p = windowPct(w);
    if (p !== null && (best === null || p > best)) best = p;
  }
  return { pct: best, level: best === null ? "none" : limitLevel(best) };
}

export function pctText(w: AiWindow | undefined): string {
  const p = windowPct(w);
  return p === null ? "—" : `${p}%`;
}

const WEEKDAY = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];

/** "hoje 17:00", "amanhã 05:00", "qui 05:00", "17/12 05:00" (hora local). */
export function resetClock(resetsAt: number, now: number): string {
  if (!resetsAt) return "";
  const d = new Date(resetsAt * 1000);
  const n = new Date(now * 1000);
  const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(d) - day(n)) / 86400000);
  if (diff === 0) return `hoje ${hm}`;
  if (diff === 1) return `amanhã ${hm}`;
  if (diff > 1 && diff < 7) return `${WEEKDAY[d.getDay()]} ${hm}`;
  return `${String(d.getDate()).padStart(2, "0")}/${String(d.getMonth() + 1).padStart(2, "0")} ${hm}`;
}

/** "renova em 2h14 (hoje 17:00)"; para janela parada ou renovada, o motivo. */
export function windowRenew(w: AiWindow | undefined, now: number): string {
  if (!w) return "a ferramenta não informa";
  if (w.expired) return "renovou; aguardando leitura nova";
  if (w.idle) return "ainda não começou";
  if (!w.resets_at) return "";
  const rel = resetText(w.resets_at, now);
  const clock = resetClock(w.resets_at, now);
  return clock ? `${rel} (${clock})` : rel;
}

export function profileText(a: AiAccount): string {
  if (a.stored && a.tool === "opencode") return `chave guardada no Studio${a.also_stored ? ` · a mesma do OpenCode (${a.where})` : ""}`;
  if (a.stored) return "conta guardada no Studio";
  const base = a.profile === "padrão" ? `perfil padrão, ${a.where}` : `perfil ${a.profile}, ${a.where}`;
  return a.also_stored ? `${base} · também guardada no Studio` : base;
}

/** O que "Remover da lista" faz no cartão: ocultar o perfil e/ou apagar a conta guardada. */
export function removeActions(a: AiAccount): { hide: boolean; removeStored: boolean } {
  return { hide: !a.stored, removeStored: !!a.stored_id };
}

/** A chamada que apaga do cofre a conta (Claude) ou a chave (OpenCode Go) do cartão. */
export function removeStoredCall(a: AiAccount): { path: string; body: Record<string, string> } {
  if (a.tool === "opencode") return { path: "/api/ai-accounts/opencode/remove", body: {} };
  return { path: "/api/claude-accounts/remove", body: { id: a.stored_id ?? "" } };
}

function fold(s: string): string {
  return s.toLowerCase().normalize("NFD").replace(/[\u0300-\u036f]/g, "");
}

/** Busca sem acento nem maiúsculas; busca vazia aceita tudo. */
export function textMatches(hay: string, q: string): boolean {
  return fold(hay).includes(fold(q.trim()));
}

/** A conta bate com a busca de Provedores de IA. */
export function accountMatches(a: AiAccount, q: string): boolean {
  const go = a.tool === "opencode" ? "OpenCode Go" : "";
  return textMatches([AI_TOOL_NAME[a.tool] ?? a.tool, go, a.label, a.email, a.name, a.plan, profileText(a)].filter(Boolean).join(" "), q);
}

/**
 * O campo da chave no cartão do OpenCode Go: "connect" sem conta, "retry" quando
 * a conta não tem leitura nenhuma (chave vencida, sem assinatura), "ok" fechado.
 */
export function goKeyMode(a: AiAccount | undefined): "connect" | "retry" | "ok" {
  if (!a) return "connect";
  return !a.windows?.length && !a.pending ? "retry" : "ok";
}

/** Separa os perfis sem login (rodapé recolhido) das contas que aparecem. */
export function splitNoLogin(accounts: AiAccount[]): { shown: AiAccount[]; noLogin: AiAccount[] } {
  const shown: AiAccount[] = [];
  const noLogin: AiAccount[] = [];
  for (const a of accounts) (a.no_login && !a.stored && !a.also_stored ? noLogin : shown).push(a);
  return { shown, noLogin };
}

/** "perfil claude-muse, WSL Debian" (ou o e-mail) para a lista de ocultos. */
export function hiddenText(h: AiHiddenProfile): string {
  const who = h.email ? `${h.email} (${h.label})` : h.label;
  return `${AI_TOOL_NAME[h.tool] ?? h.tool}: ${who}${h.where ? `, ${h.where}` : ""}`;
}

/** Dica do hover: e-mail, perfil, plano, cada limite com a renovação, idade do dado. */
export function accountTitle(a: AiAccount, now: number): string {
  const lines = [`${AI_TOOL_NAME[a.tool] ?? a.tool}: ${a.email || a.label}`, `${profileText(a)[0].toUpperCase()}${profileText(a).slice(1)}`];
  if (a.name) lines.push(`Nome: ${a.name}`);
  if (a.plan) lines.push(`Plano: ${a.plan}`);
  if (a.active) lines.push("Conta em uso pelo comando sem perfil");
  if (a.status === "exhausted") lines.push("Cota esgotada");
  else if (a.status === "warning") lines.push("Perto do limite");
  if (a.no_data && !(a.windows && a.windows.length)) {
    lines.push(`Sem dados: ${a.no_data}`);
  } else {
    for (const w of a.windows ?? []) lines.push(`${w.label}: ${pctText(w)}, ${windowRenew(w, now)}`.replace(/, $/, ""));
    if (a.at) lines.push(`Atualizado ${ageText(a.at, now)}${a.source ? `, ${a.source}` : ""}`);
    if (a.no_data) lines.push(`Última tentativa: ${a.no_data}`);
  }
  return lines.join("\n");
}

export interface AiGroup {
  tool: AccountTool;
  name: string;
  accounts: AiAccount[];
}

/** Alguma conta com leitura em andamento (a página relê em seguida). */
export function anyPending(accounts: AiAccount[]): boolean {
  return accounts.some((a) => a.pending);
}

/** Agrupa por ferramenta, na ordem Claude, Codex, Cursor, Grok, Gemini, OpenCode; a conta em uso primeiro. */
export function groupByTool(accounts: AiAccount[]): AiGroup[] {
  const out: AiGroup[] = [];
  for (const tool of TOOL_ORDER) {
    const list = accounts.filter((a) => a.tool === tool);
    if (!list.length) continue;
    list.sort((x, y) => Number(!!y.active) - Number(!!x.active));
    out.push({ tool, name: AI_TOOL_NAME[tool], accounts: list });
  }
  return out;
}

/** Ordem em Provedores de IA: com consumo, OpenCode Go (onde se cola a chave) e, no fim, quem não informa. */
export function subscriptionOrder(accounts: AiAccount[]): AiAccount[] {
  const rank = (a: AiAccount) => (a.windows?.length || a.pending ? 0 : a.tool === "opencode" ? 1 : 2);
  return groupByTool(accounts)
    .flatMap((g) => g.accounts)
    .sort((x, y) => rank(x) - rank(y));
}

/** Evento da página: uma conta entrou, saiu ou mudou (components/AiAccounts.tsx). */
export const AI_ACCOUNTS_CHANGED = "bethstudio:aiaccounts-changed";

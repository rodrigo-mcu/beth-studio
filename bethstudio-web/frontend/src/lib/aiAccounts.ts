/**
 * "Contas de IA" na lateral (opt-in, desligado por padrão): as cotas de todas as
 * contas das ferramentas de agente deste PC (/api/ai-accounts, ai_accounts.go).
 * Aqui ficam só as funções puras: faixas, textos e agrupamento.
 */
import { limitLevel, resetText, ageText } from "./usageLimits.ts";
import type { AgentTool } from "../shared/paneIdentity.ts";

export interface AiWindow {
  key: "5h" | "semana" | "outro" | string;
  label: string;
  used_pct: number;
  resets_at?: number; // unix s
  idle?: boolean; // janela ainda não começou (0%)
  expired?: boolean; // renovou desde a leitura
}

export interface AiAccount {
  tool: AgentTool;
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
  /** conta Claude logada no Studio (Configurações › Contas de IA) */
  stored?: boolean;
  /** leitura do uso em andamento */
  pending?: boolean;
  /** contas guardadas: "exhausted" (cota acabou) ou "warning" (perto do limite) */
  status?: "exhausted" | "warning" | string;
}

export interface AiAccountsResp {
  now: number;
  accounts: AiAccount[];
}

export type Level = "ok" | "warn" | "err" | "none";

export const AI_TOOL_NAME: Record<AgentTool, string> = { claude: "Claude", codex: "Codex", cursor: "Cursor", grok: "Grok", gemini: "Gemini" };
const TOOL_ORDER: AgentTool[] = ["claude", "codex", "cursor", "grok", "gemini"];

/** A janela de 5 h e a semanal (ou as duas primeiras que a ferramenta expõe). */
export function mainWindows(a: AiAccount): { short?: AiWindow; week?: AiWindow } {
  const ws = a.windows ?? [];
  return { short: ws.find((w) => w.key === "5h"), week: ws.find((w) => w.key === "semana") ?? ws.find((w) => w.key !== "5h") };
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
  if (a.stored) return "conta guardada no Studio";
  return a.profile === "padrão" ? `perfil padrão, ${a.where}` : `perfil ${a.profile}, ${a.where}`;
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
  tool: AgentTool;
  name: string;
  accounts: AiAccount[];
}

/** Alguma conta com leitura em andamento (a página relê em seguida). */
export function anyPending(accounts: AiAccount[]): boolean {
  return accounts.some((a) => a.pending);
}

/** Agrupa por ferramenta, na ordem Claude, Codex, Cursor, Grok, Gemini; a conta em uso primeiro. */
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

// "Retomar sessões do Claude" depois que o host reinicia (agent_resume.go).
// Testado em tests/agentResume.test.ts.

import type { Connection } from "./connection";

/** Terminal recriado que tinha uma sessão do Claude. */
export interface ResumeOffer {
  /** id novo do terminal */
  pane_id: number;
  old_pane: number;
  title?: string;
  cwd?: string;
  agent: string;
  session_id: string;
  /** a pessoa tinha saído do Claude antes do reinício */
  ended?: boolean;
  /** histórico acima do limite (MB): não entra em "Retomar todas" */
  history_mb?: number;
  /** sem conversa gravada: não dá para retomar */
  no_history?: boolean;
  /** por que ficou na faixa: encerrada, grande, sem_conversa, incerta */
  reason?: string;
}

/** Fica de fora de "Retomar todas" (histórico grande, sem conversa gravada ou incerta). */
export function offerLeftOut(o: ResumeOffer): boolean {
  return !!o.no_history || (o.history_mb ?? 0) > 0 || o.reason === "incerta";
}

/** O motivo, para a lista da faixa (null = nenhum a mostrar). */
export function offerReasonText(o: ResumeOffer): string | null {
  if (o.no_history) return "sem conversa gravada: não dá para retomar";
  if ((o.history_mb ?? 0) > 0) return `histórico de ${o.history_mb} MB: não é retomada sozinha (retomar lê tudo na memória)`;
  if (o.reason === "incerta") return "o Studio fechou enquanto digitava o comando: confira o terminal antes";
  if (o.reason === "grupo") return "está num grupo: espera “Abrir grupo” (ou retome aqui)";
  if (o.ended || o.reason === "encerrada") return "você tinha saído do Claude";
  return null;
}

export interface AgentResumeEvent {
  ev: "agent_resume";
  offers: ResumeOffer[];
}

export type ResumeMode = "ask" | "auto" | "off";

export interface AgentResumeSettings {
  mode: ResumeMode;
  command: string;
  /** o WSL caiu com o host no ar: reabrir sozinho os terminais WSL (senão pergunta) */
  wsl_auto?: boolean;
  /** acima disso (MB) o .jsonl da sessão do Claude deixa o indicador amarelo e oferece o handoff */
  big_session_mb?: number;
  /** ao retomar, aceitar copiar a conversa para a conta logada (tela de troca de conta do Claude) */
  account_copy?: boolean;
  /** na tela "Continue this session as…" do Claude, continuar e não perguntar mais (account_move.go) */
  account_keep?: boolean;
}

export interface AgentResumeView {
  settings: AgentResumeSettings;
  offers: ResumeOffer[];
  tool: string;
  default_command: string;
  /** Fixo no servidor: acima disso a sessão não é retomada sozinha. */
  resume_big_mb?: number;
  distros: string[];
}

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many);

/** Texto da faixa (null = nada a oferecer). */
export function resumeBannerText(offers: ResumeOffer[]): string | null {
  if (offers.length === 0) return null;
  const open = offers.filter((o) => !o.ended).length;
  const n = offers.length;
  const head = `${n} ${plural(n, "terminal tinha", "terminais tinham")} uma sessão do Claude antes do reinício`;
  const left = offers.filter(offerLeftOut).length;
  if (left === n) return `${head}; ${plural(n, "ficou", "ficaram")} de fora da retomada (o motivo está em Escolher).`;
  const tail = left > 0 ? ` ${left} ${plural(left, "fica", "ficam")} de fora de "Retomar todas" (o motivo está em Escolher).` : "";
  if (open === n) return `${head}. Retomar?${tail}`;
  if (open === 0) return `${head} (já ${plural(n, "encerrada", "encerradas")}). Retomar?${tail}`;
  return `${head} (${open} ${plural(open, "aberta", "abertas")}). Retomar?${tail}`;
}

/** O comando que vai ser digitado, para mostrar na faixa. */
export function resumeCommandPreview(tmpl: string, sessionId: string): string {
  return (tmpl.trim() || "claude --resume {id}").split("{id}").join(sessionId);
}

/** `force`: retomar mesmo com o histórico acima do limite (só por terminal). */
export async function runResume(conn: Connection, paneIds: number[] | "all", force = false): Promise<void> {
  const r = await conn.api<{ ok: boolean; error?: string }>(
    "/api/agent-resume/run",
    paneIds === "all" ? { all: true } : force ? { pane_ids: paneIds, force: true } : { pane_ids: paneIds },
  );
  if (!r.ok) throw new Error(r.error || "Não consegui retomar.");
}

export async function dismissResume(conn: Connection, paneIds: number[] | "all"): Promise<void> {
  await conn.api("/api/agent-resume/dismiss", paneIds === "all" ? { all: true } : { pane_ids: paneIds });
}

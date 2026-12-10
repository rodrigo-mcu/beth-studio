// "Reiniciar com pausa combinada" (pausa.go): tipos e funções puras da janela,
// testadas em tests/pausa.test.ts.

import { agentChatPhase, type AgentChatPhase } from "./agents.ts";
import { agentHookFor } from "./agentPhase.ts";
import type { PaneInfo } from "./types.ts";

export type PausaStage = "" | "aguardando" | "confirmar" | "reiniciando" | "retomando" | "concluida" | "cancelada";

export interface PausaAgent {
  pane: number;
  new_pane?: number;
  label: string;
  phase: string;
  side?: string;
  cwd?: string;
  session_id?: string;
  notified: boolean;
  status: string;
  reply?: string;
  handoff?: string;
  hist?: string;
  hist_ok?: boolean;
  hist_now?: number;
  resume?: string;
  continue?: string;
}

export interface PausaView {
  id: string;
  stage: PausaStage;
  started_at: number;
  deadline: number;
  minutes: number;
  agents: PausaAgent[];
  recipe_copy?: string;
  recipe_panes?: number;
  recipe_missing?: number[];
  recipe_none?: boolean;
  recipe_ok?: boolean;
  pending_new?: string[];
  applied?: string[];
  host_fell?: boolean;
  note?: string;
  error?: string;
  blockers: number;
  ponte_on: boolean;
  resume_mode: string;
  supervised: boolean;
  remaining_sec: number;
}

export interface PausaPane {
  pane: number;
  phase: AgentChatPhase;
  label: string;
  cwd: string;
}

/** Etapas em que a pausa ainda está andando (a janela não some sozinha). */
export function pausaActive(stage: PausaStage | undefined): boolean {
  return stage === "aguardando" || stage === "confirmar" || stage === "reiniciando" || stage === "retomando";
}

/** Os terminais com agente e a fase de cada um, como na lista lateral. */
export function pausaPanes(
  panes: PaneInfo[],
  waiting: (pane: number) => boolean,
  screen: (pane: number) => string | undefined,
  label: (p: PaneInfo) => string,
): PausaPane[] {
  const out: PausaPane[] = [];
  for (const p of panes) {
    const phase = agentChatPhase({ title: p.title, screen: screen(p.pane_id), agentName: p.agent_name, agentFlag: p.agent, waiting: waiting(p.pane_id), hook: agentHookFor(p.pane_id) });
    if (phase === "none") continue;
    out.push({ pane: p.pane_id, phase, label: label(p), cwd: p.cwd });
  }
  return out.sort((a, b) => a.pane - b.pane);
}

export type Tone = "ok" | "warn" | "err" | "muted";

/** Texto e cor da situação de um agente na espera. */
export function statusText(a: PausaAgent): { text: string; tone: Tone } {
  switch (a.status) {
    case "pronto":
      return { text: "pronto", tone: "ok" };
    case "pronto_arquivo":
      return { text: "pronto (gravou o handoff)", tone: "ok" };
    case "terminando":
      return { text: "terminando…", tone: "warn" };
    case "sem_resposta":
      return { text: "sem resposta", tone: "err" };
    case "sem_ponte":
      return { text: "sem resposta (fora da ponte)", tone: "err" };
    case "pulado":
      return { text: "continuar sem esse", tone: "muted" };
    case "parado":
      return { text: a.phase === "waiting" ? "aguardando você: só será retomado" : "parado: só será retomado", tone: "muted" };
  }
  return { text: a.status, tone: "muted" };
}

/** Conversa gravada (etapa salvar): vermelho bloqueia até decidir. */
export function histText(a: PausaAgent): { text: string; tone: Tone; red: boolean } | null {
  switch (a.hist) {
    case "ok":
      return { text: "conversa gravada", tone: "ok", red: false };
    case "sem_arquivo":
      return { text: "a conversa não está sendo gravada (sem o arquivo da sessão)", tone: "err", red: !a.hist_ok };
    case "nao_cresceu":
      return { text: "o arquivo da conversa não mudou desde o pedido", tone: "err", red: !a.hist_ok };
    case "grande":
      return { text: "histórico grande: não será retomada sozinha (fica na faixa)", tone: "warn", red: false };
    case "sem_sessao":
      return { text: "sem sessão conhecida: volta só o terminal", tone: "warn", red: false };
  }
  return null;
}

/** Retomada e "continue" de cada agente. */
export function resumeText(a: PausaAgent): string | null {
  const r: Record<string, string> = {
    retomando: "retomando…",
    retomado: "retomado",
    encerrada: "sessão já encerrada: na faixa Retomar",
    grande: "histórico grande: na faixa Retomar",
    nao_voltou: "não voltou na restauração",
    sem_conversa: "sem conversa gravada: não retomada (na faixa Retomar)",
    ocupado: "o terminal já tinha um agente: nada foi digitado",
    incerta: "o Studio fechou enquanto digitava: confira o terminal (na faixa Retomar)",
    falhou: "falhou ao retomar",
    sem_sessao: "volta só o terminal",
  };
  const c: Record<string, string> = {
    esperando: "esperando voltar à ponte para mandar continuar",
    enviado: "mandado continuar",
    nao_voltou: "não voltou à ponte: diga a ele para ler o handoff",
  };
  const parts = [a.resume ? r[a.resume] ?? a.resume : "", a.continue ? c[a.continue] ?? a.continue : ""].filter(Boolean);
  return parts.length ? parts.join(" · ") : null;
}

/** Quantos estão em cada grupo da espera. */
export function waitCounts(agents: PausaAgent[]): { pronto: number; terminando: number; semResposta: number; parados: number } {
  let pronto = 0,
    terminando = 0,
    semResposta = 0,
    parados = 0;
  for (const a of agents) {
    if (a.status === "pronto" || a.status === "pronto_arquivo") pronto++;
    else if (a.status === "terminando") terminando++;
    else if (a.status === "sem_resposta" || a.status === "sem_ponte") semResposta++;
    else parados++;
  }
  return { pronto, terminando, semResposta, parados };
}

/** "4:05" */
export function clock(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

export const PAUSA_MINUTES = [2, 5, 10, 15, 30];
const MIN_KEY = "bt.pausa.minutes";

export function loadPausaMinutes(): number {
  try {
    const n = Number(localStorage.getItem(MIN_KEY));
    return PAUSA_MINUTES.includes(n) ? n : 5;
  } catch {
    return 5;
  }
}

export function savePausaMinutes(n: number) {
  try {
    localStorage.setItem(MIN_KEY, String(n));
  } catch {
    /* sem armazenamento: vale o padrão */
  }
}

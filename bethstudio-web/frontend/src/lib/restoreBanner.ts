// Faixa de progresso da restauracao dos terminais depois de uma queda do host
// (restore.go). Testado em tests/restoreBanner.test.ts.

import type { Connection } from "./connection";

export interface RestoreFailure {
  pane_id: number;
  title?: string;
  reason: string;
}

/** Terminal WSL que nao abriu porque a pasta dele nao existe (o WSL ainda nao montou o disco). */
export interface RestorePendingItem {
  pane_id: number;
  title?: string;
  distro: string;
  cwd: string;
  /** "Guardar": o Studio para de tentar sozinho */
  keep?: boolean;
  /** nao abriu porque a distro nao subiu (nao por falta de pasta) */
  wsl_down?: boolean;
}

export interface RestoreEvent {
  ev: "restore";
  stage: "start" | "wsl" | "wsl_down" | "dirs" | "ask_init" | "ask_reopen" | "ask_saved" | "init" | "init_timeout" | "spawn" | "done" | "finished";
  total: number;
  done: number;
  distro?: string;
  message?: string;
  /** estagio ask_init: as pastas que faltam */
  missing?: string[];
  failed?: RestoreFailure[];
  pending?: RestorePendingItem[];
  warnings?: string[];
  /** ask_reopen: o WSL estava quase sem memória antes de cair */
  low_mem?: boolean;
  /** init e init_timeout: o terminal do init */
  pane?: number;
  /** init_timeout: o tempo máximo do init; wsl_down: quanto se esperou a distro subir (em segundos) */
  timeout_sec?: number;
  /** finished: distros cujos terminais abriram sem esperar o init (passou do tempo) */
  no_init?: { distro: string; timeout_sec: number }[];
}

export interface RestoreBannerInfo {
  text: string;
  /** progresso em andamento (mostra o giro) */
  busy: boolean;
  /** detalhes (falhas, avisos) para o resumo final */
  details: string[];
  /** pergunta aberta: "executar o init do WSL?" (so' presente enquanto ha pergunta) */
  ask?: { distro: string; missing: string[] };
  /** init em andamento: "continuar assim mesmo" */
  init?: { distro: string };
  /** a distro não subiu no prazo: "Tentar de novo", "Desistir" */
  wslDown?: { distro: string };
  /** o init passou do tempo: "Esperar mais", "Abrir os terminais assim mesmo", "Ver o terminal do init" */
  initTimeout?: { distro: string; pane?: number };
  /** terminais aguardando a pasta (so' presente quando ha algum) */
  pending?: RestorePendingItem[];
  /** o WSL caiu com o host no ar: "reabrir os terminais WSL?" */
  reopen?: { distro: string; count: number };
  /** lista de terminais de antes guardada (o host novo já estava em uso): "restaurar?" */
  saved?: { count: number };
  /** etapas da restauração e a atual (para a pessoa ver que está andando) */
  steps?: { labels: string[]; current: number };
}

/** As etapas que a faixa mostra, na ordem. */
export const RESTORE_STEPS = ["Ligar o WSL", "Conferir as pastas", "Montar o disco (init)", "Recriar os terminais", "Retomar as sessões"];

/** Em que etapa a restauração está (-1 = nenhuma). */
export function restoreStep(stage: RestoreEvent["stage"]): number {
  switch (stage) {
    case "start":
    case "wsl":
    case "wsl_down":
      return 0;
    case "dirs":
      return 1;
    case "ask_init":
    case "init":
    case "init_timeout":
      return 2;
    case "spawn":
      return 3;
    case "done":
      return 4;
  }
  return -1;
}

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many);

/** "5 min" (minutos inteiros) ou "90 s". */
export function initLimitText(sec: number): string {
  return sec > 0 && sec % 60 === 0 ? `${sec / 60} min` : `${sec} s`;
}

/** O que mostrar (null = nada). `now` e `finishedAt` deixam o resumo sumir sozinho. */
export function restoreBanner(r: RestoreEvent | null, now = Date.now(), finishedAt = 0): RestoreBannerInfo | null {
  if (!r) return null;
  if (r.stage === "ask_reopen") {
    const distro = r.distro ?? "";
    const n = r.total;
    return {
      text:
        `O WSL ${distro} caiu e ${n} ${plural(n, "terminal WSL fechou", "terminais WSL fecharam")}. ` +
        (r.low_mem && r.message ? `${r.message} Talvez valha aumentar a memória do WSL (Configurações → Terminais). ` : "") +
        "Reabrir nas mesmas pastas e retomar as sessões dos agentes?",
      busy: false,
      details: [],
      reopen: { distro, count: n },
    };
  }
  if (r.stage === "ask_saved") {
    const n = r.total;
    return {
      text:
        `Ficou guardada a lista de ${n} ${plural(n, "terminal", "terminais")} que ${plural(n, "estava aberto", "estavam abertos")} antes ` +
        "(o PC reiniciou ou o Beth Studio fechou com eles abertos). Recriar nas mesmas pastas e oferecer retomar as sessões dos agentes?",
      busy: false,
      details: [],
      saved: { count: n },
    };
  }
  if (r.stage === "ask_init") {
    const distro = r.distro ?? "";
    const missing = r.missing ?? [];
    const what =
      missing.length === 0
        ? `Há pastas que não existem no WSL ${distro}.`
        : missing.length === 1
          ? `A pasta ${missing[0]} não existe no WSL ${distro}.`
          : `A pasta ${missing[0]} (e mais ${missing.length - 1}) não existe no WSL ${distro}.`;
    return { text: `${what} Executar o script de inicialização?`, busy: false, details: [], ask: { distro, missing }, steps: { labels: RESTORE_STEPS, current: 2 } };
  }
  if (r.stage === "init") {
    const distro = r.distro ?? "";
    return { text: r.message || `Executando o init do WSL (${distro})…`, busy: true, details: [], init: { distro }, steps: { labels: RESTORE_STEPS, current: 2 } };
  }
  if (r.stage === "wsl_down") {
    const distro = r.distro ?? "";
    return {
      text: `O WSL (${distro}) não subiu em ${initLimitText(r.timeout_sec ?? 0)}. Os terminais WSL dele continuam guardados e não abriram.`,
      busy: false,
      details: [],
      wslDown: { distro },
      steps: { labels: RESTORE_STEPS, current: 0 },
    };
  }
  if (r.stage === "init_timeout") {
    const distro = r.distro ?? "";
    const out: RestoreBannerInfo = {
      text: `O init do WSL (${distro}) não terminou em ${initLimitText(r.timeout_sec ?? 0)}. Os terminais dele ainda não abriram.`,
      busy: false,
      details: [],
      initTimeout: { distro },
      steps: { labels: RESTORE_STEPS, current: 2 },
    };
    if (r.pane) out.initTimeout!.pane = r.pane;
    return out;
  }
  if (r.stage !== "finished") {
    const steps = { labels: RESTORE_STEPS, current: restoreStep(r.stage) };
    if ((r.stage === "wsl" || r.stage === "dirs") && r.distro) return { text: r.message || `Aguardando o WSL (${r.distro})…`, busy: true, details: [], steps };
    if (r.total > 0) return { text: `Recriando os terminais (${Math.min(r.done, r.total)} de ${r.total})…`, busy: true, details: [], steps };
    return { text: r.message || "Restaurando terminais…", busy: true, details: [], steps };
  }
  const failed = r.failed ?? [];
  const pending = r.pending ?? [];
  const warnings = r.warnings ?? [];
  const noInit = r.no_init ?? [];
  if (failed.length === 0 && pending.length === 0 && warnings.length === 0 && noInit.length === 0) {
    // tudo certo: um aviso curto que some em 8 s
    if (finishedAt && now - finishedAt > 8000) return null;
    return { text: `${r.done} ${r.done === 1 ? "terminal restaurado" : "terminais restaurados"}.`, busy: false, details: [] };
  }
  // abriu sem esperar o init: uma frase só, para não parecer que falhou
  const parts = noInit.length
    ? [
        `${r.done} de ${r.total} ${plural(r.total, "terminal restaurado", "terminais restaurados")}, sem esperar o init do WSL ` +
          noInit.map((n) => `${n.distro} (não terminou em ${initLimitText(n.timeout_sec)})`).join(" e "),
      ]
    : [`${r.done} de ${r.total} restaurados`];
  if (failed.length) parts.push(`${failed.length} não ${plural(failed.length, "voltou", "voltaram")}`);
  const waitingWSL = pending.filter((p) => p.wsl_down).length;
  if (waitingWSL) parts.push(`${waitingWSL} aguardando o WSL`);
  if (pending.length - waitingWSL) parts.push(`${pending.length - waitingWSL} aguardando a pasta`);
  const details = [...failed.map((f) => `${f.title || `Terminal ${f.pane_id}`}: ${f.reason}`), ...warnings];
  const out: RestoreBannerInfo = { text: parts.join(", ") + ".", busy: false, details };
  if (pending.length) out.pending = pending;
  return out;
}

export type InitAnswer = "run" | "skip" | "continue" | "wait" | "retry_wsl" | "giveup_wsl" | "reopen" | "discard" | "restore_saved" | "discard_saved";
export type PendingAction = "retry" | "default" | "keep" | "discard";

/** Responde a pergunta do init ("run" / "skip"), manda seguir sem esperar o init ("continue") ou pede mais tempo para ele ("wait"). */
export async function answerRestoreInit(conn: Connection, distro: string, action: InitAnswer): Promise<void> {
  await conn.api("/api/restore/answer", { distro, action });
}

/** Acao do usuario sobre um terminal que aguarda a pasta; `opened` diz se ele abriu agora. */
export async function actOnPending(conn: Connection, paneId: number, action: PendingAction): Promise<{ opened: boolean }> {
  const r = await conn.api<{ ok: boolean; opened?: boolean }>("/api/restore/pending", { pane_id: paneId, action });
  return { opened: !!r.opened };
}

/** Celular: o aviso da queda do WSL (null = não há pergunta aberta). */
export function wslDownPhoneText(r: RestoreEvent | null): string | null {
  if (!r || r.stage !== "ask_reopen") return null;
  const n = r.total;
  return `O WSL ${r.distro ?? ""} caiu no PC: ${n} ${plural(n, "terminal fechou", "terminais fecharam")}. Reabrir nas mesmas pastas e retomar as sessões?`;
}

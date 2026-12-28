// "Continuar agentes parados pelo limite" (limit_continue.go). Testado em tests/limitStopped.test.ts.

import type { Connection } from "./connection";

export interface LimitPane {
  pane: number;
  name: string;
  /** o menu de limite está aberto */
  menu: boolean;
  /** pede confirmação da troca de conta */
  account?: boolean;
  /** não está parado pelo limite */
  none?: boolean;
  /** por que fica de fora (ausente = será continuado) */
  why?: string;
}

export type LimitState = "espera" | "fazendo" | "ok" | "fora";

export interface LimitItem {
  pane: number;
  name: string;
  state: LimitState;
  why?: string;
}

export interface LimitRun {
  running: boolean;
  items: LimitItem[];
}

export interface LimitList {
  auto_close: boolean;
  panes: LimitPane[];
  run: LimitRun;
}

type Api = Pick<Connection, "api">;

export const LIMIT_OLD_STUDIO = "Esta função precisa do Beth Studio mais novo. Reinicie o Studio pela bandeja para usar a versão instalada.";

/** 404/405 = o programa em execução ainda não tem a rota. */
export function limitError(e: unknown): string {
  const status = (e as { status?: number } | null)?.status;
  if (status === 404 || status === 405) return LIMIT_OLD_STUDIO;
  return e instanceof Error ? e.message : String(e);
}

export const fetchLimit = (conn: Api) => conn.api<LimitList>("/api/limite-parados");
export const fetchLimitRun = (conn: Api) => conn.api<LimitRun>("/api/limite-parados/run");
export const startLimitRun = (conn: Api, panes: number[]) => conn.api<LimitRun>("/api/limite-parados/run", { panes });

const autoOf = (r: { auto_close?: unknown }) => {
  if (typeof r.auto_close !== "boolean") throw new Error(LIMIT_OLD_STUDIO);
  return r.auto_close;
};
export const fetchLimitAuto = async (conn: Api) => autoOf(await conn.api("/api/limite-parados/settings"));
export const saveLimitAuto = async (conn: Api, on: boolean) => autoOf(await conn.api("/api/limite-parados/settings", { auto_close: on }));

/** Quem será continuado, quem fica de fora com motivo, e quantos não têm nada a ver com o limite. */
export function splitLimit(panes: LimitPane[]): { ready: LimitPane[]; out: LimitPane[]; none: number } {
  return {
    ready: panes.filter((p) => !p.why),
    out: panes.filter((p) => p.why && !p.none),
    none: panes.filter((p) => p.none).length,
  };
}

export function limitStateText(it: LimitItem): string {
  switch (it.state) {
    case "espera":
      return "na vez";
    case "fazendo":
      return "continuando…";
    case "ok":
      return "continuou";
    case "fora":
      return `não continuou: ${it.why || "motivo desconhecido"}`;
  }
}

/** "3 de 5 continuaram; 2 ficaram de fora." */
export function limitSummary(run: LimitRun): string {
  const total = run.items.length;
  const ok = run.items.filter((i) => i.state === "ok").length;
  const out = run.items.filter((i) => i.state === "fora").length;
  if (run.running) return `${ok + out} de ${total} prontos…`;
  const head = `${ok} de ${total} ${ok === 1 ? "continuou" : "continuaram"}`;
  return out ? `${head}; ${out} ${out === 1 ? "ficou" : "ficaram"} de fora.` : `${head}.`;
}

/** Item do menu para onde a seta leva (dá a volta); null = a tecla não é de navegação. */
export function menuFocusStep(key: string, at: number, n: number): number | null {
  if (n < 1) return null;
  switch (key) {
    case "ArrowDown":
      return (at + 1) % n;
    case "ArrowUp":
      return at <= 0 ? n - 1 : at - 1;
    case "Home":
      return 0;
    case "End":
      return n - 1;
  }
  return null;
}

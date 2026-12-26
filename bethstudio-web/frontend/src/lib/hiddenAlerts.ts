// Celular: esconder os avisos de processos do PC (MemAlert). Testado em tests/hiddenAlerts.test.ts.
// Só esconde neste celular: o aviso continua no PC e o Studio continua protegendo a memória.

import type { CpuHog } from "./cpuHogs";

/** "Esconder" vale por 12 h para aquele programa; outro programa volta a avisar. */
export const HIDE_MS = 12 * 60 * 60 * 1000;

export interface AlertPref {
  /** menu "Avisos de processos do PC" desligado: não mostra nenhum */
  off: boolean;
  /** aviso escondido → até quando (ms) */
  until: Record<string, number>;
}

/** Os avisos que a página do celular mostra (o consumo de CPU fica só no PC). */
export function phoneHogs(items: CpuHog[]): CpuHog[] {
  return items.filter((h) => !!h.kind && !h.name.startsWith("bethstudio"));
}

/** O mesmo aviso de novo tem a mesma chave. Na fuga de memória, outro processo é outro aviso. */
export function alertKey(h: CpuHog): string {
  return [h.kind, h.side, h.distro ?? "", h.label || h.name, h.kind === "mem" ? `${h.pid}/${h.started}` : ""].join("|");
}

export function parseAlertPref(raw: string | null): AlertPref {
  const pref: AlertPref = { off: false, until: {} };
  try {
    const v = JSON.parse(raw ?? "null");
    pref.off = v?.off === true;
    for (const [k, t] of Object.entries(v?.until ?? {})) if (typeof t === "number") pref.until[k] = t;
  } catch {
    /* salvo por outra versão: começa do normal */
  }
  return pref;
}

export function isHidden(pref: AlertPref, h: CpuHog, now: number): boolean {
  return pref.off || (pref.until[alertKey(h)] ?? 0) > now;
}

/** Esconde estes e joga fora os que já venceram. */
export function hideAlerts(pref: AlertPref, items: CpuHog[], now: number): AlertPref {
  const until = Object.fromEntries(Object.entries(pref.until).filter(([, t]) => t > now));
  for (const h of items) until[alertKey(h)] = now + HIDE_MS;
  return { ...pref, until };
}

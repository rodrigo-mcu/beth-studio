// "Consumo alto de CPU" (cpu_hogs.go). Testado em tests/cpuHogs.test.ts.

import type { Connection } from "./connection";

export interface CpuHog {
  id: string;
  side: "windows" | "wsl";
  distro?: string;
  pid: number;
  name: string;
  cmd?: string;
  /** núcleos, média recente */
  cpu: number;
  /** unix (s): desde quando está alto */
  since: number;
  /** bytes */
  mem: number;
  /** terminal do Studio de onde veio */
  pane?: number;
  title?: string;
  started: number;
}

export interface CpuHogsEvent {
  ev: "cpu_hogs";
  items: CpuHog[];
}

export interface CpuHogSettings {
  off?: boolean;
  cores: number;
  minutes: number;
}

/** "2,0 núcleos", "1,2 núcleo" */
export function coresText(c: number): string {
  const s = c.toFixed(1).replace(".", ",");
  return c < 1.95 ? `${s} núcleo` : `${s} núcleos`;
}

/** De onde veio: o terminal do Studio, o WSL ou o Windows. */
export function hogWhere(h: CpuHog): string {
  if (h.title) return `terminal ${h.title}`;
  if (h.pane !== undefined) return `terminal ${h.pane}`;
  return h.side === "wsl" ? `WSL ${h.distro ?? ""}`.trim() : "Windows";
}

export type HogAction = "kill" | "ignore" | "snooze";

export async function actOnHog(conn: Connection, id: string, action: HogAction): Promise<void> {
  const r = await conn.api<{ ok: boolean; error?: string }>(`/api/cpu-hogs/${action}`, { id });
  if (!r.ok) throw new Error(r.error || "Não deu certo.");
}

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
  /**
   * "mem": fuga de memória (mem_leak.go); "storm": muitas cópias do mesmo programa (proc_storm.go);
   * "orphans": órfãos do mesmo comando acumulando (proc_orphans.go; mem = soma)
   */
  kind?: "mem" | "storm" | "orphans";
  /** bytes a mais nos últimos 10 min */
  growth?: number;
  /** terminal ou agente dono */
  owner?: string;
  /** "storm": cópias vivas */
  count?: number;
  /** "storm": abertas nos últimos 2 min */
  new?: number;
  /** "orphans": comando resumido ("powershell wsl-clip-image.ps1") */
  label?: string;
}

const gb = (b: number) => `${(b / 2 ** 30).toFixed(1).replace(".", ",")} GB`;

/** "usa 9,2 GB, cresceu 2,5 GB em 10 min" */
export function memLeakText(h: CpuHog): string {
  return `usa ${gb(h.mem)}${h.growth ? `, cresceu ${gb(h.growth)} em 10 min` : ""}`;
}

/** "45 cópias de chatagentes.test (agente claude), 30 abertas nos últimos 2 min" */
export function stormText(h: CpuHog): string {
  const opened = h.new ? `${h.new} abertas` : "abertas";
  return `${h.count ?? 0} cópias de ${h.name} (${hogWhere(h)}), ${opened} nos últimos 2 min`;
}

/** "86 cópias órfãs de powershell wsl-clip-image.ps1 (quem abriu já saiu), 6,0 GB" */
export function orphanText(h: CpuHog): string {
  return `${h.count ?? 0} cópias órfãs de ${h.label || h.name} (quem abriu já saiu), ${gb(h.mem)}`;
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
  if (h.owner) return h.owner;
  if (h.title) return `terminal ${h.title}`;
  if (h.pane !== undefined) return `terminal ${h.pane}`;
  return h.side === "wsl" ? `WSL ${h.distro ?? ""}`.trim() : "Windows";
}

export type HogAction = "kill" | "ignore" | "snooze";

export async function actOnHog(conn: Connection, id: string, action: HogAction): Promise<void> {
  const r = await conn.api<{ ok: boolean; error?: string }>(`/api/cpu-hogs/${action}`, { id });
  if (!r.ok) throw new Error(r.error || "Não deu certo.");
}

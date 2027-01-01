// Os processos do WSL2 que mais pesam agora (sysmon_wsl.go): ordem, soma por
// programa e textos. Sem React, testado em tests/wslProcs.test.ts.

export interface LinuxProc {
  pid: number;
  rss: number;
  /** % de todos os núcleos da VM desde a coleta anterior; ausente = ainda não medida */
  cpu?: number;
  /** segundos desde que nasceu */
  age: number;
  /** nome no kernel: junta os iguais */
  comm: string;
  /** o programa (node, claude, python3...) */
  name: string;
  args?: string;
  /** linha inteira, já sem segredos */
  cmd?: string;
  cwd?: string;
  /** terminal do Studio */
  pane?: number;
}

/** A soma de todos os processos de mesmo nome, inclusive os que não vieram na lista. */
export interface LinuxProg {
  comm: string;
  name: string;
  count: number;
  rss: number;
  cpu?: number;
}

export type WslSort = "cpu" | "ram";

/** Uma linha da tabela: um processo ou "node × 12". */
export type WslRow =
  | { kind: "proc"; key: string; p: LinuxProc }
  | { kind: "group"; key: string; g: LinuxProg; kids: LinuxProc[] };

const GROUP_MIN = 3;
/** Quem passa disto aparece sozinho, mesmo havendo muitos iguais. */
const HEAVY_CORES = 0.5;
const HEAVY_RSS = 1024 ** 3;

/** % da VM em núcleos: 50% de 24 = 12. */
export const coresOf = (cpu: number, cores: number) => (cpu / 100) * cores;

export function isHeavy(p: LinuxProc, cores: number): boolean {
  return p.rss >= HEAVY_RSS || coresOf(p.cpu ?? 0, cores) >= HEAVY_CORES;
}

type Weight = { cpu?: number; rss: number };

/** Do maior para o menor; sem medida de CPU vai para o fim, por memória. */
export function byWeight(sort: WslSort): (a: Weight, b: Weight) => number {
  return (a, b) => (sort === "cpu" ? (b.cpu ?? -1) - (a.cpu ?? -1) : 0) || b.rss - a.rss;
}

export function wslRows(top: readonly LinuxProc[], progs: readonly LinuxProg[], cores: number, sort: WslSort): WslRow[] {
  const cmp = byWeight(sort);
  const rows: WslRow[] = [];
  const grouped = new Set<string>();
  for (const g of progs) {
    const mine = top.filter((p) => p.comm === g.comm);
    const alone = mine.filter((p) => isHeavy(p, cores));
    const count = g.count - alone.length;
    if (count < GROUP_MIN) continue;
    grouped.add(g.comm);
    const rest: LinuxProg = { ...g, count, rss: Math.max(0, g.rss - alone.reduce((a, p) => a + p.rss, 0)) };
    if (g.cpu != null) rest.cpu = Math.max(0, g.cpu - alone.reduce((a, p) => a + (p.cpu ?? 0), 0));
    rows.push({ kind: "group", key: `g:${g.comm}`, g: rest, kids: mine.filter((p) => !isHeavy(p, cores)).sort(cmp) });
  }
  for (const p of top) {
    if (!grouped.has(p.comm) || isHeavy(p, cores)) rows.push({ kind: "proc", key: `p:${p.pid}`, p });
  }
  const weight = (r: WslRow): Weight => (r.kind === "proc" ? r.p : r.g);
  return rows.sort((a, b) => cmp(weight(a), weight(b)) || (a.key < b.key ? -1 : 1));
}

/** Os 3 processos que mais pesam, de todas as distros ligadas. */
export function wslTop3(distros: readonly { running: boolean; top?: LinuxProc[] }[] | null | undefined, sort: WslSort): LinuxProc[] {
  const all = (distros ?? []).flatMap((d) => (d.running ? (d.top ?? []) : []));
  return all
    .filter((p) => (sort === "cpu" ? (p.cpu ?? 0) > 0 : p.rss > 0))
    .sort(byWeight(sort))
    .slice(0, 3);
}

/** "1,20 de 24 núcleos": a dica da CPU. */
export function coresText(cpu: number | undefined, cores: number): string {
  if (cpu == null) return "Medindo: o valor sai na próxima coleta, em 5 s";
  const n = coresOf(cpu, cores).toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  return `${n} de ${cores} ${cores === 1 ? "núcleo" : "núcleos"} do WSL2, nos últimos 5 s`;
}

/** "12s", "13min", "2h 1min", "10d 14h": cabe numa coluna estreita. */
export function ageShort(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}min`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h}h ${m % 60}min` : `${Math.floor(h / 24)}d ${h % 24}h`;
}

/** As duas últimas partes de uma pasta. */
export function shortDir(dir: string): string {
  const f = dir.split("/").filter(Boolean);
  return f.length <= 3 ? dir : `…/${f.slice(-2).join("/")}`;
}

const SORT_KEY = "bethstudio.tasks.wslSort";

export function loadWslSort(st: Pick<Storage, "getItem"> = localStorage): WslSort {
  try {
    return st.getItem(SORT_KEY) === "ram" ? "ram" : "cpu";
  } catch {
    return "cpu";
  }
}

export function saveWslSort(v: WslSort, st: Pick<Storage, "setItem"> = localStorage): void {
  try {
    st.setItem(SORT_KEY, v);
  } catch {
    /* sem armazenamento: vale só agora */
  }
}

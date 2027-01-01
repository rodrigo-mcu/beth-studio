import { Fragment, useState } from "react";
import { ArrowDown, ChevronDown, ChevronRight } from "lucide-react";
import { formatBytes, formatPct, type SysmonSnapshot, type WSLDistro } from "@/lib/sysmon";
import { ageShort, coresText, loadWslSort, saveWslSort, shortDir, wslRows, wslTop3, type LinuxProc, type WslSort } from "@/lib/wslProcs";
import { cn } from "@/lib/utils";

const FIRST = 12;

/** A CPU de agora; na primeira coleta ainda não há número. */
const cpuText = (cpu: number | undefined) => (cpu == null ? "–" : formatPct(cpu));

/** A ordem escolhida vale para todas as distros e fica guardada. */
export function useWslSort(): [WslSort, (s: WslSort) => void] {
  const [sort, setSort] = useState<WslSort>(() => loadWslSort());
  return [
    sort,
    (s) => {
      setSort(s);
      saveWslSort(s);
    },
  ];
}

/** A tabela de processos de uma distro: os maiores em CPU e em RAM agora. */
export function WslProcTable({
  d,
  sort,
  onSort,
  titles,
  onGoToPane,
}: {
  d: WSLDistro;
  sort: WslSort;
  onSort: (s: WslSort) => void;
  titles: Map<number, string>;
  onGoToPane?: (id: number) => void;
}) {
  const [open, setOpen] = useState<Set<string>>(() => new Set());
  const [all, setAll] = useState(false);
  const cores = d.cores ?? 0;
  const rows = wslRows(d.top ?? [], d.progs ?? [], cores, sort);
  if (rows.length === 0) return d.sampled_at ? <div className="mt-3 text-[11px] text-text-3">Não consegui ler os processos desta distro.</div> : null;
  const shown = all ? rows : rows.slice(0, FIRST);
  const toggle = (k: string) =>
    setOpen((prev) => {
      const n = new Set(prev);
      if (!n.delete(k)) n.add(k);
      return n;
    });
  const head = (s: WslSort, label: string, cls: string, title: string) => (
    <th className={cn("text-right font-medium", cls)} title={title} aria-sort={sort === s ? "descending" : "none"}>
      <button
        className={cn("inline-flex items-center gap-0.5 rounded px-1 uppercase hover:bg-bg-hover hover:text-text-1", sort === s && "text-text-1")}
        onClick={() => onSort(s)}
      >
        {label}
        {sort === s && <ArrowDown size={10} />}
      </button>
    </th>
  );
  const proc = (p: LinuxProc, inner?: boolean) => <ProcRow key={`p:${p.pid}`} p={p} inner={inner} cores={cores} titles={titles} onGoToPane={onGoToPane} />;
  return (
    <>
      <table className="mt-3 w-full table-fixed text-[11.5px]">
        <thead className="text-left text-[10px] uppercase tracking-wider text-text-3">
          <tr>
            <th className="py-1 font-medium">Processo</th>
            <th className="w-14 font-medium">PID</th>
            {head("cpu", "CPU", "w-14", "Uso de agora, em % de todos os núcleos do WSL2. Clique para ordenar.")}
            {head("ram", "RAM", "w-[4.5rem]", "Memória residente (RSS). Clique para ordenar.")}
            <th className="w-16 text-right font-medium" title="Há quanto tempo o processo está aberto">
              Tempo
            </th>
          </tr>
        </thead>
        <tbody>
          {shown.map((r) => {
            if (r.kind === "proc") return proc(r.p);
            const isOpen = open.has(r.key);
            const more = r.g.count - r.kids.length;
            return (
              <Fragment key={r.key}>
                <tr className="cursor-pointer border-t border-border/60 hover:bg-bg-hover" onClick={() => toggle(r.key)}>
                  <td className="py-1">
                    <button className="flex max-w-full items-center gap-1 text-left" aria-expanded={isOpen} title={isOpen ? "Fechar" : "Ver cada processo"}>
                      <span className="shrink-0 text-text-3">{isOpen ? <ChevronDown size={12} /> : <ChevronRight size={12} />}</span>
                      <span className="truncate font-mono">{r.g.name}</span>
                      <span className="shrink-0 text-text-2">× {r.g.count}</span>
                    </button>
                  </td>
                  <td className="text-text-3">soma</td>
                  <td className="pr-1 text-right tabular-nums" title={coresText(r.g.cpu, cores)}>
                    {cpuText(r.g.cpu)}
                  </td>
                  <td className="pr-1 text-right tabular-nums">{formatBytes(r.g.rss)}</td>
                  <td />
                </tr>
                {isOpen && r.kids.map((p) => proc(p, true))}
                {isOpen && more > 0 && (
                  <tr>
                    <td colSpan={5} className="py-1 pl-4 text-[10.5px] text-text-3">
                      e mais {more} {more === 1 ? "menor" : "menores"}
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
      {rows.length > FIRST && (
        <button className="mt-1.5 rounded px-1 text-[11px] text-text-2 hover:bg-bg-hover hover:text-text-1" onClick={() => setAll(!all)}>
          {all ? "Mostrar menos" : `Mostrar mais ${rows.length - FIRST}`}
        </button>
      )}
    </>
  );
}

function ProcRow({ p, inner, cores, titles, onGoToPane }: { p: LinuxProc; inner?: boolean; cores: number; titles: Map<number, string>; onGoToPane?: (id: number) => void }) {
  const title = p.pane != null ? titles.get(p.pane) : undefined;
  const dir = p.cwd === "/" ? "" : p.cwd; // serviço do sistema: a pasta não diz nada
  const term = title != null ? title || `Terminal ${p.pane}` : null;
  return (
    <tr className="border-t border-border/60 align-top hover:bg-bg-hover">
      <td className={cn("py-1", inner && "pl-4")}>
        <div className="truncate" title={p.cmd || p.comm}>
          <span className="font-mono">{p.name}</span>
          {p.args && <span className="ml-1.5 font-mono text-[10.5px] text-text-3">{p.args}</span>}
        </div>
        {(dir || term) && (
          <div className="flex min-w-0 items-baseline gap-1.5 text-[10.5px] text-text-3">
            {dir && (
              <span className="truncate" title={dir}>
                {shortDir(dir)}
              </span>
            )}
            {dir && term && <span>·</span>}
            {term &&
              (onGoToPane ? (
                <button
                  className="min-w-0 truncate text-left text-text-2 hover:text-accent-text hover:underline"
                  title={`Ir para o terminal ${p.pane}`}
                  onClick={() => onGoToPane(p.pane!)}
                >
                  {term}
                </button>
              ) : (
                <span className="truncate text-text-2">{term}</span>
              ))}
          </div>
        )}
      </td>
      <td className="py-1 tabular-nums text-text-3">{p.pid}</td>
      <td className="py-1 pr-1 text-right tabular-nums" title={coresText(p.cpu, cores)}>
        {cpuText(p.cpu)}
      </td>
      <td className="py-1 pr-1 text-right tabular-nums">{formatBytes(p.rss)}</td>
      <td className="py-1 text-right tabular-nums text-text-3">{ageShort(p.age)}</td>
    </tr>
  );
}

/** Os 3 maiores em CPU e em RAM, no card WSL2 da seção Sistema. */
export function WslTopSummary({ w }: { w: SysmonSnapshot["wsl"] }) {
  const ram = wslTop3(w.distros, "ram");
  if (ram.length === 0) return null;
  const cpu = wslTop3(w.distros, "cpu");
  const cores = w.distros?.find((d) => d.running && d.cores)?.cores ?? 0;
  const measured = w.distros?.some((d) => d.running && d.top?.some((p) => p.cpu != null));
  return (
    <div className="mt-3.5 grid gap-x-8 gap-y-3 border-t border-border pt-3 sm:grid-cols-2">
      <TopList label="Mais CPU agora" empty={measured ? "nenhum processo usando CPU" : "medindo…"} list={cpu} value={(p) => cpuText(p.cpu)} hint={(p) => coresText(p.cpu, cores)} />
      <TopList label="Mais memória agora" empty="" list={ram} value={(p) => formatBytes(p.rss)} />
    </div>
  );
}

function TopList({ label, empty, list, value, hint }: { label: string; empty: string; list: LinuxProc[]; value: (p: LinuxProc) => string; hint?: (p: LinuxProc) => string }) {
  return (
    <div className="min-w-0">
      <div className="mb-1 text-[12px] text-text-2">{label}</div>
      {list.length === 0 && <div className="text-[11px] text-text-3">{empty}</div>}
      {list.map((p) => (
        <div key={p.pid} className="flex min-w-0 items-baseline justify-between gap-2 text-[11px]">
          <span className="truncate" title={p.cmd || p.comm}>
            <span className="font-mono text-text-1">{p.name}</span>
            {(p.args || p.cwd) && <span className="ml-1.5 text-text-3">{p.args || shortDir(p.cwd!)}</span>}
          </span>
          <span className="shrink-0 tabular-nums text-text-2" title={hint?.(p)}>
            {value(p)}
          </span>
        </div>
      ))}
    </div>
  );
}

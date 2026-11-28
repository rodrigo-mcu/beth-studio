import { useEffect, useState, type ReactNode } from "react";
import type { Connection } from "@/lib/connection";
import { Cpu, MemoryStick } from "lucide-react";
import { cn } from "@/lib/utils";

/**
 * CPU e RAM do sistema na barra lateral recolhida, para não precisar abrir
 * outro programa. Consulta /api/sysmon/lite a cada 3 s (parado com a janela
 * escondida). Um clique abre o Gerenciador de tarefas. Só no Windows: em
 * outros sistemas a resposta vem com ok=false e nada aparece.
 */
type Lite = { ok: boolean; cpu: number; ram_used: number; ram_total: number; ram_load: number };

/** Mesmas faixas do Gerenciador de tarefas: amarelo a partir de 75%, vermelho de 90%. */
export function meterLevel(pct: number): "ok" | "warn" | "err" {
  return pct >= 90 ? "err" : pct >= 75 ? "warn" : "ok";
}

const TEXT = { ok: "text-text-1", warn: "text-status-warn", err: "text-status-err" };
const FILL = { ok: "bg-accent", warn: "bg-status-warn", err: "bg-status-err" };

function Gauge({ icon, pct }: { icon: ReactNode; pct: number }) {
  const lv = meterLevel(pct);
  return (
    <span className="flex flex-col items-center gap-[3px]">
      <span className="text-text-2">{icon}</span>
      <span className={cn("text-[11px] font-semibold leading-none tabular-nums", TEXT[lv])}>
        {pct}
        <span className="text-[9px] font-medium text-text-3">%</span>
      </span>
      <span className="h-[3px] w-6 overflow-hidden rounded-full bg-bg-hover">
        <span className={cn("block h-full rounded-full transition-[width] duration-500 motion-reduce:transition-none", FILL[lv])} style={{ width: `${Math.max(4, Math.min(100, pct))}%` }} />
      </span>
    </span>
  );
}

function gb(b: number): string {
  return (b / 1024 ** 3).toFixed(1).replace(".", ",") + " GB";
}

export function SysMeter({ conn, onOpen }: { conn: Connection; onOpen?: () => void }) {
  const [v, setV] = useState<Lite | null>(null);
  useEffect(() => {
    let stop = false;
    let t = 0;
    const tick = () => {
      if (stop) return;
      if (document.visibilityState === "hidden") {
        t = window.setTimeout(tick, 3000);
        return;
      }
      conn
        .api<Lite>("/api/sysmon/lite")
        .then((r) => !stop && setV(r))
        .catch(() => !stop && setV(null))
        .finally(() => {
          if (!stop) t = window.setTimeout(tick, 3000);
        });
    };
    tick();
    return () => {
      stop = true;
      window.clearTimeout(t);
    };
  }, [conn]);
  if (!v?.ok) return null;
  const cpu = Math.round(v.cpu);
  const ram = Math.round(v.ram_load);
  return (
    <button
      className="mt-auto flex w-10 shrink-0 flex-col items-center gap-2.5 rounded-md pb-1 pt-2 hover:bg-bg-hover"
      title={`CPU do sistema: ${cpu}%
RAM do sistema: ${ram}% (${gb(v.ram_used)} de ${gb(v.ram_total)})
Clique para abrir o Gerenciador de tarefas`}
      aria-label={`CPU ${cpu}%, RAM ${ram}%. Abrir o Gerenciador de tarefas`}
      onClick={onOpen}
    >
      <span className="-mt-1 mb-0.5 w-6 border-t border-border" />
      <Gauge icon={<Cpu size={14} />} pct={cpu} />
      <Gauge icon={<MemoryStick size={14} />} pct={ram} />
    </button>
  );
}

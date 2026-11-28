import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";

/**
 * CPU e RAM do sistema na barra lateral recolhida, para não precisar abrir
 * outro programa. Consulta /api/sysmon/lite a cada 3 s (parado com a janela
 * escondida). Um clique abre o Gerenciador de tarefas. Só no Windows: em
 * outros sistemas a resposta vem com ok=false e nada aparece.
 */
type Lite = { ok: boolean; cpu: number; ram_used: number; ram_total: number; ram_load: number };

export function meterTone(pct: number): string {
  return pct >= 90 ? "text-status-err" : pct >= 75 ? "text-status-warn" : "text-text-2";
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
      className="mt-auto flex w-11 shrink-0 flex-col items-center gap-1 rounded-md py-1 text-[10px] leading-none tabular-nums hover:bg-bg-hover"
      title={`CPU do sistema: ${cpu}%\nRAM do sistema: ${ram}% (${gb(v.ram_used)} de ${gb(v.ram_total)})\nClique para abrir o Gerenciador de tarefas`}
      onClick={onOpen}
    >
      <span className="text-[9px] font-semibold tracking-wide text-text-3">CPU</span>
      <span className={cn("font-semibold", meterTone(cpu))}>{cpu}%</span>
      <span className="mt-1 text-[9px] font-semibold tracking-wide text-text-3">RAM</span>
      <span className={cn("font-semibold", meterTone(ram))}>{ram}%</span>
    </button>
  );
}

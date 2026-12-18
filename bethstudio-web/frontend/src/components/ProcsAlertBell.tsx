import { AlertTriangle } from "lucide-react";
import type { ProcsAlert } from "@/lib/idlePanes";
import { cn } from "@/lib/utils";

/**
 * O aviso de processos demais (cpu_hogs.go) no sino do Studio, para quem estava
 * longe do PC: fica até a contagem baixar ou a pessoa dispensar. O clique abre
 * "Terminais parados" (idle_panes.go), onde se vê o que fechar.
 */
export function ProcsAlertBell({ alert, onOpen }: { alert: ProcsAlert | null; onOpen: () => void }) {
  if (!alert) return null;
  return (
    <div className="relative shrink-0 self-center" data-no-drag>
      <button
        className={cn("bt-tab-tool relative", alert.urgent ? "text-status-err" : "text-status-warn")}
        title={`${alert.title}: ver os terminais parados`}
        aria-label={`${alert.title}: ver os terminais parados`}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={onOpen}
      >
        <AlertTriangle size={15} strokeWidth={2} />
      </button>
    </div>
  );
}

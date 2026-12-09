import { Clock, X } from "lucide-react";
import { cancelResume, resumeChipText, useResumePlan } from "@/lib/quotaResumeHook";
import { cn } from "@/lib/utils";

/**
 * Selo discreto "Continua às 15:02" de "Continuar quando o limite renova",
 * com um X para cancelar. Só aparece com um plano para o terminal.
 */
export function QuotaResumeChip({ pane, className }: { pane: number | undefined; className?: string }) {
  const plan = useResumePlan(pane);
  if (!plan || pane === undefined) return null;
  const text = resumeChipText(plan.dueAt);
  const src = plan.source === "conta" ? "pela conta (medidor de limites)" : "pelo que o agente mostrou na tela";
  return (
    <span
      className={cn("inline-flex shrink-0 items-center gap-0.5 rounded-full bg-bg-hover px-1.5 text-[10px] leading-4 text-text-2", className)}
      title={`O limite de uso renova; o Studio digita a mensagem de continuar neste terminal (hora ${src}). Clique no X para cancelar.`}
      data-no-drag
      onClick={(e) => e.stopPropagation()}
    >
      <Clock size={10} aria-hidden="true" />
      {text}
      <button
        type="button"
        className="ml-0.5 rounded-full p-0.5 hover:bg-bg-card hover:text-text-1"
        aria-label="Cancelar a continuação automática"
        title="Cancelar a continuação automática"
        onClick={(e) => {
          e.stopPropagation();
          cancelResume(pane);
        }}
      >
        <X size={9} />
      </button>
    </span>
  );
}

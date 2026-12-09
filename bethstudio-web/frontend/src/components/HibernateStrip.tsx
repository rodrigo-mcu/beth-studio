import { useEffect, useState } from "react";
import { Moon } from "lucide-react";
import { hibIsFailure, hibStripText, type HibPaneView } from "@/lib/hibernate";
import { cn } from "@/lib/utils";

/** O que o terminal recebe da hibernação (hibernate.go); ausente = opção desligada. */
export interface HibernateProps {
  view: HibPaneView | undefined;
  never: boolean;
  onNever: (never: boolean) => void;
  onDismiss: () => void;
  onWake: () => void;
}

// Faixa fina embaixo do terminal hibernado: "Hibernado — volta ao abrir", "Voltando o Claude…",
// ou o aviso de falha com Dispensar. Só aparece com um estado de hibernação neste terminal.
export function HibernateStrip({ hib }: { hib: HibernateProps }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (hib.view?.state !== "hibernado") return;
    const t = window.setInterval(() => setNow(Date.now()), 30_000);
    return () => window.clearInterval(t);
  }, [hib.view?.state]);
  const text = hibStripText(hib.view, now);
  if (!text) return null;
  const fail = hibIsFailure(hib.view);
  const btn = "shrink-0 rounded px-1.5 py-0.5 text-text-2 hover:bg-bg-hover hover:text-text-1";
  return (
    <div data-no-drag className={cn("shrink-0 border-t border-border bg-bg-card text-[12px]", fail ? "text-status-err" : "text-text-2")}>
      <div className="flex items-center gap-1.5 px-2 py-0.5">
        <Moon size={12} className="shrink-0" />
        <span className="min-w-0 flex-1 truncate" title={text}>
          {text}
        </span>
        {hib.view?.state === "hibernado" && (
          <button type="button" className={btn} onClick={hib.onWake} title="Digita o comando de retomar agora">
            Voltar agora
          </button>
        )}
        {fail && (
          <button type="button" className={btn} onClick={hib.onDismiss}>
            Dispensar
          </button>
        )}
      </div>
    </div>
  );
}

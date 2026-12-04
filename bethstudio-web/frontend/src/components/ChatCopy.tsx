import { useEffect, useRef, useState } from "react";
import { Check, Copy } from "lucide-react";
import { copyText } from "@/lib/clipboard";

// Botão discreto de copiar. Copia o texto original (markdown, entrada ou resultado), nunca o HTML.
// O conteúdo copiado não vai a log.
export function CopyBtn({ text, label = "Copiar mensagem", className }: { text: string; label?: string; className?: string }) {
  const [state, setState] = useState<"" | "ok" | "fail">("");
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const click = (e: React.MouseEvent) => {
    e.stopPropagation();
    void copyText(text).then((ok) => {
      setState(ok ? "ok" : "fail");
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setState(""), 1400);
    });
  };
  return (
    <span className={`bc-copywrap ${className ?? ""}`}>
      <button type="button" className="bc-cbtn" aria-label={label} title={label} data-state={state || undefined} onClick={click}>
        {state === "ok" ? <Check size={12} /> : <Copy size={12} />}
      </button>
      {state && (
        <span className="bc-copied" role="status">
          {state === "ok" ? "Copiado" : "Falhou"}
        </span>
      )}
    </span>
  );
}

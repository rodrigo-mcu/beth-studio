import { createContext, type ReactNode } from "react";
import { Brain, SquareTerminal } from "lucide-react";
import { tokensLabel, type ReplyMeta } from "@/lib/chatClean";
import "@/chatClean.css";

// Peças do estilo "Limpo" do chat (opcional; o padrão é Balões). A lógica dos turnos é a do Fluido; aqui ficam o
// cabeçalho, o cartão de permissão e o rodapé da resposta. O visual está em chatClean.css.

/** Ausente = outro estilo. `waiting`: o agente espera uma resposta da pessoa no terminal. */
export const CleanCtx = createContext<{ waiting: boolean } | null>(null);

export function CleanHeader({ title, agent, phase, children }: { title: string; agent: string; /** null = ainda não há conversa */ phase: "busy" | "ready" | "waiting" | null; children: ReactNode }) {
  return (
    <header className="cl-head">
      <h3 className="cl-title" title={title}>
        {title}
      </h3>
      {phase && (
        <span className="cl-tag" role="status" data-tone={phase} title={phase === "busy" ? `${agent} está trabalhando` : phase === "ready" ? `${agent} pronto` : "O agente espera uma resposta no terminal"}>
          <i aria-hidden />
          {phase === "busy" ? "Trabalhando" : phase === "ready" ? "Pronto" : "Esperando você"}
        </span>
      )}
      {children}
    </header>
  );
}

/** Permissão ou escolha: o chat não responde por aqui, então o botão leva ao terminal. */
export function CleanAsk({ asked, onShowTerminal }: { asked: { verb: string; text: string } | null; onShowTerminal: () => void }) {
  return (
    <div className="cl-askrow">
      <div className="cl-ask" role="status">
        <p className="cl-ask-head">
          <SquareTerminal size={16} aria-hidden />
          O agente espera uma resposta no terminal.
        </p>
        {asked && (
          <pre className="cl-ask-cmd" tabIndex={0} aria-label={`${asked.verb}: ${asked.text}`}>
            {asked.text}
          </pre>
        )}
        <div className="cl-ask-foot">
          <button type="button" className="cl-btn" onClick={onShowTerminal}>
            Abrir o terminal
          </button>
        </div>
      </div>
    </div>
  );
}

export function CleanWait() {
  return (
    <div className="cl-wait" aria-hidden>
      <Brain size={14} />
      <span className="cl-shine">Pensando…</span>
    </div>
  );
}

export function CleanMeta({ meta }: { meta: ReplyMeta }) {
  return (
    <>
      {meta.model && (
        <span className="cl-tag" title="Modelo da última resposta, lido da conversa gravada">
          {meta.model}
        </span>
      )}
      {meta.output > 0 && <span title="Tokens que o agente escreveu na última mensagem dele, lidos da conversa gravada">{tokensLabel(meta.output)}</span>}
    </>
  );
}

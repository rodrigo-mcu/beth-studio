import type { ReactNode } from "react";
import { ShieldQuestion } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { AgentMenu } from "@/lib/agentMenu";
import { optionText, permissionView, usePermissionAnswer } from "@/lib/permission";
import { cn } from "@/lib/utils";

interface Props {
  conn: Connection;
  pane: number;
  /** undefined = ainda lendo a tela */
  menu: AgentMenu | null | undefined;
  /** disposição Limpo: as formas dela (chatClean.css) */
  clean?: boolean;
  /** o aviso com o atalho para o terminal: quando o pedido não foi reconhecido com segurança */
  fallback: ReactNode;
  onShowTerminal: () => void;
}

/**
 * O agente pede permissão: o que será permitido e os botões Permitir e Negar, no lugar do aviso
 * "O agente espera uma resposta no terminal". Nenhum botão recebe o foco sozinho.
 */
export function PermissionAsk({ conn, pane, menu, clean, fallback, onShowTerminal }: Props) {
  const view = permissionView(menu);
  const a = usePermissionAnswer(conn, pane, view);
  if (!view) {
    return (
      <>
        {a.note && (
          <p role="alert" className="bc-perm-gone">
            {a.note}
          </p>
        )}
        {!a.justSent && menu !== undefined && fallback}
      </>
    );
  }
  const btn = clean ? "cl-btn" : "bc-perm-btn";
  const card = (
    <div key={view.id} role="group" aria-label="O agente pede permissão" data-permission={view.id} className={cn("bc-perm", clean && "cl-ask")}>
      <p className={cn("bc-perm-head", clean && "cl-ask-head")}>
        <ShieldQuestion size={16} aria-hidden />
        <span>{view.question}</span>
      </p>
      <div className="bc-perm-tool">{view.tool}</div>
      <pre className={cn("bc-perm-body", clean && "cl-ask-cmd")} tabIndex={0} aria-label="O que será permitido">
        {view.body}
      </pre>
      <div className="bc-perm-row">
        <button type="button" className={btn} disabled={a.locked} onClick={() => a.answer("allow", "")}>
          Permitir
        </button>
        <button type="button" className={cn(btn, "bc-perm-quiet")} disabled={a.locked} onClick={() => a.answer("deny", "")}>
          Negar
        </button>
        <button type="button" className="bc-perm-link" onClick={onShowTerminal}>
          Abrir o terminal
        </button>
      </div>
      {view.others.length > 0 && (
        <div className="bc-perm-others" role="group" aria-label="Outras opções do agente">
          {view.others.map((o) => (
            <button key={o.label} type="button" disabled={a.locked} onClick={() => a.answer("option", o.label)}>
              {optionText(o)}
            </button>
          ))}
        </div>
      )}
      {a.note ? (
        <p role="alert" className="bc-perm-note">
          {a.note}
        </p>
      ) : (
        (a.sending || a.sent) && (
          <p role="status" className="bc-perm-note">
            {a.sent ? "Respondido. Esperando o agente…" : "Respondendo…"}
          </p>
        )
      )}
    </div>
  );
  return clean ? <div className="cl-askrow">{card}</div> : card;
}

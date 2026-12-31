import { useSyncExternalStore } from "react";
import type { Connection } from "@/lib/connection";
import type { AgentMenu } from "@/lib/agentMenu";
import { optionText, permissionView, usePermissionAnswer } from "@/lib/permission";

/**
 * Pedido de permissão do agente no celular: o que será permitido, Permitir e Negar. As outras opções
 * ficam embaixo com o texto do agente. A regra e a proteção são as do PC (lib/permission.ts).
 */
export function PermissionCard({ conn, paneId, menu, fontSize }: { conn: Connection; paneId: number; menu: AgentMenu | null; fontSize?: number }) {
  const view = permissionView(menu);
  const a = usePermissionAnswer(conn, paneId, view);
  const online = useSyncExternalStore(conn.subscribe, () => conn.getSnapshot().socket === "open");
  if (!view) {
    return a.note ? (
      <p className="p-note p-note--err" role="alert">
        {a.note}
      </p>
    ) : null;
  }
  const off = a.locked || !online;
  const answer = (kind: "allow" | "deny" | "option", label: string) => {
    a.answer(kind, label);
    navigator.vibrate?.(10);
  };
  return (
    <section key={view.id} className="p-amenu p-amenu--perm" aria-label="O agente pede permissão" data-permission={view.id}>
      <div className="p-amenu__scroll">
        <header className="p-amenu__head">
          <div className="p-amenu__title">{view.question}</div>
          <div className="p-amenu__sub">{view.tool}</div>
          <pre className="p-amenu__ctx p-perm__body" aria-label="O que será permitido">
            {view.body}
          </pre>
        </header>
        {view.others.length > 0 && (
          <div className="p-amenu__list" role="group" aria-label="Outras opções do agente">
            {view.others.map((o) => (
              <button key={o.label} type="button" className="p-amenu__opt p-perm__other" style={fontSize ? { fontSize: `${Math.max(13, fontSize - 1)}px` } : undefined} disabled={off} onClick={() => answer("option", o.label)}>
                {optionText(o)}
              </button>
            ))}
          </div>
        )}
      </div>
      {a.note ? (
        <p className="p-note p-note--err" role="alert">
          {a.note}
        </p>
      ) : (
        (a.sending || a.sent || !online) && (
          <p className="p-note" role="status">
            {!online ? "Sem conexão com o PC." : a.sent ? "Respondido. Esperando o agente…" : "Respondendo…"}
          </p>
        )
      )}
      <div className="p-perm__row">
        <button type="button" className="p-btn p-perm__deny" disabled={off} onClick={() => answer("deny", "")}>
          Negar
        </button>
        <button type="button" className="p-btn p-btn--primary" disabled={off} onClick={() => answer("allow", "")}>
          Permitir
        </button>
      </div>
    </section>
  );
}

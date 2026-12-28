import { useEffect, useState, useSyncExternalStore } from "react";
import type { Connection } from "@/lib/connection";
import { extractUserImages, hideImageMarkdown } from "@/lib/chatImages";
import { UserText } from "./ReplySheet";
import { LINE_MS, lineMsg, outbox, outLabel, wireText, type OutMsg } from "./outbox";

// O estado de cada envio do celular (outbox.ts): embaixo do balão provisório, no chat, ou numa
// linha acima do campo, na tela do terminal e nos agentes sem conversa legível.

export function useOutbox(pane: number): OutMsg[] {
  return useSyncExternalStore(outbox.subscribe, () => outbox.list(pane));
}

interface ActProps {
  conn: Connection;
  m: OutMsg;
  late?: boolean;
  onEdit: (id: string) => void;
  onShowTerminal?: () => void;
}

function Acts({ conn, m, late, onEdit, onShowTerminal }: ActProps) {
  if (m.state === "failed")
    return (
      <span className="p-out__acts">
        <button type="button" className="p-link" onClick={() => outbox.retry(conn, m.id)}>
          Tentar de novo
        </button>
        <button type="button" className="p-link" onClick={() => onEdit(m.id)}>
          Editar
        </button>
      </span>
    );
  if (!late) return null;
  return (
    <span className="p-out__acts">
      {onShowTerminal && (
        <button type="button" className="p-link" onClick={onShowTerminal}>
          Ver terminal
        </button>
      )}
      <button type="button" className="p-link" onClick={() => outbox.take(m.id)}>
        Dispensar
      </button>
    </span>
  );
}

/** Balão de uma mensagem que ainda não está na conversa. */
export function OutBubble({ queued, cwd, ...a }: ActProps & { queued: boolean; cwd?: string }) {
  const l = outLabel(a.m, { queued, late: a.late, cwd });
  // texto longo: mostra o que a pessoa escreveu, não a instrução que foi no lugar
  const full = [...a.m.images, a.m.body].join("\n");
  const n = extractUserImages(full).length;
  const text = hideImageMarkdown(full, () => true).trim();
  return (
    <div className="pc-grp" data-side="user" data-out={a.m.state}>
      <div className="pc-brow">
        <div className="pc-b" data-side="user">
          {text && <UserText text={text} />}
          {n > 0 && <div className="pc-imgs">{n === 1 ? "1 imagem" : `${n} imagens`}</div>}
        </div>
      </div>
      <div className={l.err ? "pc-meta p-out p-out--err" : "pc-meta p-out"} role={l.err ? "alert" : "status"}>
        <span>
          {l.text}
          {l.detail && <span className="p-out__why"> · {l.detail}</span>}
        </span>
        <Acts {...a} />
      </div>
    </div>
  );
}

/** A mesma informação numa linha acima do campo. */
export function OutLine({ conn, pane, cwd, onEdit }: { conn: Connection; pane: number; cwd?: string; onEdit: (id: string) => void }) {
  const msgs = useOutbox(pane);
  const [, tick] = useState(0);
  const m = lineMsg(msgs, Date.now());
  // "Entregue ao PC" some sozinho
  const until = m?.state === "delivered" ? (m.doneAt ?? 0) + LINE_MS : 0;
  useEffect(() => {
    if (!until) return;
    const t = window.setTimeout(() => tick((n) => n + 1), Math.max(0, until - Date.now()) + 50);
    return () => window.clearTimeout(t);
  }, [until]);
  if (!m) return null;
  const l = outLabel(m, { cwd });
  const failed = msgs.filter((x) => x.state === "failed").length;
  const what = wireText(m).replace(/\s+/g, " ").trim();
  return (
    <div className={l.err ? "p-note p-note--err p-out" : "p-note p-out"} role={l.err ? "alert" : "status"}>
      <span>
        {failed > 1 ? `${l.text} (1 de ${failed})` : l.text}
        {l.err && <span className="p-out__why">: “{what.length > 60 ? `${what.slice(0, 60)}…` : what}”</span>}
        {l.detail && <span className="p-out__why"> · {l.detail}</span>}
      </span>
      <Acts conn={conn} m={m} onEdit={onEdit} />
    </div>
  );
}

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Inbox } from "lucide-react";
import type { InboxItem } from "@/lib/inbox";
import type { PaneInfo } from "@/lib/types";
import { paneLabel } from "@/lib/panes";
import { cn } from "@/lib/utils";

function ago(at: number, now: number): string {
  const s = Math.max(0, Math.round((now - at) / 1000));
  if (s < 60) return "agora";
  const m = Math.round(s / 60);
  if (m < 60) return `há ${m} min`;
  const h = Math.round(m / 60);
  if (h < 24) return `há ${h} h`;
  return `há ${Math.round(h / 24)} d`;
}

/**
 * Caixa de não lidos dos agentes (opcional; Configurações › Avisos de agente): ícone com o
 * número de não lidos na barra de abas; o clique abre a lista de quem terminou o turno ou
 * espera você, com a prévia da última resposta. Clicar num item leva ao terminal.
 */
export function InboxBell({
  items,
  unread,
  panes,
  onOpen,
  onMarkAll,
}: {
  items: InboxItem[];
  unread: number;
  panes: PaneInfo[];
  onOpen: (pane: number) => void;
  onMarkAll: () => void;
}) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ top: number; right: number } | null>(null);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      const t = e.target as Node;
      if (box.current?.contains(t) || pop.current?.contains(t)) return;
      setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);

  const waitingUnread = items.some((i) => !i.read && i.kind === "waiting");
  const now = Date.now();
  const byId = new Map(panes.map((p) => [p.pane_id, p]));

  return (
    <div ref={box} className="relative shrink-0 self-center" data-no-drag>
      <button
        className={cn("bt-tab-tool relative", unread > 0 && (waitingUnread ? "text-status-warn" : "text-accent"))}
        title={unread > 0 ? `${unread} ${unread === 1 ? "agente não lido" : "agentes não lidos"}` : "Caixa de não lidos dos agentes"}
        aria-label="Caixa de não lidos dos agentes"
        aria-expanded={open}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={() => {
          const r = box.current?.getBoundingClientRect();
          if (r) setAt({ top: r.bottom + 4, right: Math.max(8, window.innerWidth - r.right) });
          setOpen((v) => !v);
        }}
      >
        <Inbox size={15} strokeWidth={2} />
        {unread > 0 && (
          <span
            className={cn(
              "absolute -right-0.5 -top-0.5 min-w-[15px] rounded-full px-1 text-center text-[10px] font-bold leading-[15px] text-white",
              waitingUnread ? "bg-status-warn" : "bg-accent",
            )}
          >
            {unread > 99 ? "99+" : unread}
          </span>
        )}
      </button>
      {open &&
        at &&
        createPortal(
          <div
            ref={pop}
            className="fixed z-[1000] w-[min(520px,92vw)] rounded-md border border-border-strong bg-bg-card p-3 text-[13px] text-text-1 shadow-xl"
            style={{ top: at.top, right: at.right }}
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="mb-2 flex items-center gap-2">
              <span className="flex-1 font-semibold">Não lidos dos agentes</span>
              <button
                className="shrink-0 rounded bg-bg-hover px-2 py-0.5 text-[12px] text-text-1 hover:bg-border disabled:opacity-50"
                disabled={unread === 0}
                onClick={onMarkAll}
              >
                Marcar todos como lidos
              </button>
            </div>
            {items.length === 0 ? (
              <p className="text-[12px] text-text-2">
                Nada novo. Aqui aparecem os agentes que terminaram o turno ou esperam você enquanto o terminal deles não está na tela.
              </p>
            ) : (
              <ul className="max-h-[60vh] space-y-1 overflow-y-auto">
                {items.map((it) => {
                  const p = byId.get(it.pane);
                  const name = p ? paneLabel(p) : `Terminal ${it.pane}`;
                  return (
                    <li key={it.pane}>
                      <button
                        className={cn("flex w-full items-start gap-2 rounded px-2 py-1.5 text-left hover:bg-bg-hover", it.read && "opacity-60")}
                        title="Abrir o terminal"
                        onClick={() => {
                          setOpen(false);
                          onOpen(it.pane);
                        }}
                      >
                        <span
                          className={cn(
                            "mt-1.5 h-2 w-2 shrink-0 rounded-full",
                            it.read ? "bg-text-3" : it.kind === "waiting" ? "bg-status-warn" : "bg-status-ok",
                          )}
                        />
                        <span className="min-w-0 flex-1">
                          <span className="flex items-baseline gap-2">
                            <span className={cn("min-w-0 flex-1 truncate", !it.read && "font-semibold")}>{name}</span>
                            <span className="shrink-0 text-[11px] text-text-3">{ago(it.at, now)}</span>
                          </span>
                          <span className={cn("block text-[12px]", it.kind === "waiting" ? "text-status-warn" : "text-text-2")}>
                            {it.kind === "waiting" ? "Aguardando você" : "Terminou o turno"}
                            {p?.agent_name ? ` · ${p.agent_name}` : ""}
                          </span>
                          {it.preview && (
                            <span className="mt-0.5 line-clamp-2 block whitespace-pre-line break-words text-[12px] text-text-2">{it.preview}</span>
                          )}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </div>,
          document.body,
        )}
    </div>
  );
}

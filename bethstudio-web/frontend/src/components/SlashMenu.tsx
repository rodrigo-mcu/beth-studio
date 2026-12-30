import { useEffect, useMemo, useRef, useState } from "react";
import { TerminalSquare } from "lucide-react";
import type { AgentCommand } from "@/lib/agentMenu";
import { SOURCE_LABEL } from "@/lib/agentMenu";
import { matchSlash, slashItems, slashQuery, type SlashItem } from "@/lib/chatSlash";
import type { Connection } from "@/lib/connection";

// A lista de comandos que abre acima do campo do chat quando a mensagem começa com "/". As teclas são do campo
// (o foco nunca sai dele); a regra está em lib/chatSlash.ts.

const NONE: SlashItem[] = [];
const cache = new Map<number, SlashItem[]>();

export interface SlashState {
  /** todos os comandos deste terminal */
  all: SlashItem[];
  /** a lista à vista; null = fechada */
  shown: SlashItem[] | null;
  at: number;
  setAt: (i: number) => void;
  close: () => void;
}

/** `on` false: agente sem lista confirmada (Codex, OpenCode) ou somente leitura. */
export function useSlash(conn: Connection, pane: number, on: boolean, text: string): SlashState {
  const [all, setAll] = useState<SlashItem[]>(() => cache.get(pane) ?? NONE);
  const [closedFor, setClosedFor] = useState(false);
  const [at, setAt] = useState(0);
  const starts = on && text.startsWith("/");
  const query = on ? slashQuery(text) : null;
  // busca de novo a cada vez que a pessoa começa um comando: um skill novo aparece sem reabrir nada
  useEffect(() => {
    if (!starts) {
      setClosedFor(false); // Esc vale até a mensagem deixar de ser um comando
      return;
    }
    let alive = true;
    conn
      .api<{ commands?: AgentCommand[] }>(`/api/phone/commands?pane_id=${pane}&agent=claude`)
      .then((r) => {
        if (!alive) return;
        const l = slashItems(r.commands ?? []);
        cache.set(pane, l);
        setAll(l);
      })
      .catch(() => undefined); // sem a lista, o "/" segue como texto
    return () => {
      alive = false;
    };
  }, [conn, pane, starts]);
  const m = useMemo(() => (query === null ? null : matchSlash(all, query)), [all, query]);
  useEffect(() => setAt(m?.start ?? 0), [m]);
  const open = !!m && m.items.length > 0 && !closedFor;
  return { all: on ? all : NONE, shown: open ? m.items : null, at: open ? Math.min(at, m.items.length - 1) : -1, setAt, close: () => setClosedFor(true) };
}

export const SLASH_LIST_ID = "bc-slash-list";

export function SlashMenu({ items, at, onPick, onHover }: { items: SlashItem[]; at: number; onPick: (c: SlashItem) => void; onHover: (i: number) => void }) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [at, items]);
  return (
    <div className="bs-menu" onMouseDown={(e) => e.preventDefault()}>
      <div ref={list} id={SLASH_LIST_ID} role="listbox" aria-label="Comandos do Claude Code" className="bs-list">
        {items.map((c, i) => (
          <div key={c.name} id={`${SLASH_LIST_ID}-${i}`} role="option" aria-selected={i === at} className="bs-item" title={c.desc} onMouseMove={() => i !== at && onHover(i)} onClick={() => onPick(c)}>
            <span className="bs-name">
              {c.name}
              {c.hint && <span className="bs-hint"> {c.hint}</span>}
            </span>
            <span className="bs-desc">{c.desc}</span>
            {c.terminal && (
              <span className="bs-tag" title="O resultado aparece na tela do terminal, não na conversa">
                <TerminalSquare size={11} aria-hidden /> abre no terminal
              </span>
            )}
            {c.source !== "builtin" && <span className="bs-tag">{SOURCE_LABEL[c.source]}</span>}
          </div>
        ))}
      </div>
      <div className="bs-foot" aria-hidden>
        Setas escolhem, Enter ou Tab completa, Esc fecha
      </div>
    </div>
  );
}

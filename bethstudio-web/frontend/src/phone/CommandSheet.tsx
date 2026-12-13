import { useEffect, useMemo, useRef, useState } from "react";
import { Loader2, Search, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { filterCommands, SOURCE_LABEL, type AgentCommand } from "@/lib/agentMenu";

interface Props {
  conn: Connection;
  paneId: number;
  /** o agente reconhecido pela página (o PC confere pelo processo) */
  agent: string;
  onPick: (c: AgentCommand) => void;
  onClose: () => void;
}

// Lista por terminal nesta visita: abrir de novo é na hora (atualiza por trás).
const cache = new Map<number, AgentCommand[]>();

/**
 * Botão "/" do chat: os comandos do Claude Code e os comandos e skills do projeto e do
 * usuário (agent_commands.go), com busca. Quem decide o que o toque faz é o Composer.
 */
export function CommandSheet({ conn, paneId, agent, onPick, onClose }: Props) {
  const [list, setList] = useState<AgentCommand[] | null>(() => cache.get(paneId) ?? null);
  const [err, setErr] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let alive = true;
    conn
      .api<{ commands: AgentCommand[] }>(`/api/phone/commands?pane_id=${paneId}&agent=${encodeURIComponent(agent)}`)
      .then((r) => {
        if (!alive) return;
        cache.set(paneId, r.commands ?? []);
        setList(r.commands ?? []);
      })
      .catch((e: Error) => alive && setErr(e.message || "Não deu para buscar os comandos."));
    return () => {
      alive = false;
    };
  }, [conn, paneId, agent]);

  const shown = useMemo(() => filterCommands(list ?? [], query), [list, query]);

  return (
    <>
      <div className="p-scrim" onClick={onClose} />
      <div className="p-cmds" role="dialog" aria-label="Comandos do Claude Code">
        <div className="p-cmds__search">
          <Search size={18} aria-hidden="true" />
          <input
            ref={inputRef}
            type="search"
            value={query}
            placeholder="Buscar comando ou skill"
            aria-label="Buscar comando"
            enterKeyHint="go"
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && shown[0]) onPick(shown[0]);
              if (e.key === "Escape") onClose();
            }}
          />
          <button type="button" className="p-icon-btn" aria-label="Fechar" onClick={onClose}>
            <X size={20} />
          </button>
        </div>
        <div className="p-cmds__list">
          {list == null && !err && (
            <p className="p-cmds__empty">
              <Loader2 size={18} className="p-spin" /> Buscando os comandos…
            </p>
          )}
          {err && <p className="p-note p-note--err">{err}</p>}
          {list != null && shown.length === 0 && <p className="p-cmds__empty">Nenhum comando com “{query}”.</p>}
          {shown.map((c) => (
            <button key={c.name} type="button" className="p-cmds__item" onClick={() => onPick(c)}>
              <span className="p-cmds__name">
                {c.name}
                {c.hint && <span className="p-cmds__hint"> {c.hint}</span>}
              </span>
              <span className="p-cmds__desc">{c.desc}</span>
              {c.source !== "builtin" && <span className="p-cmds__src">{SOURCE_LABEL[c.source]}</span>}
            </button>
          ))}
        </div>
        <div className="p-menu__hint">Os que abrem uma lista vão na hora; os outros vão para o campo, para completar e enviar.</div>
      </div>
    </>
  );
}

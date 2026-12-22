import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { OwnMessage } from "@/lib/chatIndex";

// Índice das suas mensagens (estilo Fluido): a lista abre sob a barrinha do chat. Setas andam, Enter vai até a
// mensagem, Esc fecha; o foco volta para onde estava.

export function ChatIndex({
  msgs,
  current,
  hasOlder,
  keys,
  onPick,
  onOlder,
  onClose,
}: {
  msgs: OwnMessage[];
  current: number;
  hasOlder: boolean;
  /** os atalhos de anterior e próxima, para a dica */
  keys: string;
  onPick: (id: string) => void;
  onOlder: () => Promise<void>;
  onClose: (restoreFocus: boolean) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState(() => msgs[current]?.id ?? ""); // o item com o foco do teclado
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const row = (id: string) => list.current?.querySelector<HTMLElement>(`[data-id="${CSS.escape(id)}"]`);

  useLayoutEffect(() => {
    const el = row(at);
    if (el) {
      el.scrollIntoView({ block: "center" });
      el.focus({ preventScroll: true });
    } else box.current?.focus({ preventScroll: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const down = (e: PointerEvent) => {
      const t = e.target as Element;
      if (!box.current?.contains(t) && !t.closest?.("[data-chat-index]")) close.current(false);
    };
    document.addEventListener("pointerdown", down, true);
    return () => document.removeEventListener("pointerdown", down, true);
  }, []);

  // as antigas entram em cima: a lista continua no mesmo ponto
  const height = useRef(0);
  const firstId = msgs[0]?.id;
  useLayoutEffect(() => {
    const el = list.current;
    if (!el) return;
    if (height.current) el.scrollTop += el.scrollHeight - height.current;
    height.current = 0;
  }, [firstId]);
  const older = () => {
    if (loading) return;
    setLoading(true);
    setError("");
    height.current = list.current?.scrollHeight ?? 0;
    onOlder()
      .catch(() => {
        height.current = 0;
        setError("Não consegui carregar. Tente de novo.");
      })
      .finally(() => setLoading(false));
  };

  const go = (i: number) => {
    const m = msgs[Math.max(0, Math.min(msgs.length - 1, i))];
    if (!m) return;
    setAt(m.id);
    const el = row(m.id);
    el?.focus({ preventScroll: true });
    el?.scrollIntoView({ block: "nearest" });
  };
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation(); // o painel Mudanças também fecha com Esc
      onClose(true);
      return;
    }
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const i = msgs.findIndex((m) => m.id === at);
    const to = e.key === "ArrowDown" ? i + 1 : e.key === "ArrowUp" ? i - 1 : e.key === "PageDown" ? i + 8 : e.key === "PageUp" ? i - 8 : e.key === "Home" ? 0 : e.key === "End" ? msgs.length - 1 : null;
    if (to === null) return;
    e.preventDefault();
    e.stopPropagation();
    go(to);
  };

  const tabStop = msgs.some((m) => m.id === at) ? at : msgs[0]?.id;
  return (
    <div ref={box} className="bc-index" role="dialog" aria-label="Suas mensagens" tabIndex={-1} onKeyDown={onKey}>
      <div className="bc-index-head">
        <b>Suas mensagens</b>
        <span>{keys}</span>
      </div>
      <div ref={list} className="bc-index-list">
        {hasOlder && (
          <div className="bc-index-older">
            <span>Há mensagens mais antigas que não estão carregadas.</span>
            <button type="button" aria-disabled={loading} onClick={older}>
              {loading ? "Carregando…" : "Carregar mais antigas"}
            </button>
            {error && <span role="alert">{error}</span>}
          </div>
        )}
        {msgs.length === 0 && <p className="bc-index-empty">{hasOlder ? "Nenhuma mensagem sua no trecho carregado." : "Nenhuma mensagem sua ainda."}</p>}
        {msgs.map((m, i) => (
          <div key={m.id}>
            {m.day && m.day !== msgs[i - 1]?.day && <div className="bc-index-day">{m.day}</div>}
            <button type="button" className="bc-index-item" data-id={m.id} tabIndex={m.id === tabStop ? 0 : -1} aria-current={i === current ? "location" : undefined} title={m.text} onFocus={() => setAt(m.id)} onClick={() => onPick(m.id)}>
              <span className="bc-index-text">{m.text}</span>
              <span className="bc-index-time">{m.time}</span>
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}

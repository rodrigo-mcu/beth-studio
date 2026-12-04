import { useRef, type KeyboardEvent as RKeyboardEvent, type PointerEvent as RPointerEvent } from "react";
import { Columns2, MessageSquare, SquareTerminal } from "lucide-react";
import { MODE_LABEL, type ChatMode } from "@/lib/chat";
import { clampSplitPct, SPLIT_DEFAULT, shouldStack } from "@/lib/chatView";
import { useEffect, useState } from "react";

// Controle visível de três posições da barra do terminal: Só terminal | Chat | Os dois.
// O atalho (Ctrl+Shift+K por padrão) continua alternando terminal e chat.

const OPTIONS: { mode: ChatMode; Icon: typeof MessageSquare; tip: string }[] = [
  { mode: "terminal", Icon: SquareTerminal, tip: "Só terminal: o terminal ocupa tudo" },
  { mode: "chat", Icon: MessageSquare, tip: "Chat: a conversa do agente no lugar do terminal" },
  { mode: "both", Icon: Columns2, tip: "Os dois: terminal e chat do mesmo agente lado a lado" },
];

export function ChatModeSwitch({ mode, onMode }: { mode: ChatMode; onMode: (m: ChatMode) => void }) {
  const move = (e: RKeyboardEvent, i: number) => {
    const d = e.key === "ArrowRight" || e.key === "ArrowDown" ? 1 : e.key === "ArrowLeft" || e.key === "ArrowUp" ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    onMode(OPTIONS[(i + d + OPTIONS.length) % OPTIONS.length].mode);
  };
  return (
    <div className="bc-seg" role="radiogroup" aria-label="Visão do agente" data-no-drag>
      {OPTIONS.map(({ mode: m, Icon, tip }, i) => (
        <button
          key={m}
          type="button"
          role="radio"
          aria-checked={mode === m}
          aria-label={MODE_LABEL[m]}
          tabIndex={mode === m ? 0 : -1}
          title={`${tip}. Ctrl+Shift+K alterna terminal e chat.`}
          onClick={() => onMode(m)}
          onKeyDown={(e) => move(e, i)}
        >
          <Icon size={14} />
        </button>
      ))}
    </div>
  );
}

const KEY = "bethstudio-chat-split";

function loadPct(): number {
  try {
    return clampSplitPct(Number(localStorage.getItem(KEY)), 0);
  } catch {
    return SPLIT_DEFAULT;
  }
}

/**
 * "Os dois": largura do chat (arrastando o divisor; lembrada) e empilhamento quando a área é estreita.
 * Duplo clique no divisor volta ao padrão.
 */
export function useChatSplit(active: boolean) {
  const boxRef = useRef<HTMLDivElement>(null);
  const [pct, setPct] = useState(loadPct);
  const [stacked, setStacked] = useState(false);
  const [dragging, setDragging] = useState(false);
  const pctRef = useRef(pct);
  pctRef.current = pct;

  useEffect(() => {
    const el = boxRef.current;
    if (!active || !el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => setStacked(shouldStack(el.clientWidth)));
    ro.observe(el);
    setStacked(shouldStack(el.clientWidth));
    return () => ro.disconnect();
  }, [active]);

  const save = (v: number) => {
    try {
      localStorage.setItem(KEY, String(v));
    } catch {
      /* sem armazenamento: vale só nesta sessão */
    }
  };

  const onPointerDown = (e: RPointerEvent<HTMLDivElement>) => {
    const box = boxRef.current;
    if (!box) return;
    e.preventDefault();
    const target = e.currentTarget;
    target.setPointerCapture(e.pointerId);
    setDragging(true);
    const move = (ev: PointerEvent) => {
      const r = box.getBoundingClientRect();
      const v = stacked ? ((r.bottom - ev.clientY) / r.height) * 100 : ((r.right - ev.clientX) / r.width) * 100;
      setPct(clampSplitPct(v, r.width));
    };
    const up = () => {
      target.removeEventListener("pointermove", move);
      target.removeEventListener("pointerup", up);
      target.removeEventListener("pointercancel", up);
      setDragging(false);
      save(pctRef.current);
    };
    target.addEventListener("pointermove", move);
    target.addEventListener("pointerup", up);
    target.addEventListener("pointercancel", up);
  };

  const onKeyDown = (e: RKeyboardEvent<HTMLDivElement>) => {
    const grow = stacked ? "ArrowUp" : "ArrowLeft";
    const shrink = stacked ? "ArrowDown" : "ArrowRight";
    if (e.key !== grow && e.key !== shrink) return;
    e.preventDefault();
    const v = clampSplitPct(pctRef.current + (e.key === grow ? 3 : -3), 0);
    setPct(v);
    save(v);
  };

  return {
    boxRef,
    pct,
    stacked,
    dragging,
    dividerProps: {
      role: "separator" as const,
      "aria-orientation": (stacked ? "horizontal" : "vertical") as "horizontal" | "vertical",
      "aria-label": "Largura do chat (arraste ou use as setas)",
      "aria-valuenow": Math.round(pct),
      tabIndex: 0,
      "data-dir": stacked ? "row" : "col",
      "data-drag": dragging || undefined,
      onPointerDown,
      onKeyDown,
      onDoubleClick: () => {
        setPct(SPLIT_DEFAULT);
        save(SPLIT_DEFAULT);
      },
    },
  };
}

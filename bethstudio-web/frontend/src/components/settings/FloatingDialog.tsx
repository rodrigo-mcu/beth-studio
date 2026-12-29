import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent as RPointerEvent, type ReactNode } from "react";
import { Maximize2, Minimize2, X } from "lucide-react";
import { loadSettingsMax, looseRect, maximizedTop, saveSettingsMax } from "@/lib/panelRect";
import { cn } from "@/lib/utils";
import { isFrameless, isMacTitlebar } from "@/lib/windowFrame";

/**
 * A janela de Configurações: abre centralizada, com o fundo escuro. Arrastada pela barra do título,
 * vira janela solta: o fundo some e o que está atrás volta a responder, para ver o efeito de cada
 * ajuste. Duplo clique na barra devolve ao centro. A posição não é guardada.
 *
 * Solta, ela usa left/top (nunca transform): os menus e diálogos abertos de dentro são position:fixed
 * e têm de continuar medidos pela tela inteira.
 *
 * `maximizable`: botão (e duplo clique na barra) que faz a janela ocupar o Studio; lembrado neste PC.
 *
 * `place`: nasce solta, sem fundo escuro, no lugar que ela devolve para o tamanho dado (janela do Responder).
 */
export function FloatingDialog({ title, icon, className, onClose, place, maximizable, children }: { title: string; icon?: ReactNode; className?: string; onClose: () => void; place?: (w: number, h: number) => { x: number; y: number }; maximizable?: boolean; children: ReactNode }) {
  const [pos, setPos] = useState<{ x: number; y: number } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const endDrag = useRef<(() => void) | null>(null);
  const [max, setMax] = useState(() => !!maximizable && loadSettingsMax(() => localStorage));
  const loose = !max && (pos !== null || !!place);
  const toggleMax = () => {
    saveSettingsMax(() => localStorage, !max);
    setPos(null); // restaurada, volta ao centro
    setMax(!max);
  };
  const reset = () => {
    const el = box.current;
    const p = place && el ? place(el.offsetWidth, el.offsetHeight) : null;
    setPos(p && el ? inReach(el, p.x, p.y) : null);
  };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useLayoutEffect(reset, []);

  useEffect(() => () => endDrag.current?.(), []);

  // o Studio mudou de tamanho: a barra do título volta ao alcance
  useEffect(() => {
    if (!loose) return;
    const onResize = () => {
      const el = box.current;
      if (el) setPos((p) => p && inReach(el, p.x, p.y));
    };
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, [loose]);

  const startDrag = (e: RPointerEvent<HTMLDivElement>) => {
    const el = box.current;
    if (!el || max || e.button !== 0 || (e.target as Element).closest("button")) return;
    const bar = e.currentTarget;
    const { pointerId, clientX, clientY } = e;
    const from = el.getBoundingClientRect();
    let last: { x: number; y: number } | null = null;
    bar.setPointerCapture(pointerId);
    const move = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return;
      const dx = ev.clientX - clientX;
      const dy = ev.clientY - clientY;
      if (!last && Math.abs(dx) + Math.abs(dy) < 4) return; // um clique não solta a janela
      last = inReach(el, from.left + dx, from.top + dy);
      setPos(last);
    };
    const end = () => {
      bar.removeEventListener("pointermove", move);
      bar.removeEventListener("pointerup", end);
      bar.removeEventListener("pointercancel", end);
      bar.removeEventListener("lostpointercapture", end);
      endDrag.current = null;
    };
    endDrag.current = end;
    bar.addEventListener("pointermove", move);
    bar.addEventListener("pointerup", end);
    bar.addEventListener("pointercancel", end);
    bar.addEventListener("lostpointercapture", end);
  };

  return (
    <div
      className={cn("bt-modal fixed inset-0 flex items-start justify-center pt-[5vh]", loose ? "bt-modal--loose z-[56]" : "z-[80] bg-black/50 backdrop-blur-xl", max && "bt-modal--max")}
      style={max ? { top: maximizedTop(isFrameless(), isMacTitlebar()) } : undefined}
      onMouseDown={loose ? undefined : onClose}
    >
      <div
        ref={box}
        className={cn("bt-dialog", className)}
        role="dialog"
        aria-modal={loose ? undefined : true}
        aria-label={title}
        // com o foco nela, Esc fecha mesmo depois de um clique num espaço vazio
        tabIndex={-1}
        style={max ? undefined : pos ? { position: "fixed", left: pos.x, top: pos.y } : place ? { position: "fixed", opacity: 0 } /* invisível, mas já aceita o foco */ : undefined}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => e.key === "Escape" && onClose()}
      >
        <div
          className={cn("bt-settings__chrome touch-none select-none", !max && "cursor-grab active:cursor-grabbing")}
          title={maximizable ? (max ? "Duplo clique restaura" : "Arraste para mover · duplo clique maximiza") : loose ? "Arraste para mover · duplo clique volta ao lugar" : "Arraste para mover"}
          onPointerDown={startDrag}
          onDoubleClick={(e) => !(e.target as Element).closest("button") && (maximizable ? toggleMax() : reset())}
        >
          {icon}
          <div className="bt-settings__chrome-title">{title}</div>
          {maximizable && (
            <button type="button" className="bt-settings__chrome-close" title={max ? "Restaurar" : "Maximizar"} aria-label={max ? "Restaurar" : "Maximizar"} onClick={toggleMax}>
              {max ? <Minimize2 size={14} /> : <Maximize2 size={14} />}
            </button>
          )}
          <button type="button" className="bt-settings__chrome-close" title="Fechar" aria-label="Fechar" onClick={onClose}>
            <X size={15} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

function inReach(el: HTMLElement, x: number, y: number) {
  const r = looseRect({ x, y, w: el.offsetWidth, h: el.offsetHeight }, window.innerWidth, window.innerHeight);
  return { x: r.x, y: r.y };
}

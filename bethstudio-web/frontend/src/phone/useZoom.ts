import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { fitImage, isDoubleTap, loadTextZoom, pinchZoom, pointIn, saveTextZoom, scrollBy, stepZoom, toggleZoom, ZOOM, type Point, type Tap, type ZoomKind } from "./zoom";

// Zoom do visualizador de arquivos: pinça, toque duplo e botões. `view` é a tela inteira do
// visualizador (a pinça vale nela toda) e `main` é a área que rola.

/** Guarda o que está em `p` e devolve quanto rolar para isso ficar em `q`. */
type Anchor = (q: Point) => Point;

/** Primeira letra visível a partir do ponto. */
function letterAt(main: HTMLElement, p: Point): Range | null {
  // Safari e Chrome; onde não houver, vale a proporção do texto
  const r = document.caretRangeFromPoint?.(p.x, p.y);
  const node = r?.startContainer;
  if (!r || !node || node.nodeType !== Node.TEXT_NODE || !main.contains(node)) return null;
  const text = node.textContent ?? "";
  const i = text.slice(r.startOffset, r.startOffset + 400).search(/\S/);
  const at = i >= 0 ? r.startOffset + i : text.trimEnd().length - 1;
  if (at < 0) return null;
  r.setStart(node, at);
  r.setEnd(node, at + 1);
  return r;
}

function anchorAt(kind: ZoomKind, main: HTMLElement, p: Point): Anchor | null {
  if (kind === "text") {
    const letter = letterAt(main, p);
    if (letter) {
      const off = letter.getBoundingClientRect().top - p.y;
      return (q) => ({ x: 0, y: letter.getBoundingClientRect().top - off - q.y });
    }
  }
  let el: Element | null = main.firstElementChild;
  if (kind === "pdf") {
    const pages = [...main.querySelectorAll(".pf-page")];
    el = pages.find((x) => x.getBoundingClientRect().bottom >= p.y) ?? pages[pages.length - 1] ?? null;
  }
  if (!el) return null;
  const box = el;
  const at = pointIn(box.getBoundingClientRect(), p);
  return (q) => scrollBy(box.getBoundingClientRect(), at, q);
}

export function useZoom(view: RefObject<HTMLElement>, main: RefObject<HTMLElement>, kind: ZoomKind | null) {
  /** o que a tela mostra agora, também no meio da pinça */
  const [now, setNow] = useState(100);
  /** o valor depois de soltar: é com ele que o PDF redesenha */
  const [settled, setSettled] = useState(100);
  const cur = useRef(100);

  const apply = useCallback(
    (z: number) => {
      const el = main.current;
      if (!el) return;
      cur.current = z;
      el.style.setProperty(kind === "text" ? "--chat-scale" : "--pf-zoom", String(z / 100));
      const img = kind === "image" ? el.querySelector<HTMLImageElement>(".pf-img") : null;
      const size = img && fitImage(img.naturalWidth, img.naturalHeight, el.offsetWidth, el.offsetHeight, z);
      if (img && size) Object.assign(img.style, { width: `${size.w}px`, height: `${size.h}px`, maxWidth: "none", maxHeight: "none" });
    },
    [main, kind],
  );

  const move = useCallback(
    (z: number, anchor: Anchor | null, to: Point) => {
      apply(z);
      const el = main.current;
      if (el && anchor) {
        const d = anchor(to);
        el.scrollLeft += d.x;
        el.scrollTop += d.y;
      }
      setNow(Math.round(z));
    },
    [apply, main],
  );

  const settle = useCallback(() => {
    const z = (cur.current = Math.round(cur.current));
    setSettled(z);
    if (kind === "text") saveTextZoom(z);
  }, [kind]);

  const jump = useCallback(
    (z: number, p: Point) => {
      const el = main.current;
      if (!el || !kind) return;
      move(z, anchorAt(kind, el, p), p);
      settle();
    },
    [main, kind, move, settle],
  );

  /** Botões: o texto segura a primeira linha da tela; imagem e PDF, o centro. */
  const go = (z: number) => {
    const r = main.current?.getBoundingClientRect();
    if (r) jump(z, kind === "text" ? { x: r.left + 16, y: r.top + 12 } : { x: r.left + r.width / 2, y: r.top + r.height / 2 });
  };

  const refit = useCallback(() => apply(cur.current), [apply]);

  useLayoutEffect(() => {
    if (!kind) return;
    const z = kind === "text" ? loadTextZoom() : 100;
    apply(z);
    setNow(z);
    setSettled(z);
    if (kind !== "image" || !main.current) return;
    const ro = new ResizeObserver(refit); // celular virado
    ro.observe(main.current);
    return () => ro.disconnect();
  }, [kind, apply, refit, main]);

  useEffect(() => {
    const el = view.current;
    if (!el) return;
    let pinch: { d0: number; z0: number; anchor: Anchor | null } | null = null;
    let next: { z: number; p: Point } | null = null;
    let raf = 0;
    let down: Tap | null = null;
    let last: Tap | null = null;

    const fingers = ({ touches: [a, b] }: TouchEvent) => ({
      d: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY),
      p: { x: (a.clientX + b.clientX) / 2, y: (a.clientY + b.clientY) / 2 },
    });
    const stop = (e: Event) => e.cancelable && e.preventDefault();
    const draw = () => {
      cancelAnimationFrame(raf);
      raf = 0;
      if (next && pinch) move(next.z, pinch.anchor, next.p);
      next = null;
    };
    const finish = () => {
      if (!pinch) return;
      draw();
      pinch = null;
      settle();
    };

    const onStart = (e: TouchEvent) => {
      const t = e.touches[0];
      down = e.touches.length === 1 ? { x: t.clientX, y: t.clientY, t: e.timeStamp } : null;
      if (e.touches.length < 2) return;
      last = null;
      stop(e);
      finish(); // terceiro dedo: recomeça daqui
      if (!kind || !main.current) return;
      const { d, p } = fingers(e);
      pinch = { d0: d, z0: cur.current, anchor: anchorAt(kind, main.current, p) };
    };
    const onMove = (e: TouchEvent) => {
      if (e.touches.length < 2) return; // um dedo: rolagem normal
      stop(e);
      if (!pinch || !kind) return;
      const { d, p } = fingers(e);
      next = { z: pinchZoom(pinch.z0, pinch.d0, d, ZOOM[kind]), p };
      raf ||= requestAnimationFrame(draw);
    };
    const onEnd = (e: TouchEvent) => {
      if (e.touches.length < 2) finish();
      const t = e.changedTouches[0];
      const tap = { x: t.clientX, y: t.clientY, t: e.timeStamp };
      const quick = down && e.touches.length === 0 && tap.t - down.t < 300 && Math.hypot(tap.x - down.x, tap.y - down.y) < 10;
      down = null;
      if (kind !== "image" || !quick || !main.current?.contains(e.target as Node)) {
        last = null;
      } else if (isDoubleTap(last, tap)) {
        last = null;
        stop(e); // sem o dblclick que viria depois
        jump(toggleZoom(cur.current), tap);
      } else last = tap;
    };
    const onCancel = () => {
      finish();
      down = last = null;
    };
    const onDouble = (e: MouseEvent) => {
      if (kind === "image" && main.current?.contains(e.target as Node)) jump(toggleZoom(cur.current), { x: e.clientX, y: e.clientY });
    };

    // passive:false: sem isso o preventDefault não vale. O iPhone ignora maximum-scale, e os
    // eventos gesture* são o zoom da página dele.
    const opts = { passive: false };
    el.addEventListener("touchstart", onStart, opts);
    el.addEventListener("touchmove", onMove, opts);
    el.addEventListener("touchend", onEnd, opts);
    el.addEventListener("touchcancel", onCancel);
    el.addEventListener("dblclick", onDouble);
    el.addEventListener("gesturestart", stop, opts);
    el.addEventListener("gesturechange", stop, opts);
    return () => {
      cancelAnimationFrame(raf);
      el.removeEventListener("touchstart", onStart);
      el.removeEventListener("touchmove", onMove);
      el.removeEventListener("touchend", onEnd);
      el.removeEventListener("touchcancel", onCancel);
      el.removeEventListener("dblclick", onDouble);
      el.removeEventListener("gesturestart", stop);
      el.removeEventListener("gesturechange", stop);
    };
  }, [view, main, kind, move, settle, jump]);

  const range = kind && ZOOM[kind];
  return {
    now,
    settled,
    refit,
    reset: () => go(100),
    step: (dir: 1 | -1) => range && go(stepZoom(cur.current, range, dir)),
    canShrink: !!range && now > range.min,
    canGrow: !!range && now < range.max,
  };
}

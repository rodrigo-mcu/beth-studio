import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import { changedRange, gutterDigits, lineAt, lineStarts, splitLines, topsFromHeights, visibleRange } from "@/lib/lineNumbers";

// Texto puro do painel de arquivo (Notas, .md no fonte) com números de linha
// numa calha à esquerda. Com quebra de linha ligada, a altura de cada linha
// lógica vem de um espelho oculto com a mesma fonte e largura do texto; ao
// digitar, só as linhas alteradas são medidas de novo.

const LINE_HEIGHT = 1.5; // o mesmo que o texto herdava do body

type Layout = { tops: number[]; lh: number; total: number };

function useLineLayout(lines: string[], wrap: boolean, fontPx: number, targetRef: React.RefObject<HTMLElement>): Layout {
  const [layout, setLayout] = useState<Layout>({ tops: [0], lh: fontPx * LINE_HEIGHT, total: fontPx * LINE_HEIGHT });
  const mirror = useRef<HTMLDivElement | null>(null);
  const heights = useRef<number[]>([]);
  const prevLines = useRef<string[]>([]);
  const styleKey = useRef("");
  const linesRef = useRef(lines);
  linesRef.current = lines;

  const measure = useCallback(
    (forceFull: boolean) => {
      const el = targetRef.current;
      if (!el) return;
      const cs = getComputedStyle(el);
      const lh = parseFloat(cs.lineHeight) || fontPx * LINE_HEIGHT;
      const cur = linesRef.current;
      if (!wrap) {
        mirror.current?.remove();
        mirror.current = null;
        styleKey.current = "";
        const tops = cur.map((_, i) => i * lh);
        setLayout({ tops, lh, total: cur.length * lh });
        return;
      }
      const padX = parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight);
      const width = Math.max(1, el.clientWidth - padX);
      const key = [cs.fontFamily, cs.fontSize, cs.lineHeight, cs.letterSpacing, cs.tabSize, cs.overflowWrap, cs.wordBreak, width].join("|");
      let m = mirror.current;
      if (!m) {
        m = document.createElement("div");
        m.setAttribute("aria-hidden", "true");
        m.style.cssText = "position:absolute;left:-100000px;top:0;visibility:hidden;pointer-events:none;white-space:pre-wrap;padding:0;margin:0;border:0;";
        document.body.appendChild(m);
        mirror.current = m;
      }
      const line = (t: string) => {
        const d = document.createElement("div");
        d.textContent = t === "" ? " " : t;
        return d;
      };
      if (forceFull || key !== styleKey.current) {
        styleKey.current = key;
        Object.assign(m.style, {
          width: `${width}px`,
          fontFamily: cs.fontFamily,
          fontSize: cs.fontSize,
          fontWeight: cs.fontWeight,
          lineHeight: cs.lineHeight,
          letterSpacing: cs.letterSpacing,
          tabSize: cs.tabSize,
          overflowWrap: cs.overflowWrap,
          wordBreak: cs.wordBreak,
        });
        m.replaceChildren(...cur.map(line));
        const kids = m.children;
        heights.current = cur.map((_, i) => (kids[i] as HTMLElement).offsetHeight);
      } else {
        const { start, endPrev, endNext } = changedRange(prevLines.current, cur);
        if (start === endPrev && start === endNext) {
          prevLines.current = cur;
          return;
        }
        for (let i = endPrev - 1; i >= start; i--) m.children[i]?.remove();
        const fresh = cur.slice(start, endNext).map(line);
        const ref = m.children[start] ?? null;
        for (const d of fresh) m.insertBefore(d, ref);
        heights.current.splice(start, endPrev - start, ...fresh.map((d) => d.offsetHeight));
      }
      prevLines.current = cur;
      const tops = topsFromHeights(heights.current);
      const n = tops.length;
      setLayout({ tops, lh, total: n ? tops[n - 1] + heights.current[n - 1] : lh });
    },
    [wrap, fontPx, targetRef],
  );

  useLayoutEffect(() => measure(true), [measure]);
  useLayoutEffect(() => measure(false), [lines, measure]);

  useEffect(() => {
    const el = targetRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let w = el.clientWidth;
    const ro = new ResizeObserver(() => {
      if (el.clientWidth === w) return;
      w = el.clientWidth;
      measure(false); // a largura mudou: a chave de estilo força medir tudo
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [measure, targetRef]);

  useEffect(
    () => () => {
      mirror.current?.remove();
      mirror.current = null;
    },
    [],
  );
  return layout;
}

function Gutter({
  layout,
  count,
  active,
  fontPx,
  padTop,
  scrollTop,
  viewH,
}: {
  layout: Layout;
  count: number;
  active: number;
  fontPx: number;
  padTop: number;
  scrollTop?: number;
  viewH?: number;
}) {
  const { tops, lh, total } = layout;
  const n = Math.min(count, tops.length);
  const [first, end] =
    scrollTop === undefined || viewH === undefined ? [0, n] : visibleRange(tops, scrollTop - padTop - lh, scrollTop - padTop + viewH + lh);
  const last = Math.min(end, n);
  const items = [];
  for (let i = first; i < last; i++) {
    items.push(
      <div
        key={i}
        className={cn("absolute right-0 pr-2", i === active ? "text-text-1" : "text-text-3")}
        style={{ top: padTop + tops[i], height: lh }}
      >
        {i + 1}
      </div>,
    );
  }
  return (
    <div
      aria-hidden
      className="relative shrink-0 select-none overflow-hidden border-r border-border text-right font-mono"
      style={{ width: `calc(${gutterDigits(count)}ch + 16px)`, fontSize: fontPx, lineHeight: LINE_HEIGHT }}
    >
      <div className="absolute inset-x-0 top-0" style={{ height: padTop * 2 + total, transform: scrollTop ? `translateY(${-scrollTop}px)` : undefined }}>
        {items}
      </div>
    </div>
  );
}

/** Edição de texto puro com números de linha (linha do cursor em destaque). */
export function NumberedEditor({
  value,
  onChange,
  wrap,
  fontPx,
  label,
  textareaRef,
}: {
  value: string;
  onChange: (v: string) => void;
  wrap: boolean;
  fontPx: number;
  label: string;
  textareaRef: React.RefObject<HTMLTextAreaElement>;
}) {
  const lines = useMemo(() => splitLines(value), [value]);
  const starts = useMemo(() => lineStarts(value), [value]);
  const layout = useLineLayout(lines, wrap, fontPx, textareaRef);
  const [scroll, setScroll] = useState({ top: 0, h: 0 });
  const [caret, setCaret] = useState(0);
  const sync = useCallback(() => {
    const ta = textareaRef.current;
    if (!ta) return;
    setScroll((s) => (s.top === ta.scrollTop && s.h === ta.clientHeight ? s : { top: ta.scrollTop, h: ta.clientHeight }));
    setCaret(ta.selectionStart);
  }, [textareaRef]);
  useLayoutEffect(sync, [sync, value, layout]);

  return (
    <div className="absolute inset-0 flex">
      <Gutter
        layout={layout}
        count={lines.length}
        active={lineAt(starts, caret)}
        fontPx={fontPx}
        padTop={12}
        scrollTop={scroll.top}
        viewH={scroll.h}
      />
      <textarea
        ref={textareaRef}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onScroll={sync}
        onSelect={sync}
        spellCheck={false}
        wrap={wrap ? "soft" : "off"}
        className="h-full min-w-0 flex-1 resize-none bg-transparent p-3 font-mono text-text-1 outline-none"
        style={{ fontSize: fontPx, lineHeight: LINE_HEIGHT }}
        aria-label={label}
      />
    </div>
  );
}

/** Leitura de texto puro com números de linha (rola com o painel). */
export function NumberedView({ value, wrap, fontPx }: { value: string; wrap: boolean; fontPx: number }) {
  const lines = useMemo(() => splitLines(value), [value]);
  const preRef = useRef<HTMLPreElement>(null);
  const layout = useLineLayout(lines, wrap, fontPx, preRef);
  return (
    <div className="flex">
      <Gutter layout={layout} count={lines.length} active={-1} fontPx={fontPx} padTop={0} />
      <pre
        ref={preRef}
        data-bt-text
        className={cn("min-w-0 flex-1 pl-3 font-mono text-text-1", wrap ? "whitespace-pre-wrap break-words" : "whitespace-pre")}
        style={{ fontSize: fontPx, lineHeight: LINE_HEIGHT }}
      >
        {value}
      </pre>
    </div>
  );
}

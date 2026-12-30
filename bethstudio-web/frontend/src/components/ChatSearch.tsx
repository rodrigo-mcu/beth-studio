import { createContext, useEffect, useRef, type RefObject } from "react";
import { ChevronDown, ChevronUp, X } from "lucide-react";
import { hitLabel, matchRanges, type Hit } from "@/lib/chatSearch";

// Ctrl+F do chat: a barra do topo e a marcação dos resultados. A marcação usa a "CSS Custom Highlight API"
// (não mexe no DOM: o React segue dono do texto) e só existe enquanto a busca está aberta.

export interface SearchState {
  query: string;
  active: Hit | null;
}
export const SearchCtx = createContext<SearchState>({ query: "", active: null });

type HL = { set(name: string, h: unknown): void; delete(name: string): void };
const registry = (): HL | null => (typeof CSS !== "undefined" ? ((CSS as unknown as { highlights?: HL }).highlights ?? null) : null);

const TEXT_SEL = ".bc-utext, .bc-md, .bc-chip-arg";

function textNodes(root: Element): Text[] {
  const out: Text[] = [];
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (n) => ((n.parentElement?.closest(TEXT_SEL) && !n.parentElement.closest("[data-bc-ui]") && n.nodeValue?.trim()) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_REJECT),
  });
  for (let n = w.nextNode(); n; n = w.nextNode()) out.push(n as Text);
  return out;
}

function rangesIn(nodes: Text[], query: string): Range[] {
  const rs: Range[] = [];
  for (const n of nodes) {
    for (const [a, b] of matchRanges(n.data, query)) {
      const r = document.createRange();
      r.setStart(n, a);
      r.setEnd(n, b);
      rs.push(r);
    }
  }
  return rs;
}

/** O elemento do resultado ativo: o chip da ação, ou a mensagem pela chave. */
function activeEl(root: Element, active: Hit): Element | null {
  if (active.block) return root.querySelector("[data-hit-block]");
  const esc = active.key.replace(/["\\]/g, (c) => "\\" + c);
  return root.querySelector(`[data-seg="${esc}"]`);
}

/** Marca todos os resultados e destaca o ativo; rola até o ativo quando ele muda. Limpa ao fechar. */
export function useSearchMarks(rootRef: RefObject<HTMLElement | null>, open: boolean, query: string, active: Hit | null, version: unknown) {
  const scrolled = useRef("");
  useEffect(() => {
    const reg = registry();
    const clear = () => {
      reg?.delete("bc-hit");
      reg?.delete("bc-hit-now");
    };
    const root = rootRef.current;
    if (!open || !query.trim() || !root) {
      clear();
      scrolled.current = "";
      return clear;
    }
    let raf = 0;
    let tries = 0;
    const run = () => {
      const all = rangesIn(textNodes(root), query);
      let now: Range | null = null;
      if (active) {
        const el = activeEl(root, active);
        if (el) {
          const mine = rangesIn(textNodes(el), query);
          now = mine[Math.min(active.ordinal, Math.max(0, mine.length - 1))] ?? null; // sem trecho no DOM: ao menos leva até o elemento
          const id = `${active.key}#${active.ordinal}#${query}`;
          if (scrolled.current !== id) {
            scrolled.current = id;
            (now?.startContainer.parentElement ?? el).scrollIntoView({ block: "center" });
          }
        } else if (tries++ < 12) {
          raf = requestAnimationFrame(run); // a mensagem ainda não foi desenhada (janela, ação recolhida)
        }
      }
      if (reg && typeof Highlight !== "undefined") {
        reg.set("bc-hit", new Highlight(...all));
        if (now) reg.set("bc-hit-now", new Highlight(now));
        else reg.delete("bc-hit-now");
      }
    };
    raf = requestAnimationFrame(run);
    return () => {
      cancelAnimationFrame(raf);
      clear();
    };
  }, [rootRef, open, query, active, version]);
}

export function SearchBar({
  inputRef,
  query,
  onQuery,
  cur,
  total,
  partial,
  onStep,
  onClose,
}: {
  inputRef: RefObject<HTMLInputElement>;
  query: string;
  onQuery: (q: string) => void;
  cur: number;
  total: number;
  partial: boolean;
  onStep: (d: 1 | -1) => void;
  onClose: () => void;
}) {
  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [inputRef]);
  const label = hitLabel(cur, total, query);
  return (
    <div className="bc-search" role="search">
      <input
        ref={inputRef}
        value={query}
        aria-label="Buscar na conversa"
        placeholder="Buscar na conversa"
        onChange={(e) => onQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onStep(e.shiftKey ? -1 : 1);
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            onClose();
          }
        }}
      />
      <span className="bc-search-count" role="status">
        {label}
        {partial && label ? " · só o carregado" : ""}
      </span>
      <button type="button" aria-label="Anterior" title="Anterior (Shift+Enter)" disabled={total === 0} onClick={() => onStep(-1)}>
        <ChevronUp size={15} />
      </button>
      <button type="button" aria-label="Próximo" title="Próximo (Enter)" disabled={total === 0} onClick={() => onStep(1)}>
        <ChevronDown size={15} />
      </button>
      <button type="button" aria-label="Fechar a busca" title="Fechar (Esc)" onClick={onClose}>
        <X size={15} />
      </button>
    </div>
  );
}

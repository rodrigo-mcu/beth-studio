import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { openExternal } from "@/lib/links";
import { renderMarkdownSafe } from "@/lib/markdownSafe";
import { decorateCode } from "@/lib/chatView";
import { chatMediaPath, mediaKind } from "@/lib/chatImagePaths";
import { mediaSlots, type MediaSlot } from "@/lib/chatMediaSlots";
import type { PaneLinkCtx } from "@/lib/localFile";
import { Kept } from "@/lib/chatKept";
import { FOLD_LINES, foldLabel, mayFold, overflowsFold } from "@/lib/chatFold";
import { TextCache } from "@/lib/chatMemory";
import { KeepCtx, useKept } from "./ChatKeep";
import { MediaSlots } from "./ChatMedia";
import { SearchCtx } from "./ChatSearch";

// Texto das mensagens do chat, comum a todos os estilos.

/** O terminal da conversa, para achar as imagens, PDFs e mídias que o agente cita. Ausente = caminho não vira clique. */
export const ImagePathCtx = createContext<PaneLinkCtx | null>(null);

const rendered = new TextCache(6_000_000); // o markdown já convertido: voltar à aba não converte tudo de novo

const NO_SLOTS: MediaSlot[] = [];

// O clique num caminho de imagem ([data-bc-img]) é do ChatView, que tem o visualizador.
export function Markdown({ text, conn }: { text: string; conn: Connection }) {
  const paths = useContext(ImagePathCtx);
  const html = useMemo(
    () => rendered.get(text, paths ? JSON.stringify(paths) : "", () => decorateCode(renderMarkdownSafe(text, paths ? { media: (raw) => (chatMediaPath(raw, paths) ? mediaKind(raw) : null) } : {}))),
    [text, paths],
  );
  const inner = useMemo(() => ({ __html: html }), [html]);
  const box = useRef<HTMLDivElement>(null);
  const [slots, setSlots] = useState<MediaSlot[]>(NO_SLOTS);
  useLayoutEffect(() => setSlots(box.current && html.includes("bc-slot") ? mediaSlots(box.current) : NO_SLOTS), [html]);
  return (
    <>
      <div
        ref={box}
        className="md-view bc-md"
        onClick={(e) => {
          const t = e.target as Element;
          const copy = t.closest?.("[data-bc-copy]");
          if (copy) {
            const code = copy.closest(".bc-code")?.querySelector("pre")?.textContent ?? "";
            void copyText(code).then((ok) => {
              copy.textContent = ok ? "Copiado" : "Falhou";
              copy.setAttribute("data-state", ok ? "ok" : "fail"); // no Limpo o botão é um ícone: o texto só aparece agora
              window.setTimeout(() => {
                copy.textContent = "Copiar";
                copy.removeAttribute("data-state");
              }, 1400);
            });
            return;
          }
          if (t.closest?.("[data-local-href]")) {
            e.preventDefault(); // o chat não abre arquivos do disco por link do agente
            return;
          }
          const remote = t.closest?.(".md-remote-img");
          if (remote) {
            e.preventDefault();
            const u = remote.getAttribute("data-href");
            if (u) void openExternal(conn, u);
          }
        }}
        dangerouslySetInnerHTML={inner}
      />
      {slots.length > 0 && <MediaSlots slots={slots} />}
    </>
  );
}

const FOLD_LINE_PX = 22.5; // 14,5px x 1,55 (o .bc-root)
/** Onde a mensagem longa dobra. O estilo Margem dobra antes o pedido da pessoa; a altura em si é do CSS. */
export const FoldCtx = createContext({ lines: FOLD_LINES, linePx: FOLD_LINE_PX, more: "Ver mais" });

const overBefore = new Kept(4000); // passou da dobra na última medida: a mensagem já nasce dobrada, sem uma segunda passada

/** Mensagem longa: dobra em ~12 linhas com degradê e "Ver mais / Ver menos". A busca abre a que tem o resultado. `whole`: nasce inteira e não dobra. */
export function Foldable({ segKey, text, whole = false, children }: { segKey: string; text: string; whole?: boolean; children: React.ReactNode }) {
  const { active } = useContext(SearchCtx);
  const store = useContext(KeepCtx);
  const { lines, linePx, more } = useContext(FoldCtx);
  const [keepWhole] = useState(() => whole || store?.get("whole", [segKey]) === true); // a que já se leu inteira não encolhe depois
  useLayoutEffect(() => {
    if (keepWhole) store?.set("whole", [segKey], true);
  }, [store, keepWhole, segKey]);
  const may = !keepWhole && mayFold(text, lines);
  const [kept, setExp] = useKept("fold", [segKey]);
  const exp = kept ?? false;
  const [over, setOver] = useState(() => may && overBefore.get("fold", [segKey]) === true);
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!may || !el) {
      setOver(false);
      return;
    }
    const measure = () => {
      const v = overflowsFold(el.scrollHeight, linePx, lines);
      overBefore.set("fold", [segKey], v);
      setOver(v);
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [may, text, lines, linePx, segKey]);
  useEffect(() => {
    if (active && active.key === segKey) setExp(true);
  }, [active, segKey]);
  if (!may) return <>{children}</>;
  return (
    <>
      <div ref={ref} className="bc-fold" data-folded={(over && !exp) || undefined}>
        {children}
      </div>
      {over && (
        <button type="button" className="bc-fold-btn" aria-expanded={exp} onClick={() => setExp(!exp)}>
          {foldLabel(exp, more)}
        </button>
      )}
    </>
  );
}

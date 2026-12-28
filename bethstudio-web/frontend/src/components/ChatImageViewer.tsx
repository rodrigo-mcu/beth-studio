import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { ChevronLeft, ChevronRight, Copy, FolderOpen, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { imageName, stepIndex, type ChatImage } from "@/lib/chatImages";
import { localFileURL } from "@/lib/localFile";

// Visualizador de imagem do chat: sobreposição escura, imagem ajustada à tela. Esc, clique fora ou X fecham;
// as setas passam para a anterior/próxima imagem da conversa. Só arquivos locais: o caminho vai ao Go,
// que valida de novo (extensão, caminho absoluto, sem ".."). Imagem só citada (sem `src`) é lida
// quando aparece aqui, uma por vez.
export function ChatImageViewer({ conn, images, start, onClose }: { conn: Connection; images: ChatImage[]; start: number; onClose: () => void }) {
  const [i, setI] = useState(Math.min(Math.max(start, 0), images.length - 1));
  const [missing, setMissing] = useState(false);
  const [note, setNote] = useState("");
  const [read, setRead] = useState<{ of: ChatImage; src: string; path: string } | null>(null);
  const [why, setWhy] = useState("");
  const listed = images[i];
  const got = read && read.of === listed ? read : null;
  const cur = got ? { ...listed, src: got.src, path: got.path, name: imageName(got.path) } : listed;
  const n = images.length;

  useEffect(() => setMissing(false), [i]);
  useEffect(() => {
    if (!listed || listed.src) return;
    const stop = new AbortController();
    let made = "";
    void (async () => {
      let first = "";
      for (const path of listed.tries ?? []) {
        try {
          const { blob } = await conn.getBlob(localFileURL(path), stop.signal);
          if (stop.signal.aborted) return;
          made = URL.createObjectURL(blob);
          setRead({ of: listed, src: made, path });
          return;
        } catch (e) {
          if (stop.signal.aborted) return;
          first ||= e instanceof Error ? e.message : "";
        }
      }
      setWhy(first);
      setMissing(true);
    })();
    return () => {
      stop.abort();
      if (made) URL.revokeObjectURL(made);
      setRead(null);
      setWhy("");
    };
  }, [conn, listed]);
  useEffect(() => {
    if (!note) return;
    const t = window.setTimeout(() => setNote(""), 1600);
    return () => window.clearTimeout(t);
  }, [note]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowLeft" && n > 1) setI((v) => stepIndex(v, n, -1));
      else if (e.key === "ArrowRight" && n > 1) setI((v) => stepIndex(v, n, 1));
      else return;
      e.preventDefault();
      e.stopPropagation();
    };
    window.addEventListener("keydown", key, true);
    return () => window.removeEventListener("keydown", key, true);
  }, [n, onClose]);

  if (!cur) return null;
  const reveal = () => {
    if (!cur.path) return;
    conn.api("/api/local-file/reveal", { path: cur.path }).catch((e: Error) => setNote(e.message));
  };
  const copyPath = () => {
    if (!cur.path) return;
    void copyText(cur.path).then((ok) => setNote(ok ? "Caminho copiado" : "Não foi possível copiar"));
  };
  return createPortal(
    <div className="bc-viewer" role="dialog" aria-modal="true" aria-label="Imagem" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="bc-viewer-bar">
        <span className="bc-viewer-name" title={cur.path ?? cur.name}>
          {cur.name}
          {n > 1 && ` (${i + 1}/${n})`}
        </span>
        {cur.path && (
          <>
            <button type="button" onClick={reveal} title="Mostrar no Explorer">
              <FolderOpen size={14} aria-hidden /> Abrir no Explorer
            </button>
            <button type="button" onClick={copyPath} title="Copiar o caminho do arquivo">
              <Copy size={14} aria-hidden /> Copiar caminho
            </button>
          </>
        )}
        <button type="button" onClick={onClose} aria-label="Fechar" title="Fechar (Esc)">
          <X size={16} />
        </button>
      </div>
      {n > 1 && (
        <button type="button" className="bc-viewer-nav" data-side="prev" aria-label="Imagem anterior" onClick={() => setI(stepIndex(i, n, -1))}>
          <ChevronLeft size={26} />
        </button>
      )}
      {missing ? (
        <div className="bc-viewer-missing" title={why || undefined}>
          {/grande demais/.test(why) ? "Imagem grande demais para ver aqui" : "Imagem não encontrada"}
        </div>
      ) : !cur.src ? (
        <div className="bc-viewer-missing bc-viewer-wait" role="status">
          Abrindo a imagem…
        </div>
      ) : (
        <img key={cur.src} className="bc-viewer-img" src={cur.src} alt={cur.name} onError={() => setMissing(true)} />
      )}
      {n > 1 && (
        <button type="button" className="bc-viewer-nav" data-side="next" aria-label="Próxima imagem" onClick={() => setI(stepIndex(i, n, 1))}>
          <ChevronRight size={26} />
        </button>
      )}
      {note && (
        <div className="bc-viewer-note" role="status">
          {note}
        </div>
      )}
    </div>,
    document.body,
  );
}

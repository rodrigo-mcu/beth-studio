import { createContext, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ExternalLink, Eye, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { FileBook } from "@/lib/chatPaths";
import { imageName } from "@/lib/chatImages";
import { mediaKind } from "@/lib/chatImagePaths";
import { mediaBook, userMedia, type MediaInfo, type MediaSlot } from "@/lib/chatMediaSlots";
import { openExternal } from "@/lib/links";
import { localFileURL, type PaneLinkCtx } from "@/lib/localFile";

// PDF, imagem, áudio e vídeo citados na conversa: botão Abrir junto do caminho e miniatura da imagem.
// Quem diz se o arquivo existe e se é mesmo desse tipo é o Go (chat_files.go). A imagem abre no
// visualizador do chat (o clique é do ChatView); o resto, no programa padrão do PC. Endereço da
// internet só abre com o clique: nada é baixado para mostrar aqui.

interface MediaEnv {
  conn: Connection;
  book: FileBook;
  paths: PaneLinkCtx;
}
export const MediaCtx = createContext<MediaEnv | null>(null);
/** Muda quando chega mensagem: hora de procurar de novo o que faltava. */
const MediaRev = createContext(0);

export function MediaProvider({ conn, paths, rev, children }: { conn: Connection; paths: PaneLinkCtx | null; rev: number; children: ReactNode }) {
  const env = useMemo<MediaEnv | null>(
    () => paths && { conn, paths, book: mediaBook(conn, paths, (files) => conn.api<{ files: MediaInfo[] }>("/api/chat/files", { files }).then((r) => r.files)) },
    [conn, paths],
  );
  return (
    <MediaCtx.Provider value={env}>
      <MediaRev.Provider value={rev}>{children}</MediaRev.Provider>
    </MediaCtx.Provider>
  );
}

function useInfo(env: MediaEnv, raw: string): MediaInfo | undefined {
  const rev = useContext(MediaRev);
  useEffect(() => env.book.want([raw]), [env, raw, rev]);
  return useSyncExternalStore(env.book.subscribe, () => env.book.get(raw)) as MediaInfo | undefined;
}

/** O que preenche os lugares deixados no markdown. */
export function MediaSlots({ slots }: { slots: MediaSlot[] }) {
  const env = useContext(MediaCtx);
  if (!env) return null;
  return (
    <>
      {slots.map((s, i) => createPortal(s.url ? <OpenUrl conn={env.conn} url={s.raw} /> : <OpenFile env={env} raw={s.raw} guess={s.guess} />, s.el, `b${i}`))}
      {slots.map((s, i) => s.shot && createPortal(<Shot env={env} raw={s.raw} />, s.shot, `s${i}`))}
    </>
  );
}

/** Embaixo da mensagem da pessoa: os arquivos que ela citou. */
export function UserMedia({ text }: { text: string }) {
  const env = useContext(MediaCtx);
  const raws = useMemo(() => (env ? userMedia(text, env.paths) : []), [env, text]);
  if (!env || raws.length === 0) return null;
  return (
    <div className="bc-ufiles" data-bc-ui>
      {raws.map((raw) => (
        <UserFile key={raw} env={env} raw={raw} />
      ))}
    </div>
  );
}

function UserFile({ env, raw }: { env: MediaEnv; raw: string }) {
  const f = useInfo(env, raw);
  if (!f) return null;
  return (
    <div className="bc-ufile">
      {mediaKind(raw) === "image" && <Shot env={env} raw={raw} />}
      {/* a imagem já abre pela miniatura */}
      {(mediaKind(raw) !== "image" || f.state !== "ok") && (
        <span>
          <span title={f.path ?? raw}>{imageName(raw)}</span> <OpenFile env={env} raw={raw} guess={false} />
        </span>
      )}
    </div>
  );
}

function OpenUrl({ conn, url }: { conn: Connection; url: string }) {
  const [why, setWhy] = useState("");
  return (
    <span data-bc-ui>
      <button
        type="button"
        className="bc-open"
        title={`Abrir no navegador\n${url}`}
        aria-label={`Abrir no navegador: ${url}`}
        onClick={() => {
          setWhy("");
          openExternal(conn, url).catch((e: Error) => setWhy(e.message || "não foi possível abrir"));
        }}
      >
        <ExternalLink size={12} aria-hidden /> Abrir
      </button>
      {why && <Why text={why} />}
    </span>
  );
}

const Why = ({ text }: { text: string }) => (
  <span className="bc-gone" role="status">
    {text}
  </span>
);

function OpenFile({ env, raw, guess }: { env: MediaEnv; raw: string; guess: boolean }) {
  const f = useInfo(env, raw);
  const [busy, setBusy] = useState(false);
  const [why, setWhy] = useState("");
  if (!f) return null;
  const retry = () => {
    if (busy) return;
    setBusy(true);
    setWhy("");
    env.book
      .fresh(raw)
      .catch(() => setWhy("o Studio não respondeu"))
      .finally(() => setBusy(false));
  };
  if (f.state !== "ok" || !f.path) {
    if (guess) return null;
    const reason = why || f.error || "arquivo não encontrado";
    return (
      <span data-bc-ui>
        <button type="button" className="bc-gone" title={`${raw}\nClique para procurar de novo`} aria-label={`${imageName(raw)}: ${reason}. Procurar de novo`} aria-busy={busy || undefined} onClick={retry}>
          {busy ? "procurando…" : reason}
        </button>
      </span>
    );
  }
  const name = f.name ?? imageName(f.path);
  if (f.kind === "image")
    return (
      <span data-bc-ui>
        <button type="button" className="bc-open" data-bc-see title={`Ver a imagem\n${f.path}`} aria-label={`Abrir ${name}`}>
          <Eye size={12} aria-hidden /> Abrir
        </button>
      </span>
    );
  const open = () => {
    if (busy) return;
    setBusy(true);
    setWhy("");
    env.conn
      .api("/api/chat/files/open", { path: f.path })
      .catch((e: Error) => setWhy(e.message || "não foi possível abrir"))
      .finally(() => setBusy(false));
  };
  return (
    <span data-bc-ui>
      <button type="button" className="bc-open" title={`Abrir no programa padrão\n${f.path}`} aria-label={`Abrir ${name}`} aria-busy={busy || undefined} onClick={open}>
        {busy ? <Loader2 size={12} className="animate-spin" aria-hidden /> : <ExternalLink size={12} aria-hidden />} Abrir
      </button>
      {why && <Why text={why} />}
    </span>
  );
}

/** Miniatura: só é lida quando chega perto da tela. O clique é do ChatView, que tem o visualizador. */
function Shot({ env, raw }: { env: MediaEnv; raw: string }) {
  const f = useInfo(env, raw);
  const box = useRef<HTMLButtonElement>(null);
  const [src, setSrc] = useState("");
  const [failed, setFailed] = useState(false);
  const path = f?.state === "ok" && f.kind === "image" ? f.path : undefined;
  useEffect(() => {
    const el = box.current;
    if (!path || !el) return;
    setFailed(false);
    const stop = new AbortController();
    let made = "";
    const load = () =>
      env.conn
        .getBlob(localFileURL(path), stop.signal)
        .then(({ blob }) => {
          if (stop.signal.aborted) return;
          made = URL.createObjectURL(blob);
          setSrc(made);
        })
        .catch(() => !stop.signal.aborted && setFailed(true));
    const io = new IntersectionObserver(
      (es) => {
        if (!es.some((e) => e.isIntersecting)) return;
        io.disconnect();
        void load();
      },
      { rootMargin: "600px 0px" },
    );
    io.observe(el);
    return () => {
      io.disconnect();
      stop.abort();
      if (made) URL.revokeObjectURL(made);
      setSrc("");
    };
  }, [env, path, f?.size]);
  if (!path) return null;
  if (failed)
    return (
      <span className="bc-img-missing" data-bc-ui>
        sem miniatura
      </span>
    );
  return (
    <button ref={box} type="button" className="bc-shot" title={path} aria-label={`Ver ${f?.name ?? "a imagem"}`}>
      {src && <img src={src} alt="" data-bc-path={path} onError={() => setFailed(true)} />}
    </button>
  );
}

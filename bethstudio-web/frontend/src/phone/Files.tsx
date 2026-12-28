import { createContext, memo, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Download, Eye, File as FileIcon, FileText, Film, Image as ImageIcon, Loader2, Lock, Minus, Music, Plus, X } from "lucide-react";
import { openPdf } from "@/phone/pdfLib";
import { zoomKind } from "@/phone/zoom";
import { useZoom } from "@/phone/useZoom";
import type { Connection } from "@/lib/connection";
import { citedFiles, FileBook, fileSize, fileURL, type FileInfo, type FileKind } from "@/lib/chatPaths";
import { renderMarkdownSafe } from "@/lib/markdownSafe";
import { phoneChatRoute } from "@/lib/phoneChat";

// Arquivos que o agente citou: cartão embaixo do balão, com Ver e Salvar (phone_files.go).

const SHOWN = 4;
const TEXT_MAX = 512 * 1024;
const ICONS: Record<FileKind, typeof FileIcon> = { video: Film, audio: Music, image: ImageIcon, pdf: FileText, text: FileText, other: FileIcon };

const Ctx = createContext<{ book: FileBook; open: (raw: string) => void } | null>(null);

export function FilesProvider({ conn, pane, rev, children }: { conn: Connection; pane: number; rev: number; children: ReactNode }) {
  const book = useMemo(() => new FileBook((paths) => conn.api<{ files: FileInfo[] }>(phoneChatRoute("files"), { pane, paths }).then((r) => r.files)), [conn, pane]);
  const [viewing, setViewing] = useState<string | null>(null);
  const ctx = useMemo(() => ({ book, open: setViewing }), [book]);
  return (
    <Ctx.Provider value={ctx}>
      <Rev.Provider value={rev}>{children}</Rev.Provider>
      {viewing && <FileViewer book={book} raw={viewing} onClose={() => setViewing(null)} />}
    </Ctx.Provider>
  );
}

/** Muda quando chega mensagem nova: hora de perguntar de novo pelos que faltavam. */
const Rev = createContext(0);

export function FileCards({ text }: { text: string }) {
  const ctx = useContext(Ctx);
  const rev = useContext(Rev);
  const raws = useMemo(() => citedFiles(text), [text]);
  const [all, setAll] = useState(false);
  useSyncExternalStore(ctx?.book.subscribe ?? noSub, ctx?.book.getVersion ?? zero);
  useEffect(() => {
    if (raws.length) ctx?.book.want(raws);
  }, [ctx, raws, rev]);
  if (!ctx || !raws.length) return null;
  const files = raws.map((r) => ctx.book.get(r)).filter((f): f is FileInfo => !!f && f.state !== "missing");
  if (!files.length) return null;
  const list = all ? files : files.slice(0, SHOWN);
  return (
    <ul className="pf-list" aria-label="Arquivos citados">
      {list.map((f) => (
        <Card key={f.raw} f={f} book={ctx.book} onOpen={() => ctx.open(f.raw)} />
      ))}
      {files.length > list.length && (
        <li>
          <button type="button" className="pf-more" onClick={() => setAll(true)}>
            Mostrar mais {files.length - list.length}
          </button>
        </li>
      )}
    </ul>
  );
}

const noSub = () => () => undefined;
const zero = () => 0;

function Card({ f, book, onOpen }: { f: FileInfo; book: FileBook; onOpen: () => void }) {
  const save = useSave(book, f.raw);
  if (f.state === "blocked")
    return (
      <li className="pf-card">
        <Lock size={20} aria-hidden className="pf-ico" />
        <span className="pf-t">
          <b>{f.name}</b>
          <small>Pode ter senha ou chave: só abre no PC.</small>
        </span>
      </li>
    );
  const Icon = ICONS[f.kind ?? "other"];
  return (
    <li className="pf-card">
      <Icon size={22} aria-hidden className="pf-ico" />
      <span className="pf-t">
        <b>{f.name}</b>
        <small role={save.note ? "status" : undefined} data-err={save.failed || undefined}>
          {save.note ?? fileSize(f.size ?? 0)}
        </small>
      </span>
      <span className="pf-acts">
        {f.kind !== "other" && (
          <button type="button" className="pf-btn pf-btn--main" onClick={onOpen} aria-label={`Ver ${f.name}`}>
            <Eye size={18} aria-hidden />
            Ver
          </button>
        )}
        <button type="button" className="pf-btn" onClick={save.run} disabled={save.busy} aria-label={`Salvar ${f.name}`}>
          {save.busy ? <Loader2 size={18} className="p-spin" aria-hidden /> : <Download size={18} aria-hidden />}
          {save.ready ? "Concluir" : "Salvar"}
        </button>
      </span>
    </li>
  );
}

const inApp = () => !!(window as { ReactNativeWebView?: unknown }).ReactNativeWebView;
const isApple = () => /iPhone|iPad|iPod/.test(navigator.userAgent) || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);

/**
 * Salvar. No iPhone, a folha de compartilhar (Fotos, Arquivos, WhatsApp): o arquivo é baixado antes e,
 * se o toque já "venceu" quando ele chega, o botão pede mais um. Nos outros, o download comum.
 */
function useSave(book: FileBook, raw: string) {
  const [state, setState] = useState<{ note?: string; busy?: boolean; failed?: boolean }>({});
  const file = useRef<File | null>(null);
  const ac = useRef<AbortController | null>(null);
  useEffect(() => () => ac.current?.abort(), []);

  const share = async (f: File) => {
    try {
      await navigator.share({ files: [f] });
      file.current = null;
      setState({});
    } catch (e) {
      const name = (e as Error).name;
      if (name === "AbortError") {
        file.current = null;
        setState({});
      } else if (name === "NotAllowedError" && !file.current) {
        file.current = f;
        setState({ note: "Pronto. Toque em Concluir." });
      } else {
        file.current = null;
        setState({ note: "O celular não abriu a tela de salvar.", failed: true });
      }
    }
  };

  const run = async () => {
    if (state.busy) return;
    if (file.current) return void share(file.current);
    setState({ busy: true, note: "Preparando…" });
    try {
      const f = await book.fresh(raw);
      if (f.state !== "ok" || !f.id) throw new Error("O arquivo não está mais no PC.");
      if (!isApple()) {
        const a = document.createElement("a");
        a.href = fileURL(f.id, true);
        a.download = f.name ?? "";
        a.click();
        setState({ note: "Baixando: veja nas notificações do aparelho." });
        return;
      }
      if (typeof navigator.canShare !== "function") throw new Error(inApp() ? "Este app ainda não salva arquivos. Abra a página no Safari." : "Atualize o iPhone para salvar arquivos por aqui.");
      ac.current = new AbortController();
      const r = await fetch(fileURL(f.id), { signal: ac.current.signal, credentials: "include" });
      if (!r.ok || !r.body) throw new Error("O PC não entregou o arquivo.");
      const total = f.size ?? 0;
      const parts: Uint8Array<ArrayBuffer>[] = [];
      let n = 0;
      const rd = r.body.getReader();
      for (;;) {
        const { done, value } = await rd.read();
        if (done) break;
        parts.push(value as Uint8Array<ArrayBuffer>);
        n += value.length;
        if (total) setState({ busy: true, note: `Baixando ${Math.min(100, Math.round((n * 100) / total))}%` });
      }
      const out = new File(parts, f.name ?? "arquivo", { type: r.headers.get("Content-Type") ?? "application/octet-stream" });
      if (!navigator.canShare({ files: [out] })) throw new Error("O celular não aceita salvar este tipo de arquivo.");
      await share(out);
    } catch (e) {
      if ((e as Error).name !== "AbortError") setState({ note: e instanceof TypeError ? "Sem conexão com o PC. Tente de novo." : (e as Error).message, failed: true });
    }
  };
  return { ...state, ready: !!file.current, run: () => void run() };
}

function FileViewer({ book, raw, onClose }: { book: FileBook; raw: string; onClose: () => void }) {
  const [f, setF] = useState<FileInfo | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const save = useSave(book, raw);
  const box = useRef<HTMLDivElement>(null);
  const main = useRef<HTMLDivElement>(null);
  const canZoom = f && !err ? zoomKind(f.kind) : null;
  const zoom = useZoom(box, main, canZoom);
  const close = useRef(onClose);
  close.current = onClose;

  useEffect(() => {
    let off = false;
    book
      .fresh(raw)
      .then((x) => {
        if (off) return;
        if (x.state === "ok" && x.id) setF(x);
        else setErr("O arquivo não está mais no PC.");
      })
      .catch(() => !off && setErr("Sem conexão com o PC. Feche e tente de novo."));
    return () => {
      off = true;
    };
  }, [book, raw]);

  // O gesto de voltar fecha o arquivo, não o terminal: a entrada de baixo leva a marca file:false,
  // e o Studio.tsx não fecha o terminal ao chegar nela.
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    box.current?.focus();
    const state = window.history.state as object | null;
    window.history.replaceState({ ...state, file: false }, "");
    window.history.pushState({ ...state, file: true }, "");
    let popped = false;
    const onPop = () => {
      popped = true;
      close.current();
    };
    window.addEventListener("popstate", onPop);
    return () => {
      window.removeEventListener("popstate", onPop);
      if (!popped) window.history.back(); // fechado pelo X
      before?.focus?.();
    };
  }, []);

  const name = f?.name ?? book.get(raw)?.name ?? "Arquivo";
  return createPortal(
    <div ref={box} className="pv pf-view" role="dialog" aria-modal="true" aria-label={name} tabIndex={-1} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <header className="pv-head">
        <span className="pf-t">
          <b>{name}</b>
          <small role={save.note ? "status" : undefined} data-err={save.failed || undefined}>
            {save.note ?? (f ? fileSize(f.size ?? 0) : "")}
          </small>
        </span>
        {canZoom && (
          <span className="pf-zoom" role="group" aria-label="Zoom">
            <button type="button" aria-label="Diminuir" onClick={() => zoom.step(-1)} disabled={!zoom.canShrink}>
              <Minus size={20} aria-hidden />
            </button>
            <button type="button" aria-label={`${zoom.now}%, voltar a 100%`} onClick={zoom.reset}>
              {zoom.now}%
            </button>
            <button type="button" aria-label="Aumentar" onClick={() => zoom.step(1)} disabled={!zoom.canGrow}>
              <Plus size={20} aria-hidden />
            </button>
          </span>
        )}
        <button type="button" className="p-icon-btn" aria-label="Fechar" onClick={onClose}>
          <X size={24} />
        </button>
      </header>
      <div ref={main} className="pf-main">
        {err ? <p className="pv-hint">{err}</p> : f?.id ? <Body f={f} id={f.id} zoom={zoom.settled} onImage={zoom.refit} onFail={setErr} /> : <Loader2 size={28} className="p-spin" aria-label="Abrindo" />}
      </div>
      <button type="button" className="pv-btn pv-btn--main pf-save" onClick={save.run} disabled={save.busy || !f}>
        {save.busy ? <Loader2 size={20} className="p-spin" aria-hidden /> : <Download size={20} aria-hidden />}
        {save.ready ? "Concluir" : "Salvar"}
      </button>
    </div>,
    document.body,
  );
}

/** memo: o número do zoom muda a cada quadro da pinça, o conteúdo não. */
const Body = memo(function Body({ f, id, zoom, onImage, onFail }: { f: FileInfo; id: string; zoom: number; onImage: () => void; onFail: (m: string) => void }) {
  const url = fileURL(id);
  const fail = () => onFail("O celular não consegue mostrar este arquivo. Use Salvar para abrir em outro app.");
  switch (f.kind) {
    case "video":
      return <video className="pf-video" src={url} controls playsInline preload="metadata" onError={fail} />;
    case "audio":
      return <audio className="pf-audio" src={url} controls preload="metadata" onError={fail} />;
    case "image":
      return <img className="pf-img" src={url} alt={f.name} onLoad={onImage} onError={fail} />;
    case "pdf":
      return <Pdf url={url} zoom={zoom} onFail={fail} />;
    default:
      return <TextFile f={f} url={url} onFail={onFail} />;
  }
});

function TextFile({ f, url, onFail }: { f: FileInfo; url: string; onFail: (m: string) => void }) {
  const [text, setText] = useState<string | null>(f.size ? null : "");
  const cut = (f.size ?? 0) > TEXT_MAX;
  useEffect(() => {
    if (!f.size) return;
    const ac = new AbortController();
    fetch(url, { signal: ac.signal, credentials: "include", headers: cut ? { Range: `bytes=0-${TEXT_MAX - 1}` } : {} })
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error())))
      .then(setText)
      .catch((e: Error) => e.name !== "AbortError" && onFail("O PC não entregou o arquivo. Feche e tente de novo."));
    return () => ac.abort();
  }, [url, cut, f.size, onFail]);
  const md = /\.(md|markdown)$/i.test(f.name ?? "");
  const html = useMemo(() => (md && text ? renderMarkdownSafe(text) : ""), [md, text]);
  if (text === null) return <Loader2 size={28} className="p-spin" aria-label="Abrindo" />;
  return (
    <div className="pf-text">
      {text === "" ? <p className="pv-hint">O arquivo está vazio.</p> : md ? <div className="pc-md" dangerouslySetInnerHTML={{ __html: html }} /> : <pre>{text}</pre>}
      {cut && <p className="pv-hint">Este é só o começo do arquivo. Use Salvar para ter tudo.</p>}
    </div>
  );
}

type PdfDoc = Awaited<Awaited<ReturnType<typeof openPdf>>["promise"]>;

function Pdf({ url, zoom, onFail }: { url: string; zoom: number; onFail: () => void }) {
  const [doc, setDoc] = useState<PdfDoc | null>(null);
  const [ratio, setRatio] = useState(1.414);
  const failRef = useRef(onFail);
  failRef.current = onFail;
  useEffect(() => {
    let off = false;
    let task: Awaited<ReturnType<typeof openPdf>> | null = null;
    void (async () => {
      try {
        task = await openPdf(url);
        if (off) return void task.destroy();
        const d = await task.promise;
        const v = (await d.getPage(1)).getViewport({ scale: 1 });
        if (off) return;
        setRatio(v.height / v.width);
        setDoc(d);
      } catch {
        if (!off) failRef.current();
      }
    })();
    return () => {
      off = true;
      void task?.destroy();
    };
  }, [url]);
  if (!doc) return <Loader2 size={28} className="p-spin" aria-label="Abrindo" />;
  return (
    <div className="pf-pdf">
      {Array.from({ length: doc.numPages }, (_, i) => (
        <PdfPage key={i} doc={doc} n={i + 1} ratio={ratio} zoom={zoom} />
      ))}
    </div>
  );
}

/** O iPhone só devolve a memória do canvas quando ele fica sem tamanho. */
function free(c: HTMLCanvasElement | null) {
  if (c) c.width = c.height = 0;
}

/** Desenha a página quando ela chega perto da tela e solta a memória quando se afasta. Ao mudar o zoom, o
 *  desenho antigo fica esticado até o novo, nítido, ficar pronto. */
function PdfPage({ doc, n, ratio, zoom }: { doc: PdfDoc; n: number; ratio: number; zoom: number }) {
  const box = useRef<HTMLDivElement>(null);
  const shown = useRef<HTMLCanvasElement | null>(null);
  const [r, setR] = useState(ratio);
  const [near, setNear] = useState(false);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const io = new IntersectionObserver((es) => setNear(es[es.length - 1].isIntersecting), { root: el.closest(".pf-main"), rootMargin: "100% 0px" });
    io.observe(el);
    return () => io.disconnect();
  }, []);
  useEffect(() => {
    const el = box.current;
    if (!near || !el) return;
    let off = false;
    const canvas = document.createElement("canvas");
    let task: { cancel(): void } | null = null;
    void (async () => {
      try {
        const page = await doc.getPage(n);
        if (off) return;
        const base = page.getViewport({ scale: 1 });
        setR(base.height / base.width);
        const dpr = Math.min(3, Math.max(2, window.devicePixelRatio || 1));
        // o iPhone recusa telas de desenho com mais de ~16 milhões de pontos
        const scale = Math.min((el.clientWidth * dpr) / base.width, Math.sqrt(16e6 / (base.width * base.height)));
        const viewport = page.getViewport({ scale });
        canvas.width = Math.floor(viewport.width);
        canvas.height = Math.floor(viewport.height);
        const context = canvas.getContext("2d");
        if (!context) return;
        const t = page.render({ canvasContext: context, viewport });
        task = t;
        await t.promise;
        if (off) return;
        el.replaceChildren(canvas);
        free(shown.current);
        shown.current = canvas;
      } catch {
        /* cancelado ao rolar */
      }
    })();
    return () => {
      off = true;
      task?.cancel();
      if (shown.current !== canvas) free(canvas);
    };
  }, [doc, n, near, zoom]);
  useEffect(() => {
    const el = box.current;
    if (!near || !el) return;
    return () => {
      el.replaceChildren();
      free(shown.current);
      shown.current = null;
    };
  }, [doc, n, near]);
  return <div ref={box} className="pf-page" role="img" aria-label={`Página ${n} de ${doc.numPages}`} style={{ aspectRatio: String(1 / r) }} />;
}

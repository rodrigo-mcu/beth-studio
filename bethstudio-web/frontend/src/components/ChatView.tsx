import { useEffect, useMemo, useRef, useState, type KeyboardEvent as RKeyboardEvent } from "react";
import { ArrowDownToLine, ChevronRight, Loader2, Pencil, TerminalSquare, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { openExternal } from "@/lib/links";
import { renderMarkdownSafe } from "@/lib/markdownSafe";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { chatImageURL, imageFilesFrom, imageProblem, insertAtSelection, pruneChips, removeChip, type ChatChip } from "@/lib/chatAttach";
import { imageContentType } from "@/lib/pasteMedia";
import { cn } from "@/lib/utils";
import {
  applyPoll,
  chatEnterDelayMs,
  EMPTY_CHAT,
  isSlashCommand,
  needsTerminal,
  pollDelayMs,
  resendable,
  stateMessage,
  toolTitle,
  type ChatBlock,
  type ChatItem,
  type ChatMode,
  type ChatModel,
  type ChatPoll,
} from "@/lib/chat";

// Chat do agente (chat_api.go): a conversa do transcrito do Claude desenhada como mensagens.
// É outra visão do MESMO terminal: o que se digita aqui vai ao PTY como colar e Enter, igual
// ao celular. Só leitura do transcrito; pedidos de permissão e telas do agente ficam no terminal.

const PAGE = 80; // mensagens desenhadas de uma vez (o resto sob "Mostrar anteriores")

function Markdown({ text, conn }: { text: string; conn: Connection }) {
  const html = useMemo(() => renderMarkdownSafe(text), [text]);
  return (
    <div
      className="md-view bt-chat-md text-[13px] leading-relaxed"
      onClick={(e) => {
        const t = e.target as Element;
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
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}

function ToolBlock({ b }: { b: ChatBlock }) {
  const [open, setOpen] = useState(false);
  const status = b.pending ? "executando…" : b.err ? "erro" : b.has_result ? "ok" : "";
  return (
    <div className="my-1 rounded-md ring-1 ring-border">
      <button
        type="button"
        className="flex w-full items-center gap-1.5 px-2 py-1 text-left text-[12px] text-text-2 hover:text-text-1"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <ChevronRight size={12} className={cn("shrink-0 transition-transform", open && "rotate-90")} />
        <span className="truncate font-mono">{toolTitle(b)}</span>
        {status && (
          <span className={cn("ml-auto shrink-0 text-[11px]", b.err ? "text-status-warn" : "text-text-3")}>
            {b.pending && <Loader2 size={10} className="mr-1 inline animate-spin" />}
            {status}
          </span>
        )}
      </button>
      {open && (
        <div className="space-y-1 border-t border-border px-2 py-1.5 font-mono text-[11.5px] text-text-2">
          {b.input && <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words">{b.input}</pre>}
          {b.has_result && (
            <pre className={cn("max-h-72 overflow-auto whitespace-pre-wrap break-words", b.err && "text-status-warn")}>
              {b.result || "(sem saída)"}
              {b.big && "\n… (resultado grande: o resto está no terminal)"}
            </pre>
          )}
        </div>
      )}
    </div>
  );
}

function ThinkingBlock({ text }: { text: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="my-1 text-[12px] text-text-3">
      <button type="button" className="flex items-center gap-1 hover:text-text-2" aria-expanded={open} onClick={() => setOpen(!open)}>
        <ChevronRight size={12} className={cn("transition-transform", open && "rotate-90")} />
        pensamento
      </button>
      {open && <div className="mt-1 whitespace-pre-wrap border-l-2 border-border pl-2 italic">{text}</div>}
    </div>
  );
}

function ItemView({ it, conn, onResend }: { it: ChatItem; conn: Connection; onResend?: (text: string) => void }) {
  if (it.kind === "separator") {
    return (
      <div className="my-3 flex items-center gap-2 text-[11px] text-text-3">
        <div className="h-px flex-1 bg-border" />
        <details className="max-w-[80%]">
          <summary className="cursor-pointer select-none">{it.text}</summary>
          {it.detail && <div className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap text-text-2">{it.detail}</div>}
        </details>
        <div className="h-px flex-1 bg-border" />
      </div>
    );
  }
  if (it.kind === "user") {
    return (
      <div className="group my-2 flex justify-end">
        <div className="max-w-[85%] rounded-lg bg-accent/15 px-3 py-1.5 text-[13px] text-text-1 ring-1 ring-accent/30">
          <div className="whitespace-pre-wrap break-words">{it.text}</div>
          {!!it.images && <div className="mt-0.5 text-[11px] text-text-3">{it.images === 1 ? "1 imagem" : `${it.images} imagens`}</div>}
          {onResend && resendable(it) && (
            <button
              type="button"
              className="mt-0.5 hidden items-center gap-1 text-[11px] text-text-3 hover:text-text-1 group-hover:flex focus:flex"
              title="Põe esta mensagem no campo para editar e enviar de novo, como mensagem nova (não volta a conversa)"
              onClick={() => onResend(it.text ?? "")}
            >
              <Pencil size={10} /> Reenviar daqui
            </button>
          )}
        </div>
      </div>
    );
  }
  return (
    <div className="my-2 max-w-[95%] text-text-1">
      {(it.blocks ?? []).map((b, i) =>
        b.kind === "text" ? (
          <Markdown key={i} text={b.text ?? ""} conn={conn} />
        ) : b.kind === "thinking" ? (
          <ThinkingBlock key={i} text={b.text ?? ""} />
        ) : (
          <ToolBlock key={i} b={b} />
        ),
      )}
    </div>
  );
}

export function ChatView({
  conn,
  pane,
  mode,
  waiting,
  readOnly,
  onShowTerminal,
  className,
}: {
  conn: Connection;
  pane: number;
  mode: ChatMode;
  /** o agente avisou que espera uma resposta (evento waiting) */
  waiting: boolean;
  readOnly: boolean;
  onShowTerminal: () => void;
  className?: string;
}) {
  const [model, setModel] = useState<ChatModel>(EMPTY_CHAT);
  const modelRef = useRef<ChatModel>(EMPTY_CHAT);
  const [screenPrompt, setScreenPrompt] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const [draft, setDraft] = useState("");
  const [note, setNote] = useState("");
  const listRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);
  const [away, setAway] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const [chips, setChips] = useState<ChatChip[]>([]);
  const chipsRef = useRef<ChatChip[]>([]);
  chipsRef.current = chips;
  const chipSeq = useRef(0);
  const [dragOver, setDragOver] = useState(false);
  const draftRef = useRef("");
  draftRef.current = draft;

  // consulta o servidor enquanto o chat está à vista; ao sair, o leitor é fechado
  useEffect(() => {
    let stop = false;
    let timer = 0;
    modelRef.current = EMPTY_CHAT;
    const tick = async () => {
      if (stop) return;
      const hidden = document.visibilityState === "hidden";
      if (!hidden) {
        const m = modelRef.current;
        try {
          const poll = await conn.api<ChatPoll>("/api/chat/poll", { pane, session: m.session, epoch: m.epoch, since: m.rev });
          if (stop) return;
          const next = applyPoll(modelRef.current, poll);
          if (next !== modelRef.current) {
            modelRef.current = next;
            setModel(next);
          }
        } catch {
          /* o próximo ciclo tenta de novo */
        }
      }
      timer = window.setTimeout(() => void tick(), pollDelayMs(modelRef.current, hidden));
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
      void conn.api("/api/chat/close", { pane }).catch(() => undefined);
    };
  }, [conn, pane]);

  // em "Chat" o teclado vai para o campo do chat
  useEffect(() => {
    if (mode === "chat" && !readOnly) inputRef.current?.focus();
  }, [mode, readOnly]);

  // pedido de permissão na tela: o chat não responde, avisa
  useEffect(() => {
    const t = window.setInterval(() => setScreenPrompt(screenLooksLikePrompt(conn.lastScreenText(pane))), 1200);
    return () => window.clearInterval(t);
  }, [conn, pane]);

  const items = model.items;
  const visible = items.length > shown ? items.slice(items.length - shown) : items;

  // fica no fim, a não ser que a pessoa tenha rolado para cima
  useEffect(() => {
    const el = listRef.current;
    if (el && stickRef.current) el.scrollTop = el.scrollHeight;
  }, [model.rev, shown]);

  const onScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const near = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
    stickRef.current = near;
    setAway(!near);
  };

  const showOlder = () => {
    if (items.length > shown) {
      setShown((n) => n + PAGE);
      return;
    }
    conn
      .api<ChatPoll>("/api/chat/older", { pane })
      .then((poll) => {
        const next = applyPoll(modelRef.current, poll);
        modelRef.current = next;
        setModel(next);
        setShown((n) => n + PAGE);
      })
      .catch(() => undefined);
  };

  // libera as miniaturas ao sair do chat
  useEffect(() => () => chipsRef.current.forEach((c) => URL.revokeObjectURL(c.thumb)), []);

  // imagem colada/solta: o Go salva (sem colar no terminal) e o texto entra no cursor do campo
  const attachImages = async (files: File[]) => {
    const ta = inputRef.current;
    let start = ta?.selectionStart ?? draftRef.current.length;
    let end = ta?.selectionEnd ?? start;
    for (const f of files) {
      const bad = imageProblem(f);
      if (bad) {
        setNote(bad);
        continue;
      }
      const ctype = imageContentType(f);
      if (!ctype) continue;
      try {
        const r = await conn.upload<{ text: string }>(chatImageURL(pane), f, ctype);
        const ins = insertAtSelection(draftRef.current, start, end, r.text);
        draftRef.current = ins.value;
        setDraft(ins.value);
        start = end = ins.cursor;
        const chip: ChatChip = { id: ++chipSeq.current, text: r.text, thumb: URL.createObjectURL(f), name: f.name || "imagem" };
        setChips((c) => [...c, chip]);
        setNote("");
        window.setTimeout(() => {
          inputRef.current?.focus();
          inputRef.current?.setSelectionRange(ins.cursor, ins.cursor);
        }, 0);
      } catch (e) {
        setNote(`Não foi possível anexar a imagem: ${(e as Error).message}`);
      }
    }
  };

  const onPaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const imgs = imageFilesFrom(e.clipboardData);
    if (!imgs.length) return; // texto (inclusive várias linhas) segue o colar normal
    e.preventDefault();
    void attachImages(imgs);
  };

  const hasFiles = (e: React.DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes("Files");
  const onDragOver = (e: React.DragEvent) => {
    if (readOnly || !hasFiles(e)) return;
    e.preventDefault();
    setDragOver(true);
  };
  const onDrop = (e: React.DragEvent) => {
    setDragOver(false);
    if (readOnly || !hasFiles(e)) return;
    e.preventDefault();
    const imgs = imageFilesFrom(e.dataTransfer);
    if (imgs.length) void attachImages(imgs);
    else setNote("Só imagens podem ser soltas no chat.");
  };

  const dropChip = (id: number) => {
    const r = removeChip(chipsRef.current, draftRef.current, id);
    const gone = chipsRef.current.find((c) => c.id === id);
    if (gone) URL.revokeObjectURL(gone.thumb);
    setChips(r.chips);
    setDraft(r.draft);
  };

  const send = () => {
    const text = draft.replace(/\s+$/u, "");
    if (!text.trim() || readOnly) return;
    if (!conn.paste(pane, text)) {
      setNote("Sem conexão com o PC. O texto continua aqui.");
      return;
    }
    // como o campo do celular: o Enter vai depois de uma pausa, para o agente separar a colagem
    window.setTimeout(() => conn.send(pane, "\r"), chatEnterDelayMs(text));
    setDraft("");
    chipsRef.current.forEach((c) => URL.revokeObjectURL(c.thumb));
    setChips([]);
    setNote(isSlashCommand(text) ? "Comandos com / podem abrir uma tela do agente que o chat não mostra: confira no terminal." : "");
    stickRef.current = true;
  };

  const onKey = (e: RKeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send();
    }
  };

  const phaseBusy = model.phase === "busy";
  const band = needsTerminal(waiting, screenPrompt);
  const lastDone = [...items].reverse().find((i) => i.kind === "assistant" && i.done);
  const announce = lastDone?.blocks?.find((b) => b.kind === "text")?.text?.slice(0, 160) ?? "";

  return (
    <div className={cn("flex min-h-0 min-w-0 flex-col bg-bg-body text-text-1", className)} data-chat-pane={pane} data-chat-mode={mode} onContextMenu={(e) => e.stopPropagation()}>
      {band && (
        <div role="status" className="flex shrink-0 items-center gap-2 bg-status-warn/15 px-3 py-1.5 text-[12px] text-text-1 ring-1 ring-status-warn/40">
          <span>O agente espera uma resposta no terminal.</span>
          <button type="button" className="ml-auto flex items-center gap-1 rounded bg-accent px-2 py-0.5 text-white hover:bg-accent-hover" onClick={onShowTerminal}>
            <TerminalSquare size={12} /> Abrir o terminal
          </button>
        </div>
      )}
      <div className="relative min-h-0 flex-1">
        <div
          ref={listRef}
          role="log"
          aria-label="Conversa com o agente"
          tabIndex={0}
          className="absolute inset-0 overflow-y-auto px-3 py-2"
          onScroll={onScroll}
        >
          {model.state !== "ok" && <div className="mt-6 text-center text-[12px] text-text-2">{stateMessage(model.state)}</div>}
          {model.state === "ok" && model.switched && (
            <div className="my-2 text-center text-[11px] text-text-3">O terminal começou outra sessão: esta é a conversa nova.</div>
          )}
          {model.state === "ok" && (items.length > shown || model.hasOlder) && (
            <div className="my-2 text-center">
              <button type="button" className="rounded px-2 py-0.5 text-[11px] text-text-2 ring-1 ring-border hover:text-text-1" onClick={showOlder}>
                Mostrar anteriores
              </button>
            </div>
          )}
          {model.state === "ok" && items.length === 0 && <div className="mt-6 text-center text-[12px] text-text-2">Nenhuma mensagem ainda.</div>}
          {visible.map((it) => (
            <ItemView
              key={it.id}
              it={it}
              conn={conn}
              onResend={
                readOnly
                  ? undefined
                  : (t) => {
                      setDraft(t);
                      window.setTimeout(() => inputRef.current?.focus(), 0);
                    }
              }
            />
          ))}
          {phaseBusy && !band && (
            <div className="my-2 flex items-center gap-1.5 text-[12px] text-text-3" aria-hidden>
              <Loader2 size={12} className="animate-spin" /> o agente está trabalhando…
            </div>
          )}
        </div>
        {away && (
          <button
            type="button"
            className="absolute bottom-3 right-4 z-10 flex items-center gap-1 rounded-full bg-accent px-3 py-1 text-[12px] text-white shadow-lg hover:bg-accent-hover"
            onClick={() => {
              stickRef.current = true;
              const el = listRef.current;
              if (el) el.scrollTop = el.scrollHeight;
              setAway(false);
            }}
          >
            <ArrowDownToLine size={12} /> Ir ao fim
          </button>
        )}
        <div className="sr-only" aria-live="polite">
          {announce}
        </div>
      </div>
      {note && <div className="shrink-0 px-3 py-1 text-[11px] text-text-2">{note}</div>}
      <div
        className={cn("shrink-0 border-t border-border p-2", dragOver && "ring-2 ring-inset ring-accent")}
        onDragOver={onDragOver}
        onDragLeave={() => setDragOver(false)}
        onDrop={onDrop}
      >
        {chips.length > 0 && (
          <div className="mb-1.5 flex flex-wrap gap-1.5">
            {chips.map((c) => (
              <span key={c.id} className="flex items-center gap-1 rounded-md bg-bg-card py-0.5 pl-0.5 pr-1 text-[11px] text-text-2 ring-1 ring-border">
                <img src={c.thumb} alt="" className="h-8 w-8 rounded object-cover" />
                <span className="max-w-[120px] truncate">{c.name}</span>
                <button type="button" aria-label={`Tirar ${c.name}`} title="Tirar esta imagem da mensagem" className="hover:text-text-1" onClick={() => dropChip(c.id)}>
                  <X size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <textarea
          ref={inputRef}
          value={draft}
          rows={2}
          disabled={readOnly}
          placeholder={readOnly ? "Somente leitura" : "Escreva ao agente (Enter envia, Shift+Enter quebra a linha)"}
          aria-label="Mensagem ao agente"
          className="w-full resize-none rounded-md bg-bg-card px-2 py-1.5 text-[13px] text-text-1 outline-none ring-1 ring-border focus:ring-accent"
          onChange={(e) => {
            setDraft(e.target.value);
            setChips((c) => pruneChips(c, e.target.value));
          }}
          onKeyDown={onKey}
          onPaste={onPaste}
        />
      </div>
    </div>
  );
}

import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type KeyboardEvent as RKeyboardEvent } from "react";
import { ArrowUp, FileText, Mic, Paperclip, Plus, Square, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { insertAtSelection, pruneChips, removeChip, type ChatChip } from "@/lib/chatAttach";
import { filesFromTransfer, isImageFile } from "@/lib/pasteMedia";
import { chatEnterDelayMs, composerKeyAction, insertNewline, isSlashCommand } from "@/lib/chat";
import { growRows } from "@/lib/chatView";
import { draftAfterKeyChange, draftKey, readDraft, writeDraft, type DraftStorage } from "@/lib/chatDraft";
import {
  attachPathText,
  attachPlan,
  chatUploadURL,
  CHAT_INSERT,
  ESC_BYTE,
  parseInsert,
  primaryButton,
  queueBadge,
  sendDecision,
  SPEAK_REQUEST,
} from "@/lib/chatCompose";
import { takeDictated } from "@/lib/speakTarget";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { isRemote } from "@/lib/remote";
import { ClaudeStudioChip } from "./ClaudeStudioChip";
import { contextLine, type ChatUsage, type ContextWindow } from "@/lib/chatContext";
import { contextParts } from "@/lib/chatClean";
import { cn } from "@/lib/utils";

// Campo de mensagem do chat: caixa arredondada que cresce até 8 linhas, anexar, microfone (o "Falar"),
// enviar/parar, estado do agente, contexto e as miniaturas dos anexos. Enter envia; Shift, Alt ou
// Ctrl+Enter quebram a linha. O texto vai ao PTY como colar + Enter (igual ao celular).
// O rascunho fica guardado por conversa (sobrevive à troca de aba e ao F5); nunca vai a log.

const LINE = 21; // line-height do campo, em px
const PAD = 20; // padding vertical somado
const MAX_ROWS = 8;

export interface ComposerHandle {
  setText: (t: string) => void;
  /** entrega um texto pelo caminho deste campo (fila, agente ocupado), sem mexer no que está escrito nele; devolve o motivo quando não foi */
  deliver: (t: string) => Promise<string | null>;
  focus: () => void;
}

export interface ComposerQueue {
  count: number;
  add: (text: string) => Promise<void>;
  open: () => void;
}

const store: DraftStorage = {
  getItem: (k) => {
    try {
      return localStorage.getItem(k);
    } catch {
      return null;
    }
  },
  setItem: (k, v) => {
    try {
      localStorage.setItem(k, v);
    } catch {
      /* sem armazenamento */
    }
  },
};

export const ChatComposer = forwardRef<
  ComposerHandle,
  {
    conn: Connection;
    pane: number;
    session: string;
    readOnly: boolean;
    busy: boolean;
    agent: string;
    /** codex | opencode; "" = Claude */
    kind?: string;
    /** estilo Fluido: rodapé fora da caixa do campo */
    fluid?: boolean;
    /** estilo Margem: rodapé em frases, sem ponto do meio */
    plain?: boolean;
    /** estilo Limpo: tudo dentro da caixa, com "+" para anexar; o estado do agente está no cabeçalho */
    clean?: boolean;
    usage: ChatUsage | null;
    ctxWindow: ContextWindow;
    /** contexto do provedor em uso (Claude Studio), para o % na janela automática */
    providerWindow?: number;
    queue?: ComposerQueue;
    /** true = quem recebe o ditado agora é a janela do Responder */
    dictationElsewhere?: { current: boolean };
    onSent: () => void;
    onViewImages?: (images: { src: string; name: string }[], start: number) => void;
  }
>(function ChatComposer({ conn, pane, session, readOnly, busy, agent, kind = "", fluid = false, plain = false, clean = false, usage, ctxWindow, providerWindow, queue, dictationElsewhere, onSent, onViewImages }, ref) {
  const key = draftKey(session, pane);
  const keyRef = useRef(key);
  const [draft, setDraft] = useState(() => readDraft(store, key));
  const [note, setNote] = useState("");
  const [chips, setChips] = useState<ChatChip[]>([]);
  const [dragOver, setDragOver] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const chipsRef = useRef<ChatChip[]>([]);
  chipsRef.current = chips;
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const chipSeq = useRef(0);
  const queueOn = !!queue;

  useImperativeHandle(ref, () => ({
    setText: (t) => {
      setDraft(t);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    },
    deliver: async (t) => {
      const r = await deliver(t, true);
      setNote(r.ok ? r.note : "");
      return r.ok ? null : r.note || "Este terminal está somente leitura.";
    },
    focus: () => inputRef.current?.focus(),
  }));

  // a conversa mudou (a sessão apareceu, /clear): usa o rascunho dela; sem ele, o que está no campo segue
  useEffect(() => {
    if (keyRef.current === key) return;
    const old = keyRef.current;
    keyRef.current = key;
    const next = draftAfterKeyChange(old, draftRef.current, readDraft(store, key));
    if (next !== draftRef.current) setDraft(next);
    writeDraft(store, key, next, Date.now());
    if (old.startsWith("p:")) writeDraft(store, old, "", Date.now());
  }, [key]);

  // guarda o rascunho pouco depois de digitar, ao fechar a página e ao sair do chat
  useEffect(() => {
    const t = window.setTimeout(() => writeDraft(store, keyRef.current, draft, Date.now()), 300);
    return () => window.clearTimeout(t);
  }, [draft]);
  useEffect(() => {
    const flush = () => writeDraft(store, keyRef.current, draftRef.current, Date.now());
    window.addEventListener("pagehide", flush);
    return () => {
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, []);

  // cresce com o texto, até 8 linhas (depois rola dentro do campo)
  useLayoutEffect(() => {
    const ta = inputRef.current;
    if (!ta) return;
    ta.style.height = "auto";
    const rows = growRows(ta.scrollHeight - PAD, LINE, MAX_ROWS);
    ta.style.height = `${rows * LINE + PAD}px`;
    ta.style.overflowY = ta.scrollHeight - PAD > MAX_ROWS * LINE ? "auto" : "hidden";
  }, [draft]);

  // libera as miniaturas ao sair do chat
  useEffect(() => () => chipsRef.current.forEach((c) => c.thumb && URL.revokeObjectURL(c.thumb)), []);

  const insertText = (text: string) => {
    const ta = inputRef.current;
    const start = ta?.selectionStart ?? draftRef.current.length;
    const end = ta?.selectionEnd ?? start;
    const ins = insertAtSelection(draftRef.current, start, end, text);
    draftRef.current = ins.value;
    setDraft(ins.value);
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(ins.cursor, ins.cursor);
    }, 0);
  };

  // texto ditado no "Falar" (microfone deste campo): entra no cursor para revisar, nunca é enviado
  useEffect(() => {
    const f = (e: Event) => {
      const d = parseInsert((e as CustomEvent).detail);
      if (!d || d.pane !== pane || dictationElsewhere?.current) return;
      e.preventDefault(); // diz a quem mandou que o texto ficou aqui
      insertText(d.text);
    };
    window.addEventListener(CHAT_INSERT, f);
    const kept = takeDictated(store, pane); // ditado com este chat fechado
    if (kept) insertText(kept);
    return () => window.removeEventListener(CHAT_INSERT, f);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pane, dictationElsewhere]);

  // anexos: o Go salva (sem colar no terminal) e o texto/caminho entra no cursor do campo
  const attachFiles = async (files: File[]) => {
    const ta = inputRef.current;
    let start = ta?.selectionStart ?? draftRef.current.length;
    let end = ta?.selectionEnd ?? start;
    for (const f of files) {
      const plan = attachPlan(f);
      if ("error" in plan) {
        setNote(plan.error);
        continue;
      }
      try {
        const r = await conn.upload<{ text: string; path?: string; wsl?: boolean }>(chatUploadURL(plan.plan, pane), f, plan.plan.contentType);
        const text = r.text || (r.path ? attachPathText(r.path, !!r.wsl) : "");
        if (!text) continue;
        const ins = insertAtSelection(draftRef.current, start, end, text);
        draftRef.current = ins.value;
        setDraft(ins.value);
        start = end = ins.cursor;
        const isImg = plan.kind === "image" && isImageFile(f);
        const chip: ChatChip = { id: ++chipSeq.current, text, thumb: isImg ? URL.createObjectURL(f) : "", file: !isImg, name: f.name || (isImg ? "imagem" : "arquivo") };
        setChips((c) => [...c, chip]);
        setNote("");
        window.setTimeout(() => {
          inputRef.current?.focus();
          inputRef.current?.setSelectionRange(ins.cursor, ins.cursor);
        }, 0);
      } catch (e) {
        setNote(`Não foi possível anexar ${plan.kind === "image" ? "a imagem" : "o arquivo"}: ${(e as Error).message}`);
      }
    }
  };

  const onPaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const files = filesFromTransfer(e.clipboardData);
    if (!files.length) return; // texto (inclusive várias linhas) segue o colar normal
    e.preventDefault();
    void attachFiles(files);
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
    const files = filesFromTransfer(e.dataTransfer);
    if (files.length) void attachFiles(files);
  };

  const dropChip = (id: number) => {
    const r = removeChip(chipsRef.current, draftRef.current, id);
    const gone = chipsRef.current.find((c) => c.id === id);
    if (gone?.thumb) URL.revokeObjectURL(gone.thumb);
    setChips(r.chips);
    setDraft(r.draft);
  };

  const clearAfterSend = () => {
    setDraft("");
    writeDraft(store, keyRef.current, "", Date.now());
    chipsRef.current.forEach((c) => c.thumb && URL.revokeObjectURL(c.thumb));
    setChips([]);
  };

  const hasText = draft.trim() !== "";
  const button = primaryButton({ busy, hasText, queueOn });
  /** `guard`: com uma pergunta do agente aberta na tela, vai para a fila ou não vai (o texto escolheria uma opção). */
  const deliver = async (text: string, guard = false): Promise<{ ok: boolean; note: string }> => {
    const asking = guard && screenLooksLikePrompt(conn.lastScreenText(pane));
    const how = sendDecision({ text, readOnly, busy: busy || asking, queueOn });
    if (how === "none") return { ok: false, note: "" };
    if (how === "queue" && queue) {
      try {
        await queue.add(text);
      } catch (e) {
        return { ok: false, note: `Não entrou na fila: ${(e as Error).message}. O texto continua aqui.` };
      }
      onSent();
      return { ok: true, note: "Na fila: o Studio manda quando o agente ficar pronto." };
    }
    if (asking) return { ok: false, note: "O agente espera uma escolha no terminal. Responda lá primeiro; o texto continua aqui." };
    if (!conn.paste(pane, text)) return { ok: false, note: "Sem conexão com o PC. O texto continua aqui." };
    // como o campo do celular: o Enter vai depois de uma pausa, para o agente separar a colagem
    window.setTimeout(() => conn.send(pane, "\r"), chatEnterDelayMs(text));
    onSent();
    return { ok: true, note: isSlashCommand(text) ? "Comandos com / podem abrir uma tela do agente que o chat não mostra: confira no terminal." : "" };
  };
  const send = () => {
    const text = draft.replace(/\s+$/u, "");
    if (!text.trim() || readOnly) return;
    void deliver(text).then((r) => {
      if (r.ok) clearAfterSend();
      setNote(r.note);
    });
  };

  const stop = () => {
    if (readOnly) return;
    if (!conn.send(pane, ESC_BYTE)) setNote("Sem conexão com o PC: não deu para interromper.");
    else if (kind === "opencode") window.setTimeout(() => conn.send(pane, ESC_BYTE), 150); // ele pede Esc duas vezes
  };

  const onKey = (e: RKeyboardEvent<HTMLTextAreaElement>) => {
    const act = composerKeyAction({ ...e, isComposing: e.nativeEvent.isComposing });
    if (act === "send") {
      e.preventDefault();
      send();
    } else if (act === "newline") {
      e.preventDefault();
      const ta = e.currentTarget;
      const r = insertNewline(ta.value, ta.selectionStart, ta.selectionEnd);
      setDraft(r.value);
      requestAnimationFrame(() => ta.setSelectionRange(r.cursor, r.cursor));
    }
  };

  const line = contextLine(usage, ctxWindow, providerWindow, !kind);
  const ctx = plain ? line.replace(" · ", ", ") : line;
  const badge = queue ? queueBadge(queue.count) : "";
  const provider = !isRemote() && !kind && <ClaudeStudioChip conn={conn} pane={pane} readOnly={readOnly} onMessage={setNote} />;
  const queued = badge && (
    <button type="button" className="bc-qbadge" title="Abrir a fila de mensagens" onClick={() => queue?.open()}>
      {badge}
    </button>
  );
  const parts = clean ? contextParts(usage, ctxWindow, providerWindow, !kind) : null;
  const enterTip = clean ? "Enter; Shift ou Alt+Enter quebra a linha" : "Enter";
  // no estilo Fluido o rodapé fica fora da caixa do campo
  const foot = (
    <div className="bc-composer-foot">
      <span className="bc-foot-l">
        <span className="bc-state" data-busy={busy || undefined} role="status">
          <span className="bc-state-dot" aria-hidden />
          {busy ? (
            <>
              {agent} está trabalhando
              <span className="bc-dots" aria-hidden>
                <i />
                <i />
                <i />
              </span>
            </>
          ) : (
            `${agent} pronto`
          )}
        </span>
        {ctx && (
          <span className="bc-ctx" title="Tokens da última resposta do agente (entrada + cache), lidos da conversa gravada">
            {ctx}
          </span>
        )}
        {provider}
      </span>
      <span className="bc-foot-r">
        {queued}
        <span className="bc-hint">{plain ? "Enter envia, Shift/Alt+Enter quebra a linha" : "Enter envia · Shift/Alt+Enter quebra a linha"}</span>
      </span>
    </div>
  );

  return (
    <div className="bc-composer-wrap" onDragOver={onDragOver} onDragLeave={() => setDragOver(false)} onDrop={onDrop}>
      {note && (
        <div className="bc-note" role="status">
          {note}
        </div>
      )}
      <div className={cn("bc-composer", dragOver && "bc-composer-drag")} data-disabled={readOnly || undefined}>
        {chips.length > 0 && (
          <div className="bc-attach">
            {chips.map((c) => (
              <span key={c.id} className="bc-attach-chip" data-file={c.file || undefined}>
                {c.file ? (
                  <span className="bc-attach-ico" aria-hidden>
                    <FileText size={16} />
                  </span>
                ) : (
                  <button
                    type="button"
                    className="bc-attach-view"
                    title="Abrir a imagem"
                    aria-label={`Abrir ${c.name}`}
                    onClick={() => {
                      const imgs = chips.filter((x) => x.thumb);
                      onViewImages?.(imgs.map((x) => ({ src: x.thumb, name: x.name })), imgs.indexOf(c));
                    }}
                  >
                    <img src={c.thumb} alt="" />
                  </button>
                )}
                <span className="bc-attach-name" title={c.name}>
                  {c.name}
                </span>
                <button type="button" aria-label={`Tirar ${c.name}`} title="Tirar este anexo da mensagem" onClick={() => dropChip(c.id)}>
                  <X size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <textarea
          ref={inputRef}
          value={draft}
          rows={1}
          disabled={readOnly}
          placeholder={readOnly ? "Somente leitura" : `Escreva ao ${agent}…`}
          aria-label="Mensagem ao agente"
          className="bc-input"
          style={{ height: LINE + PAD }}
          onChange={(e) => {
            setDraft(e.target.value);
            setChips((c) => pruneChips(c, e.target.value));
          }}
          onKeyDown={onKey}
          onPaste={onPaste}
        />
        <div className="bc-tools">
          <input
            ref={fileRef}
            type="file"
            multiple
            hidden
            tabIndex={-1}
            aria-hidden
            onChange={(e) => {
              const fl = Array.from(e.target.files ?? []);
              e.target.value = "";
              if (fl.length) void attachFiles(fl);
            }}
          />
          <button type="button" className="bc-tool" disabled={readOnly} aria-label="Anexar arquivo" title="Anexar arquivo ou imagem (também dá para soltar aqui)" onClick={() => fileRef.current?.click()}>
            {clean ? <Plus size={16} /> : <Paperclip size={17} />}
          </button>
          <button
            type="button"
            className="bc-tool"
            disabled={readOnly}
            aria-label="Ditar por voz"
            title="Ditar por voz: o texto entra no campo para você revisar"
            onClick={() => window.dispatchEvent(new CustomEvent(SPEAK_REQUEST, { detail: { pane } }))}
          >
            <Mic size={clean ? 15 : 17} />
          </button>
          {clean && provider}
          <span className="bc-tools-gap" />
          {clean && queued}
          {parts && (
            <span className="bc-ctx" title="Modelo e tokens da última resposta do agente (entrada + cache), lidos da conversa gravada">
              {parts.model && <span className="cl-ctx-model">{parts.model}</span>}
              <span>{parts.count}</span>
            </span>
          )}
          {button === "stop" ? (
            <button type="button" className="bc-send bc-stop" disabled={readOnly} aria-label="Parar" title="Parar (Esc interrompe)" onClick={stop}>
              <Square size={12} fill="currentColor" strokeWidth={0} />
            </button>
          ) : (
            <button
              type="button"
              className="bc-send"
              disabled={readOnly || !hasText}
              aria-label={button === "queue" ? "Enfileirar" : "Enviar"}
              title={button === "queue" ? `Agente ocupado: entra na fila (${enterTip})` : `Enviar (${enterTip})`}
              onClick={send}
            >
              <ArrowUp size={16} strokeWidth={2.4} />
            </button>
          )}
        </div>
        {!fluid && !clean && foot}
      </div>
      {fluid && !clean && foot}
    </div>
  );
});

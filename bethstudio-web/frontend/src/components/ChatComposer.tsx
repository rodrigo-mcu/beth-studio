import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type KeyboardEvent as RKeyboardEvent } from "react";
import { ArrowUp, FileText, Paperclip, Plus, Square, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { insertAtSelection, pruneChips, removeChip, type ChatChip } from "@/lib/chatAttach";
import { filesFromTransfer, isImageFile } from "@/lib/pasteMedia";
import { composerKeyAction, insertNewline } from "@/lib/chat";
import { growRows } from "@/lib/chatView";
import { draftAfterKeyChange, draftKey, joinDraft, readDraft, writeDraft, type DraftStorage } from "@/lib/chatDraft";
import {
  attachPathText,
  attachPlan,
  chatUploadURL,
  CHAT_INSERT,
  ESC_BYTE,
  parseInsert,
  primaryButton,
  queueBadge,
  CHAT_DICTATE,
  parseSpeakRequest,
  sendDecision,
} from "@/lib/chatCompose";
import { deliverToChat, takeDictated } from "@/lib/speakTarget";
import { chatDraft, chatOutbox } from "@/lib/chatOutbox";
import { answersInTerminal, commandSkipsQueue, enterOnSlash, showCompact, slashCommandOf, slashFill, type SlashItem } from "@/lib/chatSlash";
import { acceptsSuggestion, claudeSuggestion, watchSuggestion } from "@/lib/chatSuggest";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { isRemote } from "@/lib/remote";
import { ClaudeStudioChip } from "./ClaudeStudioChip";
import { contextLine, contextPercent, windowSize, type ChatUsage, type ContextWindow } from "@/lib/chatContext";
import { contextParts } from "@/lib/chatClean";
import { cn } from "@/lib/utils";
import { DICT_SEND, DictationBar, MicButton, useDictation } from "./Dictation";
import { SLASH_LIST_ID, SlashMenu, useSlash } from "./SlashMenu";

// Campo de mensagem do chat: caixa arredondada que cresce até 8 linhas, anexar, microfone (o "Falar"),
// enviar/parar, estado do agente, contexto e as miniaturas dos anexos. Enter envia; Shift, Alt ou
// Ctrl+Enter quebram a linha. Ao enviar, o campo fica livre na hora: quem entrega e mostra o estado é a lista de
// envios (lib/chatOutbox.ts, desenhada na conversa por ChatPending).
// O rascunho fica guardado por conversa (sobrevive à troca de aba e ao F5); nunca vai a log.

const LINE = 21; // line-height do campo, em px
const PAD = 20; // padding vertical somado
const MAX_ROWS = 8;

// terminais cujo ditado era para ser enviado, mas o chat saiu da tela antes: o texto espera no campo, com o aviso
const unsent = new Set<number>();
const UNSENT = "O ditado não foi enviado: você saiu desta conversa antes de ele ficar pronto. Confira e envie.";

export interface ComposerHandle {
  setText: (t: string) => void;
  /** devolve ao campo um texto que não foi, sem apagar o que já está escrito */
  putBack: (t: string) => void;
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
    /** pedido de permissão na tela: o Enter da mensagem responderia a ele */
    permissionOpen?: boolean;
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
    /** a conversa e a última mensagem na tela: quem casa o envio com a conversa parte daqui */
    mark: () => { session: string; seq: number };
    /** pasta do terminal */
    cwd?: string;
    /** nome da conversa, para o histórico do ditado */
    title?: string;
    onShowTerminal: () => void;
    /** true = quem recebe o ditado agora é a janela do Responder */
    dictationElsewhere?: { current: boolean };
    onSent: () => void;
    onViewImages?: (images: { src: string; name: string }[], start: number) => void;
  }
>(function ChatComposer({ conn, pane, session, readOnly, permissionOpen = false, busy, agent, kind = "", fluid = false, plain = false, clean = false, usage, ctxWindow, providerWindow, queue, mark, cwd, title, onShowTerminal, dictationElsewhere, onSent, onViewImages }, ref) {
  const key = draftKey(session, pane);
  const keyRef = useRef(key);
  const [draft, setDraft] = useState(() => readDraft(store, key));
  const [note, setNoteText] = useState("");
  const [toTerminal, setToTerminal] = useState(false); // o aviso traz o caminho para o terminal
  const setNote = (m: string, terminal = false) => {
    setNoteText(m);
    setToTerminal(terminal);
  };
  const [askCompact, setAskCompact] = useState(false);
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
    putBack: (t) => {
      setDraft((d) => joinDraft(d, t));
      window.setTimeout(() => inputRef.current?.focus(), 0);
    },
    deliver: async (t) => deliver(t, true),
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

  // a sugestão que o Claude Code mostra apagada na caixa do terminal (lib/chatSuggest.ts): só com o campo
  // vazio e o agente parado; fora disso nem lê a tela
  const canSuggest = !readOnly && !busy && draft === "" && (!kind || kind === "claude");
  const [suggestion, setSuggestion] = useState("");
  // a que estava na tela ao enviar ainda fica lá um instante: não volta ao campo
  const usedSuggestion = useRef("");
  useEffect(() => {
    if (busy) usedSuggestion.current = "";
  }, [busy]);
  useEffect(() => {
    if (!canSuggest) return;
    const stop = watchSuggestion(conn, pane, (t) => {
      if (t && t === usedSuggestion.current) return setSuggestion("");
      usedSuggestion.current = "";
      setSuggestion(t);
    });
    return () => {
      stop();
      setSuggestion("");
    };
  }, [conn, pane, canSuggest]);
  const ghost = canSuggest ? suggestion : "";
  /** só preenche o campo, com o cursor no fim; quem envia é a pessoa */
  const takeSuggestion = () => {
    if (!ghost) return;
    setDraft(ghost);
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(ghost.length, ghost.length);
    }, 0);
  };

  // cresce com o texto (ou a sugestão), até 8 linhas (depois rola dentro do campo)
  useLayoutEffect(() => {
    const ta = inputRef.current;
    if (!ta) return;
    ta.style.height = "auto";
    const rows = growRows(ta.scrollHeight - PAD, LINE, MAX_ROWS);
    ta.style.height = `${rows * LINE + PAD}px`;
    ta.style.overflowY = ta.scrollHeight - PAD > MAX_ROWS * LINE ? "auto" : "hidden";
  }, [draft, ghost]);

  // libera as miniaturas ao sair do chat
  useEffect(() => () => chipsRef.current.forEach((c) => c.thumb && URL.revokeObjectURL(c.thumb)), []);

  const insertText = (text: string, focus = true) => {
    const ta = inputRef.current;
    const start = ta?.selectionStart ?? draftRef.current.length;
    const end = ta?.selectionEnd ?? start;
    const ins = insertAtSelection(draftRef.current, start, end, text);
    draftRef.current = ins.value;
    setDraft(ins.value);
    if (!focus) return;
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(ins.cursor, ins.cursor);
    }, 0);
  };

  // ---- ditado aqui mesmo (Dictation) ----
  const dict = useDictation(`p:${pane}`, setNote);
  const sendTo = useRef({ pane, session }); // a conversa onde a pessoa mandou enviar o ditado
  const field = {
    key: `p:${pane}`,
    willSend: dict.willSend,
    insert: (msg: string, _body: string, _notice: string, heard: boolean) => {
      const go = dict.takeSend();
      insertText(msg, !go); // enviando, não tira o foco de onde a pessoa estiver
      if (!go) return;
      const to = sendTo.current;
      if (!heard) setNote("Nenhum som foi captado, então o texto não foi enviado. Confira antes de enviar.");
      else if (to.pane !== pane || (to.session && to.session !== session)) setNote("A conversa deste terminal mudou durante a transcrição, então o texto não foi enviado. Confira antes de enviar.");
      else send(true);
    },
    // o chat saiu da tela: se ele já voltou, o campo novo pega; senão fica guardado para quando abrir
    whenGone: (msg: string) => {
      if (dict.willSend()) unsent.add(pane);
      const offer = () => !window.dispatchEvent(new CustomEvent(CHAT_INSERT, { cancelable: true, detail: { pane, text: msg } }));
      deliverToChat(store, pane, msg, offer, Date.now());
    },
  };
  const dictToggle = useRef(dict.toggle);
  dictToggle.current = dict.toggle;
  useEffect(() => {
    const f = (e: Event) => {
      if (parseSpeakRequest((e as CustomEvent).detail) !== pane || readOnly || dictationElsewhere?.current) return;
      e.preventDefault(); // diz ao App que não precisa da janela
      dictToggle.current();
    };
    window.addEventListener(CHAT_DICTATE, f);
    return () => window.removeEventListener(CHAT_DICTATE, f);
  }, [pane, readOnly, dictationElsewhere]);

  // texto ditado na janela "Falar", ou aqui antes de o chat sair da tela: entra no cursor para revisar, não é enviado
  useEffect(() => {
    const f = (e: Event) => {
      const d = parseInsert((e as CustomEvent).detail);
      if (!d || d.pane !== pane || dictationElsewhere?.current) return;
      e.preventDefault(); // diz a quem mandou que o texto ficou aqui
      insertText(d.text);
      setNote(unsent.delete(pane) ? UNSENT : "");
    };
    window.addEventListener(CHAT_INSERT, f);
    const kept = takeDictated(store, pane); // ditado com este chat fechado
    if (kept) insertText(kept);
    if (unsent.delete(pane) && kept) setNote(UNSENT);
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
    usedSuggestion.current = claudeSuggestion(conn.lastScreenText(pane));
    setDraft("");
    writeDraft(store, keyRef.current, "", Date.now());
    chipsRef.current.forEach((c) => c.thumb && URL.revokeObjectURL(c.thumb));
    setChips([]);
  };

  const hasText = draft.trim() !== "";
  const button = primaryButton({ busy, hasText, queueOn });
  const slash = useSlash(conn, pane, !readOnly && (!kind || kind === "claude"), draft);
  /**
   * Entrega e devolve na hora: null = está na lista de envios (ou na fila do Studio), que mostra o que houver;
   * texto = não saiu, e por quê. `guard`: com uma pergunta do agente aberta na tela, vai para a fila ou não vai
   * (o texto escolheria uma opção). Comando da lista é sempre assim.
   */
  const deliver = (text: string, guard = false): string | null => {
    if (readOnly) return "Este terminal está somente leitura.";
    const cmd = slashCommandOf(slash.all, text);
    const asking = permissionOpen || ((guard || !!cmd) && screenLooksLikePrompt(conn.lastScreenText(pane)));
    const direct = commandSkipsQueue({ command: !!cmd, waiting: queue?.count ?? 0, asking });
    const how = sendDecision({ text, readOnly, busy: (busy && !direct) || asking, queueOn });
    if (how === "none") return "A mensagem está vazia.";
    const d = chatDraft(pane, text, mark(), { cwd, command: !!cmd });
    if (how === "queue" && queue) void chatOutbox.hold(d, () => queue.add(text));
    else if (asking) return "O agente espera uma escolha no terminal. Responda lá primeiro; o texto continua aqui.";
    else chatOutbox.send(conn, d);
    onSent();
    if (cmd && answersInTerminal(cmd, text)) setNote(`${cmd.name} abre no terminal: o resultado não aparece na conversa.`, true);
    else setNote("");
    return null;
  };
  const send = (guard = false) => {
    const text = draftRef.current.replace(/\s+$/u, "");
    if (!text.trim() || readOnly) return;
    const why = deliver(text, guard);
    if (why) setNote(why, /terminal/.test(why));
    else clearAfterSend();
  };

  /** A seta e o Enter: durante a gravação, terminam o ditado e enviam tudo junto. */
  const submit = () => {
    if (readOnly || !dict.finish()) return send();
    if (!dict.sending) sendTo.current = { pane, session };
    inputRef.current?.focus(); // a seta fica desligada: o Esc continua valendo daqui
  };

  const pickSlash = (c: SlashItem) => {
    const t = slashFill(c);
    setDraft(t);
    if (!c.needsText && !c.hint) slash.close();
    window.setTimeout(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(t.length, t.length);
    }, 0);
  };

  const stop = () => {
    if (readOnly) return;
    if (!conn.send(pane, ESC_BYTE)) setNote("Sem conexão com o PC: não deu para interromper.");
    else if (kind === "opencode") window.setTimeout(() => conn.send(pane, ESC_BYTE), 150); // ele pede Esc duas vezes
  };

  const onKey = (e: RKeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Escape" && dict.active && (dict.sending || !slash.shown)) {
      e.preventDefault();
      e.stopPropagation();
      dict.cancel();
      return;
    }
    if (slash.shown && !e.nativeEvent.isComposing && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey) {
      const n = slash.shown.length;
      const picked = slash.shown[slash.at] ?? null;
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (step) {
        e.preventDefault();
        slash.setAt(slash.at < 0 ? (step > 0 ? 0 : n - 1) : (slash.at + step + n) % n);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        slash.close();
        return;
      }
      if ((e.key === "Tab" && picked) || (e.key === "Enter" && picked && enterOnSlash(draft, picked) === "fill")) {
        e.preventDefault();
        pickSlash(picked);
        return;
      }
    }
    if (ghost && acceptsSuggestion({ key: e.key, shiftKey: e.shiftKey, ctrlKey: e.ctrlKey, altKey: e.altKey, metaKey: e.metaKey, isComposing: e.nativeEvent.isComposing })) {
      e.preventDefault();
      takeSuggestion();
      return;
    }
    const act = composerKeyAction({ ...e, isComposing: e.nativeEvent.isComposing });
    if (act === "send") {
      e.preventDefault();
      submit();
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
  const pct = usage && usage.tokens > 0 ? contextPercent(usage.tokens, usage.limit || (kind ? null : windowSize(ctxWindow, usage.tokens, usage.model, providerWindow))) : null;
  const compact = !readOnly && showCompact(pct, kind) && (
    <button type="button" className="bs-compact" aria-expanded={askCompact} title="Resume a conversa e libera contexto (/compact)" onClick={() => setAskCompact(!askCompact)}>
      Compactar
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
        {compact}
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
          {toTerminal && (
            <button type="button" className="bs-link" onClick={onShowTerminal}>
              Ir para o terminal
            </button>
          )}
        </div>
      )}
      {dict.behind && (
        <div className="bc-note" role="status">
          Transcrevendo o que você ditou…
        </div>
      )}
      {askCompact && compact && (
        <div
          className="bs-ask"
          role="group"
          aria-label="Compactar a conversa"
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            e.stopPropagation();
            setAskCompact(false);
          }}
        >
          <span>Compactar a conversa? O {agent} troca o histórico por um resumo e segue daqui.{busy ? " Acontece quando ele terminar o que está fazendo." : ""}</span>
          <button type="button" className="bd-btn" onClick={() => setAskCompact(false)}>
            Cancelar
          </button>
          <button
            type="button"
            autoFocus
            className="bd-btn bd-btn--go"
            onClick={() => {
              setAskCompact(false);
              const why = deliver("/compact", true);
              if (why) setNote(why, true);
              inputRef.current?.focus();
            }}
          >
            Compactar
          </button>
        </div>
      )}
      {slash.shown && <SlashMenu items={slash.shown} at={slash.at} onPick={pickSlash} onHover={slash.setAt} />}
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
        {dict.on && <DictationBar conn={conn} pane={pane} label={title} field={field} ctl={dict} onNote={setNote} />}
        <textarea
          ref={inputRef}
          value={draft}
          rows={1}
          disabled={readOnly}
          placeholder={readOnly ? "Somente leitura" : ghost || `Escreva ao ${agent}…`}
          aria-label="Mensagem ao agente"
          aria-description={ghost ? `Sugestão do ${agent}: ${ghost}. Tab põe no campo.` : undefined}
          aria-autocomplete={slash.shown ? "list" : undefined}
          aria-controls={slash.shown ? SLASH_LIST_ID : undefined}
          aria-activedescendant={slash.shown && slash.at >= 0 ? `${SLASH_LIST_ID}-${slash.at}` : undefined}
          className="bc-input"
          style={{ height: LINE + PAD }}
          onChange={(e) => {
            setDraft(e.target.value);
            setChips((c) => pruneChips(c, e.target.value));
          }}
          onKeyDown={onKey}
          onPaste={onPaste}
          onBlur={slash.close}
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
          <MicButton conn={conn} pane={pane} ctl={dict} size={clean ? 15 : 17} className="bc-tool" disabled={readOnly} onNote={setNote} />
          {clean && provider}
          {ghost && (
            <button type="button" className="bs-suggest" aria-label={`Usar a sugestão: ${ghost}`} title={`Põe a sugestão do ${agent} no campo, sem enviar (Tab ou seta para a direita)`} onClick={takeSuggestion}>
              Usar <kbd>Tab</kbd>
            </button>
          )}
          <span className="bc-tools-gap" />
          {clean && queued}
          {parts && (
            <span className="bc-ctx" title="Modelo e tokens da última resposta do agente (entrada + cache), lidos da conversa gravada">
              {parts.model && <span className="cl-ctx-model">{parts.model}</span>}
              <span>{parts.count}</span>
            </span>
          )}
          {clean && compact}
          {/* ditando, só a seta: o Parar volta quando o ditado termina ou é cancelado */}
          {button === "stop" && !dict.active && (
            <button type="button" className="bc-send bc-stop" disabled={readOnly} aria-label={`Parar o ${agent}`} title={`Interrompe o ${agent}, como o Esc no terminal${dict.on ? ". Não mexe no ditado" : ""}`} onClick={stop}>
              <Square size={12} fill="currentColor" strokeWidth={0} />
            </button>
          )}
          {(button !== "stop" || dict.active) && (
            <button
              type="button"
              className="bc-send"
              disabled={readOnly || dict.sending || (!hasText && !dict.recording)}
              aria-label={dict.sending ? "Transcrevendo para enviar" : dict.recording ? DICT_SEND : button === "queue" ? "Enfileirar" : "Enviar"}
              title={dict.sending ? "Transcrevendo: envia ao terminar (Esc cancela)" : dict.recording ? DICT_SEND : button === "queue" ? `Agente ocupado: entra na fila (${enterTip})` : `Enviar (${enterTip})`}
              onClick={submit}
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

import { forwardRef, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type KeyboardEvent as RKeyboardEvent } from "react";
import { ArrowUp, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { chatImageURL, imageFilesFrom, imageProblem, insertAtSelection, pruneChips, removeChip, type ChatChip } from "@/lib/chatAttach";
import { imageContentType } from "@/lib/pasteMedia";
import { chatEnterDelayMs, composerKeyAction, insertNewline, isSlashCommand } from "@/lib/chat";
import { growRows } from "@/lib/chatView";
import { cn } from "@/lib/utils";

// Campo de mensagem do chat: caixa arredondada que cresce até 8 linhas, botão de enviar,
// estado do agente (trabalhando/pronto) e as miniaturas das imagens coladas.
// Enter envia; Shift, Alt ou Ctrl+Enter quebram a linha. O texto vai ao PTY como colar + Enter (igual ao celular).

const LINE = 21; // line-height do campo, em px
const PAD = 20; // padding vertical somado
const MAX_ROWS = 8;

export interface ComposerHandle {
  setText: (t: string) => void;
  focus: () => void;
}

export const ChatComposer = forwardRef<
  ComposerHandle,
  { conn: Connection; pane: number; readOnly: boolean; busy: boolean; agent: string; onSent: () => void; onViewImages?: (images: { src: string; name: string }[], start: number) => void }
>(function ChatComposer({ conn, pane, readOnly, busy, agent, onSent, onViewImages }, ref) {
  const [draft, setDraft] = useState("");
  const [note, setNote] = useState("");
  const [chips, setChips] = useState<ChatChip[]>([]);
  const [dragOver, setDragOver] = useState(false);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const chipsRef = useRef<ChatChip[]>([]);
  chipsRef.current = chips;
  const draftRef = useRef("");
  draftRef.current = draft;
  const chipSeq = useRef(0);

  useImperativeHandle(ref, () => ({
    setText: (t) => {
      setDraft(t);
      window.setTimeout(() => inputRef.current?.focus(), 0);
    },
    focus: () => inputRef.current?.focus(),
  }));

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

  const canSend = !readOnly && draft.trim() !== "";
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
    onSent();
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
              <span key={c.id} className="bc-attach-chip">
                <button
                  type="button"
                  className="bc-attach-view"
                  title="Abrir a imagem"
                  aria-label={`Abrir ${c.name}`}
                  onClick={() => onViewImages?.(chips.map((x) => ({ src: x.thumb, name: x.name })), chips.indexOf(c))}
                >
                  <img src={c.thumb} alt="" />
                </button>
                <span className="bc-attach-name">{c.name}</span>
                <button type="button" aria-label={`Tirar ${c.name}`} title="Tirar esta imagem da mensagem" onClick={() => dropChip(c.id)}>
                  <X size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <div className="bc-composer-row">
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
          <button type="button" className="bc-send" disabled={!canSend} aria-label="Enviar" title="Enviar (Enter)" onClick={send}>
            <ArrowUp size={16} strokeWidth={2.4} />
          </button>
        </div>
        <div className="bc-composer-foot">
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
          <span className="bc-hint">Enter envia · Shift/Alt+Enter quebra a linha</span>
        </div>
      </div>
    </div>
  );
});

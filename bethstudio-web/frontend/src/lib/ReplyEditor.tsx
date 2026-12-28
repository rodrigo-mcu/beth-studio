import { forwardRef, useImperativeHandle, useLayoutEffect, useRef, type KeyboardEvent } from "react";
import { dictateInto, enterEdit, isQuotedLine } from "./chatReply.ts";

// Campo do "Responder", o mesmo no PC e no celular: um textarea comum por cima de uma cópia do texto, que
// pinta as linhas citadas. A cópia também dá a altura; quem rola é a caixa. As cores são do CSS de cada página.

export interface ReplyEditorHandle {
  focus: () => void;
  /** texto ditado, no cursor */
  dictate: (text: string) => void;
}

interface Props {
  value: string;
  onChange: (v: string) => void;
  onSend: () => void;
}

export const ReplyEditor = forwardRef<ReplyEditorHandle, Props>(function ReplyEditor({ value, onChange, onSend }, ref) {
  const area = useRef<HTMLTextAreaElement>(null);
  const copy = useRef<HTMLDivElement>(null);
  const caret = useRef<number | null>(null); // para onde vai o cursor depois de o texto mudar por aqui

  const show = (at: number) => {
    const n = (area.current?.value ?? "").slice(0, at).split("\n").length - 1;
    copy.current?.children[n]?.scrollIntoView({ block: "nearest" });
  };
  const goTo = (at: number) => {
    area.current?.setSelectionRange(at, at);
    show(at);
  };

  // abre com o cursor no fim, na linha vazia
  useLayoutEffect(() => {
    area.current?.focus({ preventScroll: true });
    goTo(area.current?.value.length ?? 0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useLayoutEffect(() => {
    if (caret.current === null) return;
    goTo(caret.current);
    caret.current = null;
  }, [value]);

  useImperativeHandle(ref, () => ({
    focus: () => area.current?.focus(),
    dictate: (text) => {
      const ta = area.current;
      if (!ta) return;
      const r = dictateInto(ta.value, ta.selectionStart, ta.selectionEnd, text);
      caret.current = r.cursor;
      onChange(r.value);
      ta.focus();
    },
  }));

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      onSend();
      return;
    }
    const ta = e.currentTarget;
    const ed = enterEdit(ta.value, ta.selectionStart, ta.selectionEnd);
    if (!ed) return;
    e.preventDefault();
    ta.setSelectionRange(ed.from, ed.to);
    // execCommand mantém o Ctrl+Z do campo
    if (document.execCommand("insertText", false, ed.text)) goTo(ed.cursor);
    else {
      caret.current = ed.cursor;
      onChange(ta.value.slice(0, ed.from) + ed.text + ta.value.slice(ed.to));
    }
  };

  return (
    <div className="rp-ed">
      <div className="rp-ed__in">
        <div ref={copy} className="rp-copy" aria-hidden="true">
          {value.split("\n").map((l, i) => (
            <div key={i} data-q={isQuotedLine(l) || undefined}>
              {l || "\u200b"}
            </div>
          ))}
        </div>
        <textarea
          ref={area}
          className="rp-area"
          aria-label="Sua resposta. As linhas que começam com > são a mensagem citada."
          value={value}
          spellCheck
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={onKey}
        />
      </div>
    </div>
  );
});

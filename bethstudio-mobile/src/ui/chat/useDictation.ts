import { useCallback, useEffect, useRef, useState } from "react";
import type { ChatController } from "@/chat/controller";
import { applyCorrection, correct, placeTake, takesFor } from "@/chat/dictation";
import type { DraftStore } from "@/chat/drafts";
import type { Take } from "@/voice/queue";
import { voice } from "@/voice/service";

/**
 * Texto do microfone do app direto no campo nativo. `active`: a tela está à vista (com a página aberta por
 * cima, quem recebe é ela). O áudio só é apagado depois que o texto está gravado no rascunho.
 */
export function useDictation(chat: ChatController, drafts: DraftStore, pane: number, takes: Take[], active: boolean) {
  const [correcting, setCorrecting] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  const handled = useRef(new Set<string>());
  const ac = useRef<AbortController | null>(null);
  const skip = useCallback(() => ac.current?.abort(), []);

  const place = useCallback(
    async (t: Take) => {
      if (!t.text) return;
      if (!(await placeTake(t, pane, drafts, (id) => voice.delivered(id)))) {
        voice.notice("O texto está no campo, mas o aparelho não conseguiu guardá-lo. O áudio continua na lista.", true);
        return;
      }
      setNote(null);
      const v = chat.voice;
      if (!v?.llm_enabled || ac.current) return; // com outra correção em andamento, entra como veio
      const mine = new AbortController();
      ac.current = mine;
      setCorrecting(true);
      const before = drafts.get(pane).text;
      try {
        applyCorrection(drafts, pane, before, t.text, await correct(chat.api, pane, t.text, { signal: mine.signal, timeoutSec: v.correct_timeout_sec }));
      } catch (e) {
        if (!mine.signal.aborted) setNote(`Correção não aplicada: ${e instanceof Error ? e.message : String(e)}`);
      } finally {
        ac.current = null;
        setCorrecting(false);
      }
    },
    [chat, drafts, pane],
  );

  useEffect(() => {
    if (!active) return;
    for (const t of takesFor(takes, pane)) {
      if (handled.current.has(t.id)) continue;
      handled.current.add(t.id);
      void place(t);
    }
  }, [active, takes, pane, place]);

  // saiu da tela: o que foi ouvido já está no campo; a correção não chega mais
  useEffect(() => (active ? skip : undefined), [active, skip]);

  return { correcting, skip, note, place };
}

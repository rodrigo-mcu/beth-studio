import { useCallback, useEffect, useRef, useState } from "react";
import { saveImage } from "@/chat/clipboardNative";
import type { ChatController } from "@/chat/controller";
import { parseDataImage } from "@/chat/paste";
import { chatTexts } from "@/chat/texts";

export interface Attachment {
  id: number;
  /** o arquivo no aparelho, para a miniatura */
  uri: string;
  /** o link que o PC devolveu; null = subindo */
  link: string | null;
  error: string | null;
}

/** As imagens coladas que vão junto da próxima mensagem. Como na página, valem enquanto a tela está aberta. */
export function useAttachments(chat: ChatController) {
  const [list, setList] = useState<Attachment[]>([]);
  const [failed, setFailed] = useState<string | null>(null);
  const seq = useRef(0);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const add = useCallback(
    (data: string) => {
      const img = parseDataImage(data);
      let uri = "";
      try {
        if (img) uri = saveImage(img.base64, img.mime);
      } catch {
        uri = "";
      }
      if (!img || !uri) return setFailed(chatTexts().pasteImageFailed);
      setFailed(null);
      const id = ++seq.current;
      setList((l) => [...l, { id, uri, link: null, error: null }]);
      const patch = (p: Partial<Attachment>) => {
        if (alive.current) setList((l) => l.map((a) => (a.id === id ? { ...a, ...p } : a)));
      };
      void chat.uploadImage(uri, img.mime).then(
        (link) => patch({ link }),
        (e: unknown) => patch({ error: e instanceof Error ? e.message : String(e) }),
      );
    },
    [chat],
  );
  const remove = useCallback((id: number) => setList((l) => l.filter((a) => a.id !== id)), []);
  const clear = useCallback(() => setList([]), []);

  return {
    list,
    add,
    remove,
    clear,
    error: failed ?? list.find((a) => a.error)?.error ?? null,
    uploading: list.some((a) => a.link === null && a.error === null),
    links: list.flatMap((a) => (a.link ? [a.link] : [])),
  };
}

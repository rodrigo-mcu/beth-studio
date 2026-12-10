import { useEffect, useState } from "react";
import { ArrowLeftRight, AudioLines } from "lucide-react";
import { nativeMenu, nativeQueue, NATIVE_QUEUE_EVENT, openNativeServer, openNativeTakes, type NativeQueue } from "@/lib/phoneNative";

// Itens do app nativo dentro dos menus da página (uma tarja só: lib/phoneNative.ts). No navegador
// comum e no app antigo, nada aparece.

/** O app leva o menu dele para a página, e a fila de envio dele. */
export function useNativeMenu(): { on: boolean; queue: NativeQueue } {
  const [on, setOn] = useState(() => nativeMenu());
  const [queue, setQueue] = useState(() => nativeQueue());
  useEffect(() => {
    // no Android o aviso de antes da página pode chegar tarde: a fila (mandada ao fim da carga) confirma
    const sync = () => {
      setOn(nativeMenu());
      setQueue(nativeQueue());
    };
    window.addEventListener(NATIVE_QUEUE_EVENT, sync);
    sync();
    return () => window.removeEventListener(NATIVE_QUEUE_EVENT, sync);
  }, []);
  return { on, queue };
}

/** Selo no botão do menu: quantos áudios ou textos esperam na lista do app. */
export function QueueBadge({ queue }: { queue: NativeQueue }) {
  if (queue.waiting === 0) return null;
  return (
    <span className={queue.failed > 0 ? "p-badge p-badge--bad" : "p-badge"} aria-hidden="true">
      {queue.waiting > 9 ? "9+" : queue.waiting}
    </span>
  );
}

/** Rótulo acessível do botão de menu, com a fila do app. */
export function queueLabel(base: string, queue: NativeQueue): string {
  if (queue.waiting === 0) return base;
  const n = queue.waiting === 1 ? "1 áudio ou texto na lista" : `${queue.waiting} áudios ou textos na lista`;
  return `${base}, ${n}${queue.failed > 0 ? ", com falha" : ""}`;
}

/** Áudios e textos + Trocar servidor ou senha, ações do app. */
export function NativeMenuItems({ queue, onDone }: { queue: NativeQueue; onDone: () => void }) {
  const detail = queue.failed > 0 ? `${queue.waiting}, ${queue.failed} com falha` : queue.ready > 0 ? `${queue.waiting}, ${queue.ready} pronto${queue.ready > 1 ? "s" : ""}` : queue.waiting > 0 ? String(queue.waiting) : "";
  return (
    <>
      <button
        type="button"
        onClick={() => {
          onDone();
          openNativeTakes();
        }}
      >
        <span>
          Áudios e textos
          {detail && <span className={queue.failed > 0 ? "p-menu__count p-menu__count--bad" : "p-menu__count"}> ({detail})</span>}
        </span>
        <AudioLines size={18} />
      </button>
      <button
        type="button"
        onClick={() => {
          onDone();
          openNativeServer();
        }}
      >
        Trocar servidor ou senha
        <ArrowLeftRight size={18} />
      </button>
    </>
  );
}

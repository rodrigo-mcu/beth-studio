import { useEffect, useState } from "react";
import { parseChatBubble, type ChatBubble } from "./chat";
import { parseContextWindow, type ContextWindow } from "./chatContext";

// Preferências do chat que valem só nesta máquina (como a largura): cor dos balões e janela de contexto.
const EVT = "bethstudio:chatprefs";
const BUBBLE_KEY = "bethstudio.chatBubble";
const WINDOW_KEY = "bethstudio.chatContextWindow";

function read<T>(key: string, parse: (v: string | null) => T): T {
  try {
    return parse(localStorage.getItem(key));
  } catch {
    return parse(null);
  }
}
function save(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* sem armazenamento: vale só até recarregar */
  }
  window.dispatchEvent(new Event(EVT));
}
function useChatPref<T>(key: string, parse: (v: string | null) => T): T {
  const [v, setV] = useState<T>(() => read(key, parse));
  useEffect(() => {
    const f = () => setV(read(key, parse));
    window.addEventListener(EVT, f);
    window.addEventListener("storage", f);
    return () => {
      window.removeEventListener(EVT, f);
      window.removeEventListener("storage", f);
    };
  }, [key, parse]);
  return v;
}

export const saveChatBubble = (v: ChatBubble) => save(BUBBLE_KEY, v);
export const useChatBubble = (): ChatBubble => useChatPref(BUBBLE_KEY, parseChatBubble);
export const saveContextWindow = (v: ContextWindow) => save(WINDOW_KEY, v);
export const useContextWindow = (): ContextWindow => useChatPref(WINDOW_KEY, parseContextWindow);

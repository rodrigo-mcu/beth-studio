import { useEffect, useState } from "react";
import { parseChatWidth, type ChatWidth } from "./chat";

// Largura do chat (só no modo "Só chat"): preferência desta máquina, lembrada no navegador do Studio.
const KEY = "bethstudio.chatWidth";
const EVT = "bethstudio:chatwidth";

export function readChatWidth(): ChatWidth {
  try {
    return parseChatWidth(localStorage.getItem(KEY));
  } catch {
    return "wide";
  }
}
export function saveChatWidth(w: ChatWidth) {
  try {
    localStorage.setItem(KEY, w);
  } catch {
    /* sem armazenamento: vale só até recarregar */
  }
  window.dispatchEvent(new Event(EVT));
}
export function useChatWidth(): ChatWidth {
  const [w, setW] = useState<ChatWidth>(readChatWidth);
  useEffect(() => {
    const f = () => setW(readChatWidth());
    window.addEventListener(EVT, f);
    window.addEventListener("storage", f); // mudou na janela separada de Configurações
    return () => {
      window.removeEventListener(EVT, f);
      window.removeEventListener("storage", f);
    };
  }, []);
  return w;
}

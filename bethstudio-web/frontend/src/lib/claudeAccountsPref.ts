import { useEffect, useState } from "react";

// "Abrir o Claude com uma conta guardada" no Novo terminal: opt-in, desligado por padrão, só neste computador.
const KEY = "bethstudio.claudeAccountTerminal";
const EVT = "bethstudio:claudeaccountterminal";

function read(): boolean {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
}

export function saveClaudeAccountTerminalPref(on: boolean) {
  try {
    localStorage.setItem(KEY, on ? "1" : "0");
  } catch {
    /* vale só até recarregar */
  }
  window.dispatchEvent(new Event(EVT));
}

export function useClaudeAccountTerminalPref(): boolean {
  const [v, setV] = useState(read);
  useEffect(() => {
    const f = () => setV(read());
    window.addEventListener(EVT, f);
    window.addEventListener("storage", f);
    return () => {
      window.removeEventListener(EVT, f);
      window.removeEventListener("storage", f);
    };
  }, []);
  return v;
}

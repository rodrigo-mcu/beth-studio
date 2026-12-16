import { useEffect, useState } from "react";

// "Medidor de limites": opt-in, desligado por padrão, só neste computador.
const KEY = "bethstudio.limitMeter";
const EVT = "bethstudio:limitmeter";

function read(): boolean {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
}

export function saveLimitMeter(on: boolean) {
  try {
    localStorage.setItem(KEY, on ? "1" : "0");
  } catch {
    /* vale só até recarregar */
  }
  window.dispatchEvent(new Event(EVT));
}

export function useLimitMeter(): boolean {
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

/**
 * O Medidor de limites da barra lateral aparece só quando ligado e com as
 * Contas de IA fora da lateral: as duas juntas mostrariam a mesma cota duas vezes.
 */
export function limitMeterInSidebar(limitMeterOn: boolean, aiAccountsOn: boolean): boolean {
  return limitMeterOn && !aiAccountsOn;
}

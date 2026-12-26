import { useSyncExternalStore } from "react";
import { parseAlertPref, type AlertPref } from "@/lib/hiddenAlerts";

// A faixa (MemAlert) e o menu da lista usam a mesma escolha, salva neste celular.
const KEY = "bethphone.pcAlerts";
const subs = new Set<() => void>();
let pref: AlertPref | null = null;

function get(): AlertPref {
  if (!pref) {
    let raw: string | null = null;
    try {
      raw = localStorage.getItem(KEY);
    } catch {
      /* sem storage */
    }
    pref = parseAlertPref(raw);
  }
  return pref;
}

export function setAlertPref(next: AlertPref) {
  pref = next;
  try {
    localStorage.setItem(KEY, JSON.stringify(next));
  } catch {
    /* sem storage: vale até fechar a página */
  }
  subs.forEach((f) => f());
}

export function useAlertPref(): AlertPref {
  return useSyncExternalStore((f) => {
    subs.add(f);
    return () => subs.delete(f);
  }, get);
}

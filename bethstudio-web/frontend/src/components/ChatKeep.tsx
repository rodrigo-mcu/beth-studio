import { createContext, useCallback, useContext, useLayoutEffect, useState } from "react";
import { Kept, type KeptKind } from "@/lib/chatKept";

// Aberto/fechado à mão que sobrevive à remontagem (lib/chatKept.ts). Só o estilo Fluido fornece o contexto;
// sem ele, nos Balões, isto é um useState comum.
export const keptChoices = new Kept(6000);
export const KeepCtx = createContext<Kept | null>(null);

const NONE: readonly string[] = [];

/** null = a pessoa nunca escolheu. A escolha vale para todas as chaves, inclusive as que chegarem depois. */
export function useKept(kind: KeptKind, keys: readonly string[] = NONE): [boolean | null, (v: boolean) => void] {
  const store = useContext(KeepCtx);
  const [v, setV] = useState<boolean | null>(() => store?.get(kind, keys) ?? null);
  const sig = `${keys.length}:${keys[0] ?? ""}:${keys[keys.length - 1] ?? ""}`;
  useLayoutEffect(() => {
    if (store && v !== null) store.set(kind, keys, v);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [store, kind, v, sig]);
  return [v, useCallback((n: boolean) => setV(n), [])];
}

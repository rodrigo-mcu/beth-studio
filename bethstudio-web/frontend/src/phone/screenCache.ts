// Última tela de cada terminal, guardada na memória do celular. Ao tocar num
// terminal, ela aparece na hora enquanto a tela nova faz o caminho celular →
// servidor → PC → servidor → celular (meio segundo ou mais). Some ao fechar o
// app; nunca vai para o armazenamento do aparelho.

import type { ScreenEvent } from "@/lib/types";

const MAX = 24;
const cache = new Map<number, ScreenEvent>();

export function rememberScreen(ev: ScreenEvent) {
  cache.delete(ev.pane_id);
  cache.set(ev.pane_id, ev);
  while (cache.size > MAX) cache.delete(cache.keys().next().value as number);
}

export function cachedScreen(paneId: number): ScreenEvent | undefined {
  return cache.get(paneId);
}

export function forgetScreen(paneId: number) {
  cache.delete(paneId);
}

/**
 * Terminais cuja tela vale buscar antes do toque: os agentes que esperam
 * você, depois os abertos por último neste celular. No máximo `max`.
 */
export function prefetchIds(opts: {
  panes: number[];
  waiting: number[];
  recent: Record<number, number>;
  max?: number;
}): number[] {
  const alive = new Set(opts.panes);
  const out: number[] = [];
  const add = (id: number) => {
    if (alive.has(id) && !out.includes(id)) out.push(id);
  };
  for (const id of opts.waiting) add(id);
  const byRecent = Object.entries(opts.recent)
    .map(([k, t]) => [Number(k), t] as const)
    .sort((a, b) => b[1] - a[1]);
  for (const [id] of byRecent) add(id);
  return out.slice(0, opts.max ?? 6);
}

// Chat ou Terminal: o lado escolhido em cada terminal, só neste aparelho e por servidor (o número do terminal
// vale no PC dele). Só o toque no seletor grava; o que o app abre sozinho não conta como escolha.

import AsyncStorage from "@react-native-async-storage/async-storage";
import type { AsyncKv } from "./kv";

export type Side = "chat" | "term";

const MAX = 100;
const key = (host: string) => `bethapp.side:${host}`;

function parse(raw: string | null): [number, Side][] {
  try {
    const v = JSON.parse(raw ?? "[]") as unknown;
    if (!Array.isArray(v)) return [];
    return (v as unknown[]).filter((e): e is [number, Side] => Array.isArray(e) && Number.isInteger(e[0]) && (e[1] === "chat" || e[1] === "term"));
  } catch {
    return [];
  }
}

export async function loadSide(host: string, pane: number, kv: AsyncKv = AsyncStorage): Promise<Side | null> {
  const list = parse(await kv.getItem(key(host)).catch(() => null));
  return list.find(([p]) => p === pane)?.[1] ?? null;
}

export async function saveSide(host: string, pane: number, side: Side, kv: AsyncKv = AsyncStorage): Promise<void> {
  const list = parse(await kv.getItem(key(host)).catch(() => null)).filter(([p]) => p !== pane);
  list.push([pane, side]);
  await kv.setItem(key(host), JSON.stringify(list.slice(-MAX))).catch(() => undefined);
}

/** Por onde o terminal abre: o pedido de quem abriu, a última escolha, e só então o padrão do menu da lista. */
export function firstSide(o: { wantsTerm: boolean; remembered: Side | null; chatDefault: boolean }): Side {
  if (o.wantsTerm) return "term";
  return o.remembered ?? (o.chatDefault ? "chat" : "term");
}

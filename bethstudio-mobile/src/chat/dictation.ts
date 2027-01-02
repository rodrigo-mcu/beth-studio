// O ditado do microfone do app no campo nativo. O áudio só sai da fila (`ack`) depois que o texto está
// gravado no rascunho. A correção do PC, se ligada lá, vem depois e nunca apaga o que a pessoa escreveu.

import { parseNDJSON } from "@/shared/ndjson";
import type { Take } from "@/voice/queue";
import type { ChatApi } from "./api";
import type { DraftStore } from "./drafts";

/** Os textos prontos que entram neste terminal: os ditados nele e os que não têm dono. */
export function takesFor(takes: Take[], pane: number): Take[] {
  return takes.filter((t) => t.status === "ready" && !!t.text && t.chat === undefined && (t.pane === undefined || t.pane === pane));
}

/** O áudio deste terminal que ainda não virou texto (o mais novo), para a barra de estado. */
export function takeInProgress(takes: Take[], pane: number): Take | undefined {
  return [...takes].reverse().find((t) => t.pane === pane && t.status !== "recording" && t.status !== "ready");
}

/** Põe o texto no campo, grava e só então apaga o áudio. false = o áudio continua na fila. */
export async function placeTake<K extends number | string>(t: Take, pane: K, drafts: DraftStore<K>, ack: (id: string) => void): Promise<boolean> {
  if (!t.text) return false;
  drafts.addDictation(pane, t.id, t.text);
  if (!(await drafts.flush())) return false;
  ack(t.id);
  return true;
}

const DEFAULT_TIMEOUT_S = 30;
const GRACE_MS = 3000;

/** A correção do PC (/api/voice/correct), de uma vez só: o app não recebe o texto aos poucos. */
export async function correct(api: Pick<ChatApi, "text">, pane: number, heard: string, o: { signal: AbortSignal; timeoutSec?: number }): Promise<string> {
  const ms = (o.timeoutSec && o.timeoutSec >= 5 ? o.timeoutSec : DEFAULT_TIMEOUT_S) * 1000 + GRACE_MS;
  const body = await api.text("/api/voice/correct", { text: heard, pane_id: pane }, { signal: o.signal, timeoutMs: ms });
  for (const ev of parseNDJSON(`${body}\n`).events) {
    if (typeof ev.error === "string") throw new Error(ev.error);
    if (ev.done && typeof ev.text === "string") return ev.text;
  }
  throw new Error("a correção terminou sem resposta");
}

/** O texto corrigido no lugar do que foi ouvido, se o campo ainda começa com ele; o que veio depois fica. */
export function applyCorrection(drafts: DraftStore, pane: number, before: string, heard: string, fixed: string): boolean {
  const cur = drafts.get(pane);
  if (!fixed.trim() || fixed.trim() === heard.trim() || !cur.text.startsWith(before) || !before.endsWith(heard.trim())) return false;
  const text = before.slice(0, before.length - heard.trim().length) + fixed.trim() + cur.text.slice(before.length);
  drafts.set(pane, { text, voice: true, raw: cur.text, fromPc: cur.fromPc });
  return true;
}

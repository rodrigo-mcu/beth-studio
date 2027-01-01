// As linhas da conversa na lista nativa: os grupos da página (buildRows) abertos em pedaços pequenos (um balão,
// uma série de ações, a hora). Com pedaços pequenos, uma resposta nova entra como linha nova e não empurra o que
// a pessoa está lendo. Puro.

import type { ChatBlock, ChatModel } from "@/shared/chat";
import { extractUserImages, hideImageMarkdown } from "@/shared/chatImages";
import { buildRows } from "@/shared/chatView";
import { afterLastAction } from "@/shared/speakText";
import { isLate, settle, type OutMsg, type Settled } from "@/shared/outbox";

export type Item =
  | { type: "day" | "center"; key: string; text: string }
  | { type: "note"; key: string; title: string; raw: string }
  | { type: "user"; key: string; text: string; copy: string; images: number }
  /** `listen`: só no último balão da resposta; é o que "Ouvir" lê */
  | { type: "text"; key: string; text: string; listen?: string }
  | { type: "actions"; key: string; blocks: ChatBlock[] }
  | { type: "meta"; key: string; side: "user" | "agent"; text: string }
  | { type: "out"; key: string; m: OutMsg; queued: boolean; late: boolean }
  | { type: "typing"; key: string };

export const SWITCHED = "O terminal começou outra sessão: esta é a conversa nova.";

/** Da mais antiga para a mais nova. */
export function chatItems(o: { model: ChatModel; agent: string; pending: OutMsg[]; queued: ReadonlySet<string>; polledAt: number; typing: boolean; now?: Date }): Item[] {
  const out: Item[] = [];
  for (const r of buildRows(o.model.items, o.now)) {
    if (r.type === "day") out.push({ type: "day", key: r.key, text: r.label });
    else if (r.type === "sep") out.push({ type: "center", key: r.key, text: r.item.text ?? "" });
    else if (r.type === "note") out.push({ type: "note", key: r.key, title: r.note.title, raw: r.note.raw });
    else if (r.side === "user") {
      for (const it of r.items) {
        const copy = it.text ?? "";
        out.push({ type: "user", key: it.id, copy, text: hideImageMarkdown(copy, () => false), images: extractUserImages(copy).length + (it.images ?? 0) });
      }
      out.push({ type: "meta", key: `${r.key}:hora`, side: "user", text: r.time ? `Você · ${r.time}` : "Você" });
    } else {
      // como o "Ouvir" da página: o texto depois da última ação do turno
      let last = r.segments.length - 1;
      while (last >= 0 && r.segments[last]!.kind !== "text") last--;
      for (const [i, s] of r.segments.entries()) {
        if (s.kind === "text") out.push({ type: "text", key: s.key, text: s.text, ...(i === last ? { listen: afterLastAction(r.segments) } : {}) });
        else if (s.kind === "actions") out.push({ type: "actions", key: s.key, blocks: s.blocks });
      }
      out.push({ type: "meta", key: `${r.key}:hora`, side: "agent", text: r.time ? `${o.agent} · ${r.time}` : o.agent });
    }
  }
  if (o.model.switched) out.unshift({ type: "center", key: "trocou", text: SWITCHED });
  if (o.typing) out.push({ type: "typing", key: "digitando" });
  for (const m of o.pending) out.push({ type: "out", key: `out:${m.id}`, m, queued: o.queued.has(m.id), late: !o.queued.has(m.id) && isLate(m, o.polledAt) });
  return out;
}

/** Os envios que ainda não estão na conversa, conferidos com ela no mesmo desenho em que a mensagem chega. */
export function pendingOut(sent: OutMsg[], model: ChatModel, clock: number | null, now: number): { seen: Settled; pending: OutMsg[] } {
  if (model.state !== "ok") return { seen: { gone: [], queued: new Set() }, pending: sent };
  const seen = settle(sent, model, clock, now);
  const gone = new Set(seen.gone.map((g) => g.id));
  return { seen, pending: gone.size ? sent.filter((m) => !gone.has(m.id)) : sent };
}

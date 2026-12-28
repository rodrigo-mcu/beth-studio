// Para onde vai o texto do "Falar": o campo do chat ou o terminal. Decidido quando o texto fica pronto,
// porque a pessoa pode trocar de visão durante a transcrição. Testado em tests/speakTarget.test.ts.
import type { ChatMode } from "./chat.ts";
import { joinDraft, readDraft, writeDraft, type DraftStorage } from "./chatDraft.ts";

export type Place = "terminal" | "chat";

/** `asked: "chat"`: aberto pelo microfone do próprio chat. `last`: onde o foco esteve por último neste terminal. */
export function speakTarget(o: { mode: ChatMode; asked: "any" | "chat"; last: Place | undefined }): Place {
  if (o.mode !== "both") return o.mode;
  return o.asked === "chat" || o.last === "chat" ? "chat" : "terminal";
}

type El = { closest(s: string): { getAttribute(n: string): string | null } | null };

/** O terminal e o lado (chat ou tela) de quem recebeu o foco. Botões da barra não contam. */
export function placeOf(el: El): { pane: number; place: Place } | null {
  const chat = el.closest("[data-chat-pane]");
  if (chat) return { pane: Number(chat.getAttribute("data-chat-pane")), place: "chat" };
  const term = el.closest(".xterm") && el.closest("[data-term-pane]");
  return term ? { pane: Number(term.getAttribute("data-term-pane")), place: "terminal" } : null;
}

const dictatedKey = (pane: number) => `i:${pane}`;

/**
 * Entrega ao campo do chat. `offer` devolve true se um campo aberto ficou com o texto; senão ele fica guardado
 * e entra no campo quando o chat deste terminal abrir (takeDictated).
 */
export function deliverToChat(st: DraftStorage, pane: number, text: string, offer: () => boolean, now: number): "field" | "stored" | "failed" {
  if (offer()) return "field";
  const before = readDraft(st, dictatedKey(pane));
  const next = joinDraft(before, text);
  writeDraft(st, dictatedKey(pane), next, now);
  if (readDraft(st, dictatedKey(pane)) === next) return "stored";
  writeDraft(st, dictatedKey(pane), before, now); // não coube inteiro: não deixa um pedaço para trás
  return "failed";
}

/** O que foi ditado para este chat enquanto ele estava fechado. Sai do guardado. */
export function takeDictated(st: DraftStorage, pane: number): string {
  const t = readDraft(st, dictatedKey(pane));
  if (t) writeDraft(st, dictatedKey(pane), "", 0);
  return t;
}

export function speakTitle(target: Place, name: string): string {
  return target === "chat" ? `Falar para o chat de ${name}` : `Falar para o terminal ${name}`;
}

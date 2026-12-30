// O que o chat guarda entre uma visita e outra à aba. Trocar de aba desmonta o terminal inteiro: sem isto, a volta
// mostrava "Carregando a conversa…", relia o arquivo e refazia o markdown de centenas de mensagens.
// Só em memória, nesta janela. Testado em tests/chatMemory.test.ts.
import type { ChatItem, ChatModel } from "./chat.ts";

const KEEP_MS = 10 * 60_000; // o mesmo prazo do leitor no Studio (chatKeep, chat_api.go)
const KEEP = 8;

interface Entry {
  owner: object;
  model: ChatModel;
  at: number;
}
const chats = new Map<number, Entry>();

/** Guarda a conversa do terminal que saiu da tela. `owner`: a conexão (outra conexão, outros terminais). */
export function rememberChat(owner: object, pane: number, model: ChatModel, now: number): void {
  chats.delete(pane);
  if (model.state !== "ok" || model.items.length === 0) return;
  chats.set(pane, { owner, model, at: now });
  while (chats.size > KEEP) chats.delete(chats.keys().next().value as number);
}

/** A conversa guardada, só se ainda é a que o terminal mostra (`session`: a que o Studio diz que ele tem agora). */
export function recallChat(owner: object, pane: number, session: string | undefined, now: number): ChatModel | null {
  const e = chats.get(pane);
  if (!e || e.owner !== owner || now - e.at > KEEP_MS || !session || e.model.session !== session) return null;
  return e.model.switched ? { ...e.model, switched: false } : e.model;
}

// ---- a conversa entra na tela em partes: primeiro o que cabe nela, o resto logo depois ----

export const FIRST_DRAW = 40;
export const MORE_DRAW = 140;
const FIRST_OWN = 3; // e pelo menos estas mensagens da pessoa
const FIRST_MAX = 120;

/**
 * De onde começar a desenhar quando só `drawn` das últimas mensagens entram agora. Recua até uma mensagem da pessoa,
 * para não partir um turno ao meio. `min`: o começo da janela normal; nunca passa dele.
 */
export function drawFrom(items: ChatItem[], drawn: number, min: number): number {
  const base = items.length - drawn;
  if (base <= min) return min;
  let own = 0;
  for (let i = items.length - 1; i > min; i--) {
    if (items[i].kind === "user") own++;
    if (i > base) continue;
    if ((items[i].kind === "user" && own >= FIRST_OWN) || items.length - i >= Math.max(FIRST_MAX, drawn + MORE_DRAW)) return i;
  }
  return min;
}

/** Texto -> resultado, com teto de caracteres guardados; sai o que não é usado há mais tempo. */
export class TextCache {
  private m = new Map<string, { sig: string; out: string }>();
  private size = 0;
  private max: number;
  constructor(maxChars: number) {
    this.max = maxChars;
  }
  /** `sig`: do que mais o resultado depende. */
  get(text: string, sig: string, make: () => string): string {
    const hit = this.m.get(text);
    if (hit) this.drop(text, hit.out);
    const out = hit?.sig === sig ? hit.out : make();
    this.m.set(text, { sig, out });
    this.size += text.length + out.length;
    while (this.size > this.max && this.m.size > 1) {
      const [k, v] = this.m.entries().next().value as [string, { out: string }];
      this.drop(k, v.out);
    }
    return out;
  }
  private drop(text: string, out: string): void {
    this.m.delete(text);
    this.size -= text.length + out.length;
  }
}

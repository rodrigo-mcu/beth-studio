// Chat nativo no celular (phone/ChatBubbles.tsx): a escolha entre a tela do terminal e o chat
// e as rotas que o celular usa. Sem React, testado em tests/phoneChat.test.ts.
//
// A escolha é GLOBAL (vale para todos os terminais) e fica no próprio aparelho (localStorage):
// é o mais simples e o que a pessoa espera de um botão de "modo de leitura". O padrão é a tela
// do terminal; o chat é opcional. A visão do Studio no PC (por sessão do agente) não é tocada.

export type PhoneView = "terminal" | "chat";

export const PHONE_VIEW_KEY = "bethphone.chatview";

export function parsePhoneView(v: string | null | undefined): PhoneView {
  return v === "chat" ? "chat" : "terminal";
}

export function otherView(v: PhoneView): PhoneView {
  return v === "chat" ? "terminal" : "chat";
}

interface Store {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

export function loadPhoneView(store?: Store | null): PhoneView {
  try {
    return parsePhoneView((store ?? localStorage).getItem(PHONE_VIEW_KEY));
  } catch {
    return "terminal";
  }
}

export function savePhoneView(v: PhoneView, store?: Store | null): void {
  try {
    (store ?? localStorage).setItem(PHONE_VIEW_KEY, v);
  } catch {
    /* sem armazenamento: vale até recarregar */
  }
}

/** Rotas do chat para o celular (phone_chat.go): só ler a conversa. */
export function phoneChatRoute(op: "poll" | "older" | "close"): string {
  return `/api/phone/chat/${op}`;
}

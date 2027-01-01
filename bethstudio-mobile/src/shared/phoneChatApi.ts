// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/phoneChatApi.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Chat do celular: as rotas e o tamanho do texto dos balões. Puro.

/** Rotas do chat para o celular (phone_chat.go): só ler a conversa e os arquivos citados nela. */
export function phoneChatRoute(op: "poll" | "older" | "close" | "files"): string {
  return `/api/phone/chat/${op}`;
}

/** Texto dos balões com o chat em 100% (phone.css, .pc-col). */
export const CHAT_BASE_PX = 15.5;

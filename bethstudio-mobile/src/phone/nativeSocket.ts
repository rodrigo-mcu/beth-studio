// WebSocket de verdade do React Native atrás de SocketFactory (listClient.ts).
// O RN aceita cabeçalhos no WebSocket (iOS e Android): Origin e o cookie da
// sessão vão explícitos, como nos pedidos HTTP do app (voice/http.ts).

import type { SocketFactory, SocketLike } from "./listClient";

type RNWebSocket = new (url: string, protocols: string | string[] | null, options: { headers: Record<string, string> }) => SocketLike;

export const nativeSocket: SocketFactory = (url, headers) => new (WebSocket as unknown as RNWebSocket)(url, null, { headers });

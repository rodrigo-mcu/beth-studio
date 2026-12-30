// Envios do celular. A regra (estados, confirmação do PC, casar com a conversa) é a mesma do chat do PC:
// shared/outbox.ts.
import { Outbox } from "../shared/outbox.ts";

export * from "../shared/outbox.ts";

export const outbox = new Outbox();

// Envios do celular. A regra (estados, confirmação do PC, casar com a conversa) é a mesma do chat do PC:
// lib/outbox.ts.
import { Outbox } from "../lib/outbox.ts";

export * from "../lib/outbox.ts";

export const outbox = new Outbox();

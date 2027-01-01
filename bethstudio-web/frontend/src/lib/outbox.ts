// Envios com estado (shared/outbox.ts) na página: guardados no localStorage, com o id do navegador.
import { Outbox as SharedOutbox, type OutboxDeps, type OutStore } from "../shared/outbox.ts";

export * from "../shared/outbox.ts";

function newId(): string {
  const b = crypto.getRandomValues(new Uint8Array(12)); // randomUUID só existe em página https
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

function browserStore(): OutStore | null {
  try {
    return typeof localStorage === "undefined" ? null : localStorage;
  } catch {
    return null;
  }
}

export class Outbox extends SharedOutbox {
  constructor(d: Partial<OutboxDeps> = {}) {
    super({ ...d, store: d.store === undefined ? browserStore() : d.store, newId: d.newId ?? newId });
  }
}

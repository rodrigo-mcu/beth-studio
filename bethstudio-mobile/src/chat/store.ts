// A fila de envio e os rascunhos do chat nativo, por servidor, no aparelho. O número do terminal só vale no PC
// dele: trocar de servidor não pode mostrar (nem reenviar) a mensagem de outro PC.

import AsyncStorage from "@react-native-async-storage/async-storage";
import { randomUUID } from "expo-crypto";
import { Outbox } from "@/shared/outbox";
import { DraftStore } from "./drafts";
import { KvWriter, type AsyncKv } from "./kv";

export interface ChatStore {
  outbox: Outbox;
  drafts: DraftStore;
}

export const INTERRUPTED = "O app fechou antes de o PC confirmar.";

export async function openStore(host: string, kv: AsyncKv, newId: () => string): Promise<ChatStore> {
  const outKey = `bethapp.outbox:${host}`;
  const draftKey = `bethapp.drafts:${host}`;
  const [out, drafts] = await Promise.all([outKey, draftKey].map((k) => kv.getItem(k).catch(() => null)));
  const writer = new KvWriter(kv);
  return {
    outbox: new Outbox({ key: outKey, newId, interrupted: INTERRUPTED, store: { getItem: () => out ?? null, setItem: (k, v) => writer.set(k, v) } }),
    drafts: new DraftStore(draftKey, writer, drafts ?? null),
  };
}

const open = new Map<string, Promise<ChatStore>>();

/** Uma só por servidor enquanto o app vive: um envio continua mesmo depois de sair da tela. */
export function chatStore(host: string): Promise<ChatStore> {
  let s = open.get(host);
  if (!s) {
    s = openStore(host, AsyncStorage, randomUUID);
    open.set(host, s);
  }
  return s;
}

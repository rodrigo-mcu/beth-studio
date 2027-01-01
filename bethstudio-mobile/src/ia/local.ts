// O que a conversa com IA guarda neste celular, por servidor: cópia das 50 conversas mais recentes (opcional),
// rascunhos e o envio que ainda não foi confirmado. O original fica no PC.

import AsyncStorage from "@react-native-async-storage/async-storage";
import { DraftStore } from "@/chat/drafts";
import { KvWriter, type AsyncKv } from "@/chat/kv";
import type { Conversation, SendRequest, Summary } from "./types";

const PREFIX = "bethapp.ia:";
export const MAX_COPIES = 50;

interface Index {
  keep: boolean;
  list: Summary[];
  /** conversa -> envio gravado antes de sair, até o PC confirmar */
  pending: Record<string, SendRequest>;
  /** último modelo usado, para a próxima conversa */
  model: { provedor: string; modelo: string } | null;
}

function parseIndex(raw: string | null): Index {
  const empty: Index = { keep: true, list: [], pending: {}, model: null };
  try {
    const v = JSON.parse(raw ?? "null") as Partial<Index> | null;
    if (!v || typeof v !== "object") return empty;
    return {
      keep: v.keep !== false,
      list: Array.isArray(v.list) ? v.list.filter((s) => typeof s?.id === "string") : [],
      pending: v.pending && typeof v.pending === "object" && !Array.isArray(v.pending) ? v.pending : {},
      model: v.model && typeof v.model.provedor === "string" && typeof v.model.modelo === "string" ? v.model : null,
    };
  } catch {
    return empty;
  }
}

export class IaLocal {
  private subs = new Set<() => void>();
  private dead = false;

  constructor(
    private readonly key: string,
    private readonly kv: AsyncKv,
    private readonly writer: KvWriter,
    private index: Index,
    readonly drafts: DraftStore<string>,
  ) {}

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };

  private put(k: string, v: string | null) {
    if (!this.dead) this.writer.set(k, v);
  }
  private save(patch: Partial<Index>) {
    this.index = { ...this.index, ...patch };
    const { keep, list, pending, model } = this.index;
    this.put(this.key, JSON.stringify({ keep, list: keep ? list : [], pending, model }));
    this.subs.forEach((fn) => fn());
  }
  private copyKey(id: string) {
    return `${this.key}:c:${id}`;
  }

  get keep() {
    return this.index.keep;
  }
  get list() {
    return this.index.list;
  }
  get model() {
    return this.index.model;
  }

  /** "Guardar neste celular". Desligar apaga as cópias na hora. */
  setKeep(keep: boolean) {
    if (!keep) for (const s of this.index.list) this.put(this.copyKey(s.id), null);
    this.save({ keep });
  }

  setModel(provedor: string, modelo: string) {
    this.save({ model: { provedor, modelo } });
  }

  /** A primeira página da lista do PC. As cópias do que saiu dela, ou foi apagado em outro aparelho, somem. */
  setList(list: Summary[], deleted: string[]) {
    const next = list.slice(0, MAX_COPIES);
    const stay = new Set(next.map((s) => s.id));
    for (const id of new Set([...this.index.list.map((s) => s.id), ...deleted])) if (!stay.has(id)) this.put(this.copyKey(id), null);
    const pending = { ...this.index.pending };
    for (const id of deleted) {
      delete pending[id];
      if (this.drafts.get(id).text) this.drafts.set(id, { text: "", voice: false, raw: null });
    }
    this.save({ list: next, pending });
  }

  async copy(id: string): Promise<Conversation | null> {
    if (!this.keep || this.dead) return null;
    try {
      const v = JSON.parse((await this.kv.getItem(this.copyKey(id))) ?? "null") as Conversation | null;
      return v && v.id === id && Array.isArray(v.mensagens) ? v : null;
    } catch {
      return null;
    }
  }

  saveCopy(c: Conversation) {
    if (!this.keep) return;
    this.put(this.copyKey(c.id), JSON.stringify(c));
    const last = [...c.mensagens].reverse().find((m) => !m.substituida && m.texto.trim());
    const s: Summary = {
      id: c.id,
      titulo: c.titulo,
      trecho: (last?.texto ?? "").slice(0, 400).replace(/\s+/g, " ").trim().slice(0, 120),
      atualizada: c.atualizada,
      revisao: c.revisao,
      provedor: c.provedor,
      modelo: c.modelo,
      respondendo: false,
    };
    const list = [s, ...this.index.list.filter((x) => x.id !== c.id)].sort((a, b) => b.atualizada - a.atualizada);
    for (const old of list.slice(MAX_COPIES)) this.put(this.copyKey(old.id), null);
    this.save({ list: list.slice(0, MAX_COPIES) });
  }

  /** A conversa foi apagada: nada dela fica neste celular. */
  forget(id: string) {
    this.put(this.copyKey(id), null);
    this.drafts.set(id, { text: "", voice: false, raw: null });
    const pending = { ...this.index.pending };
    delete pending[id];
    this.save({ list: this.index.list.filter((s) => s.id !== id), pending });
  }

  pending(conv: string): SendRequest | null {
    return this.index.pending[conv] ?? null;
  }
  setPending(conv: string, req: SendRequest | null) {
    const pending = { ...this.index.pending };
    if (req) pending[conv] = req;
    else delete pending[conv];
    this.save({ pending });
  }

  flush() {
    return this.writer.flush();
  }

  /** Trocou de servidor: uma tela que ainda esteja fechando não grava mais nada. */
  async kill() {
    this.dead = true;
    await this.writer.flush();
  }
}

export async function openLocal(host: string, kv: AsyncKv): Promise<IaLocal> {
  const key = PREFIX + host;
  const draftKey = `${key}:drafts`;
  const [idx, drafts] = await Promise.all([key, draftKey].map((k) => kv.getItem(k).catch(() => null)));
  const writer = new KvWriter(kv);
  return new IaLocal(key, kv, writer, parseIndex(idx ?? null), new DraftStore<string>(draftKey, writer, drafts ?? null, (v) => typeof v === "string"));
}

const open = new Map<string, Promise<IaLocal>>();

export function iaLocal(host: string): Promise<IaLocal> {
  let s = open.get(host);
  if (!s) {
    s = openLocal(host, AsyncStorage);
    open.set(host, s);
  }
  return s;
}

/** Trocar de servidor apaga tudo o que a conversa com IA guardou neste celular. */
export async function wipeIa(): Promise<void> {
  const stores = [...open.values()];
  open.clear();
  await Promise.all(stores.map(async (s) => (await s).kill().catch(() => undefined)));
  const keys = (await AsyncStorage.getAllKeys()).filter((k) => k.startsWith(PREFIX));
  if (keys.length) await AsyncStorage.multiRemove(keys);
}

// A lista de servidores SSH do PC: busca, guarda a última e a apaga quando o PC deixa de compartilhar. Só nome e
// endereço: a rota não manda senha, chave nem caminho, e o que vier fora do contrato não é guardado.

import AsyncStorage from "@react-native-async-storage/async-storage";
import { HttpError, type ChatApi } from "@/chat/api";
import type { AsyncKv } from "@/chat/kv";
import { parsePcList, type PcServer } from "./servers";

const PREFIX = "bethapp.ssh-pc:";
const ROUTE = "/api/phone/ssh/servidores";

/** off: desligada no PC; auth: celular revogado; old / newer: um dos dois precisa atualizar; offline: sem resposta */
export type PcStatus = "idle" | "loading" | "ok" | "off" | "auth" | "old" | "newer" | "offline";

export interface PcSnapshot {
  servers: PcServer[];
  /** quando o PC mandou esta lista (ms); 0 = nunca */
  at: number;
  status: PcStatus;
}

export const STATUS_TEXT: Record<PcStatus, string> = {
  idle: "",
  loading: "Buscando os servidores do PC…",
  ok: "Do seu PC",
  off: "A lista está desligada no PC (Configurações > Celular).",
  auth: "O PC não reconhece mais este celular. Conecte de novo.",
  old: "Atualize o Beth Studio no PC para ver os servidores dele aqui.",
  newer: "Atualize o app para ver os servidores do PC.",
  offline: "Sem conexão com o PC.",
};

// Sobe em wipeSsh: uma busca que termine depois não grava a lista do servidor antigo.
let epoch = 0;

function statusOf(e: unknown): PcStatus {
  if (!(e instanceof HttpError)) return "offline";
  if (e.status === 401) return "auth";
  if (e.status === 404) return "old";
  return e.status === 403 && (e.data as { codigo?: unknown } | null)?.codigo === "desligado" ? "off" : "offline";
}

export class PcServers {
  private snap: PcSnapshot = { servers: [], at: 0, status: "idle" };
  private subs = new Set<() => void>();
  private running: Promise<void> | null = null;
  private readonly born = epoch;
  private readonly key: string;

  constructor(
    host: string,
    private readonly api: Pick<ChatApi, "text">,
    private readonly kv: AsyncKv = AsyncStorage,
    private readonly now: () => number = Date.now,
  ) {
    this.key = PREFIX + host;
  }

  getSnapshot = () => this.snap;
  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  private set(patch: Partial<PcSnapshot>) {
    this.snap = { ...this.snap, ...patch };
    this.subs.forEach((fn) => fn());
  }

  /** Mostra a última lista guardada e pede a de agora. Chamadas ao mesmo tempo viram uma. */
  refresh(): Promise<void> {
    this.running ??= this.run().finally(() => {
      this.running = null;
    });
    return this.running;
  }

  private async run() {
    if (!this.snap.at) await this.restore();
    this.set({ status: "loading" });
    let list: ReturnType<typeof parsePcList>;
    try {
      list = parsePcList(JSON.parse(await this.api.text(ROUTE)));
    } catch (e) {
      const status = statusOf(e);
      // desligou ou revogou: a cópia não fica. Nos outros casos a última lista continua valendo.
      if (status === "off" || status === "auth") await this.save([], 0);
      return this.set({ status });
    }
    if (!Array.isArray(list)) return this.set({ status: list ?? "offline" });
    await this.save(list, this.now());
    this.set({ status: "ok" });
  }

  private async restore() {
    try {
      const v = JSON.parse((await this.kv.getItem(this.key)) ?? "null") as { at?: unknown } | null;
      const servers = parsePcList(v);
      if (this.born === epoch && Array.isArray(servers) && typeof v?.at === "number") this.set({ servers, at: v.at });
    } catch {
      // cópia estragada: a próxima resposta do PC a troca
    }
  }

  private async save(servidores: PcServer[], at: number) {
    if (this.born !== epoch) return;
    this.set({ servers: servidores, at });
    await (at ? this.kv.setItem(this.key, JSON.stringify({ versao: 1, at, servidores })) : this.kv.removeItem(this.key)).catch(() => undefined);
  }
}

/** Trocar de servidor apaga a lista do PC anterior. */
export async function wipeSsh(): Promise<void> {
  epoch++;
  const keys = (await AsyncStorage.getAllKeys()).filter((k) => k.startsWith(PREFIX));
  if (keys.length) await AsyncStorage.multiRemove(keys);
}

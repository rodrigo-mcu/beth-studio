// A lista de conversas e o catálogo do PC (provedores, preços, gasto), sem interface.

import { HttpError } from "@/chat/api";
import { codeOf, messageOf, unreachable, type IaApi } from "./api";
import type { IaLocal } from "./local";
import { CONSENT_VERSION, consentVersion, type Catalog, type Provider, type Summary } from "./types";

export interface DirectorySnapshot {
  /** "off": desligada no PC; "old": Studio sem esta função; "error": ver message */
  state: "loading" | "ok" | "offline" | "off" | "old" | "error";
  message: string | null;
  catalog: Catalog | null;
  items: Summary[];
  more: boolean;
  busy: boolean;
}

export class IaDirectory {
  private subs = new Set<() => void>();
  private snap: DirectorySnapshot;
  /** a pessoa abriu a escolha do modelo: daqui em diante vale a lista completa */
  private all = false;

  constructor(
    private readonly api: IaApi,
    private readonly local: IaLocal,
  ) {
    this.snap = { state: "loading", message: null, catalog: null, items: local.list, more: false, busy: false };
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  getSnapshot = () => this.snap;

  private set(p: Partial<DirectorySnapshot>) {
    this.snap = { ...this.snap, ...p };
    this.subs.forEach((fn) => fn());
  }

  private failed(e: unknown) {
    if (unreachable(e)) this.set({ state: "offline", message: null });
    else if (e instanceof HttpError && e.status === 404 && codeOf(e) === null) this.set({ state: "old", message: messageOf(e) });
    else this.set({ state: "error", message: messageOf(e) });
  }

  async loadCatalog(): Promise<Catalog | null> {
    try {
      const catalog = await this.api.catalog(this.all);
      this.set({ catalog, state: catalog.ligado ? "ok" : "off", message: null });
      return catalog;
    } catch (e) {
      this.failed(e);
      return null;
    }
  }

  async loadAllModels(): Promise<void> {
    if (this.all || !this.snap.catalog?.provedores.some((p) => p.mais_modelos)) return;
    this.all = true;
    await this.loadCatalog();
  }

  async refresh(): Promise<void> {
    if (this.snap.busy) return;
    this.set({ busy: true });
    try {
      // desligada no PC, as conversas continuam lá para ler e apagar
      if (!(await this.loadCatalog())) return;
      const page = await this.api.list();
      this.local.setList(page.conversas, page.apagadas);
      this.set({ items: page.conversas, more: page.mais });
    } catch (e) {
      this.failed(e);
    } finally {
      this.set({ busy: false });
    }
  }

  async loadMore(): Promise<void> {
    const last = this.snap.items[this.snap.items.length - 1];
    if (!this.snap.more || this.snap.busy || !last) return;
    this.set({ busy: true });
    try {
      const page = await this.api.list(last.atualizada);
      const have = new Set(this.snap.items.map((s) => s.id));
      this.set({ items: [...this.snap.items, ...page.conversas.filter((s) => !have.has(s.id))], more: page.mais });
    } catch (e) {
      this.failed(e);
    } finally {
      this.set({ busy: false });
    }
  }

  async consent(provedor: string, yes: boolean): Promise<string | null> {
    const p = this.snap.catalog?.provedores.find((x) => x.id === provedor);
    const version = p ? consentVersion(p) : 1;
    if (yes && version > CONSENT_VERSION) return "Atualize o aplicativo para ler o aviso deste provedor.";
    try {
      await this.api.consent(provedor, yes, version);
    } catch (e) {
      return messageOf(e);
    }
    const c = this.snap.catalog;
    if (c) this.set({ catalog: { ...c, provedores: c.provedores.map((p) => (p.id === provedor ? { ...p, consentimento: yes } : p)) } });
    return null;
  }

  async rename(id: string, titulo: string): Promise<string | null> {
    try {
      const c = await this.api.rename(id, titulo);
      this.set({ items: this.snap.items.map((s) => (s.id === id ? { ...s, titulo: c.titulo } : s)) });
      return null;
    } catch (e) {
      return messageOf(e);
    }
  }

  async remove(id: string): Promise<string | null> {
    try {
      await this.api.remove(id);
    } catch (e) {
      if (codeOf(e) !== "apagada" && codeOf(e) !== "nao_encontrada") return `A conversa não foi apagada. ${messageOf(e)}`;
    }
    this.local.forget(id);
    this.set({ items: this.snap.items.filter((s) => s.id !== id) });
    return null;
  }
}

export interface Choice {
  provider: Provider;
  model: Provider["modelos"][number];
}

/** A origem desta conversa existe no PC, mas agora não dá para usar (sem cota, sem login). */
export function outOf(c: Catalog | null, provider: string | undefined): { nome: string; motivo: string } | null {
  return c?.indisponiveis.find((p) => p.id === provider) ?? null;
}

/** O modelo desta conversa, se ainda puder ser usado; senão o último usado; senão o primeiro da lista. */
export function choose(c: Catalog | null, ...wanted: ({ provedor: string; modelo: string } | null | undefined)[]): Choice | null {
  for (const w of wanted) {
    const provider = c?.provedores.find((p) => p.id === w?.provedor && !outOf(c, p.id));
    const model = provider?.modelos.find((m) => m.id === w?.modelo);
    if (provider && model) return { provider, model };
  }
  const provider = c?.provedores.find((p) => p.modelos.length > 0 && !outOf(c, p.id));
  return provider ? { provider, model: provider.modelos[0]! } : null;
}

// Gravação em ordem no armazenamento do aparelho. A mensagem enviada é gravada antes de o rascunho ser apagado:
// se o app morrer no meio, sobra uma cópia, nunca falta. Só o último valor de cada chave importa.

export interface AsyncKv {
  getItem(k: string): Promise<string | null>;
  setItem(k: string, v: string): Promise<void>;
  removeItem(k: string): Promise<void>;
}

export class KvWriter {
  private pending = new Map<string, string | null>();
  private running: Promise<boolean> | null = null;

  constructor(private readonly kv: AsyncKv) {}

  /** null apaga a chave. */
  set(k: string, v: string | null) {
    this.pending.delete(k); // vai para o fim: depois do que foi pedido antes
    this.pending.set(k, v);
    void this.flush();
  }

  /** Espera o que foi pedido até agora. false = o aparelho recusou; fica para a próxima. */
  async flush(): Promise<boolean> {
    for (;;) {
      if (!this.pending.size && !this.running) return true;
      this.running ??= this.drain().finally(() => {
        this.running = null;
      });
      if (!(await this.running)) return false;
    }
  }

  private async drain(): Promise<boolean> {
    for (;;) {
      const next = this.pending.entries().next();
      if (next.done) return true;
      const [k, v] = next.value;
      try {
        if (v === null) await this.kv.removeItem(k);
        else await this.kv.setItem(k, v);
      } catch {
        return false; // para aqui: o que vem depois não pode passar na frente
      }
      if (this.pending.get(k) === v) this.pending.delete(k);
    }
  }
}

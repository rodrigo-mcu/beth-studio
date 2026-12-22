// O que a pessoa abriu ou fechou à mão no chat Fluido (passos, ações, dobras). Fica fora dos componentes,
// porque eles remontam: janela de mensagens que anda, séries de ações que se juntam, troca para o terminal
// e volta. Só ids e abertos/fechados, em memória; nada da conversa.

export type KeptKind = "work" | "run" | "chip" | "fold" | "whole" | "think" | "files";

export class Kept {
  private m = new Map<string, boolean>();
  private max: number;
  constructor(max: number) {
    this.max = max;
  }
  /** A escolha guardada em qualquer das chaves (a mais recente da conversa primeiro); null = nunca escolheu. */
  get(kind: KeptKind, keys: readonly string[]): boolean | null {
    for (let i = keys.length - 1; i >= 0; i--) {
      const v = this.m.get(`${kind}:${keys[i]}`);
      if (v !== undefined) return v;
    }
    return null;
  }
  set(kind: KeptKind, keys: readonly string[], v: boolean): void {
    for (const key of keys) {
      const k = `${kind}:${key}`;
      this.m.delete(k); // volta para o fim da fila do limite
      this.m.set(k, v);
    }
    while (this.m.size > this.max) this.m.delete(this.m.keys().next().value as string);
  }
}

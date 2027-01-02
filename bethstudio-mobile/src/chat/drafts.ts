// Rascunho de cada terminal (ou conversa com IA), guardado no aparelho. Guarda também quais áudios já viraram texto aqui: se o app
// morrer entre pôr o texto no campo e apagar o áudio, o mesmo ditado não entra duas vezes.

import { appendDictation } from "@/shared/composeText";

export interface Draft {
  text: string;
  /** veio (ao menos em parte) de um ditado: vai com o aviso de voz */
  voice: boolean;
  /** o texto antes da correção, para desfazer */
  raw: string | null;
  /** veio da caixa do Claude no PC (Editar): ao enviar, a de lá é limpa antes */
  fromPc?: boolean;
}

export const EMPTY_DRAFT: Draft = { text: "", voice: false, raw: null };
const MAX_DRAFTS = 50;
const MAX_PLACED = 50;

interface Writer {
  set(k: string, v: string): void;
  flush(): Promise<boolean>;
}

function isDraft(v: unknown): v is Draft {
  const d = v as Draft | null;
  return !!d && typeof d.text === "string" && typeof d.voice === "boolean" && (d.raw === null || typeof d.raw === "string");
}

export class DraftStore<K extends number | string = number> {
  private map = new Map<K, Draft>();
  private placed: string[] = [];
  private subs = new Set<() => void>();

  constructor(
    private readonly key: string,
    private readonly writer: Writer,
    raw: string | null,
    isKey: (v: unknown) => boolean = Number.isInteger,
  ) {
    try {
      const v = JSON.parse(raw ?? "{}") as { drafts?: unknown; placed?: unknown };
      if (Array.isArray(v.placed)) this.placed = v.placed.filter((x): x is string => typeof x === "string");
      if (Array.isArray(v.drafts)) for (const e of v.drafts as [unknown, unknown][]) if (Array.isArray(e) && isKey(e[0]) && isDraft(e[1])) this.map.set(e[0] as K, e[1]);
    } catch {
      /* lixo: começa vazio */
    }
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };

  get(pane: K): Draft {
    return this.map.get(pane) ?? EMPTY_DRAFT;
  }

  set(pane: K, d: Draft) {
    this.map.delete(pane);
    if (d.text) this.map.set(pane, d);
    for (const k of this.map.keys()) {
      if (this.map.size <= MAX_DRAFTS) break;
      this.map.delete(k);
    }
    this.save();
  }

  /** Texto de um áudio no fim do que já está escrito. false = este áudio já tinha entrado. */
  addDictation(pane: K, take: string, text: string): boolean {
    if (this.placed.includes(take)) return false;
    this.placed = [...this.placed, take].slice(-MAX_PLACED);
    const cur = this.get(pane);
    this.set(pane, { text: appendDictation(cur.text, text), voice: true, raw: null, fromPc: cur.fromPc });
    return true;
  }

  flush(): Promise<boolean> {
    return this.writer.flush();
  }

  private save() {
    this.writer.set(this.key, JSON.stringify({ drafts: [...this.map.entries()], placed: this.placed }));
    this.subs.forEach((fn) => fn());
  }
}

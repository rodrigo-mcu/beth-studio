// Colar no campo do chat nativo, como o botão Colar da página do celular: texto entra no cursor, imagem vira
// anexo, e o que não deu para colar diz o motivo. Puro; a área de transferência entra por fora.

export interface ClipPort {
  /** conferir se há algo não mostra o aviso de permissão do iPhone; ler mostra */
  hasText(): Promise<boolean>;
  hasImage(): Promise<boolean>;
  getText(): Promise<string>;
  /** `data`: data:image/...;base64,... */
  getImage(): Promise<{ data: string } | null>;
}

export type Pasted = { kind: "text"; text: string } | { kind: "image"; data: string } | { kind: "empty" } | { kind: "denied" };

const lines = (s: string) => s.replace(/\r\n?/g, "\n");

/** Texto ganha da imagem. Há algo copiado e a leitura volta vazia: o sistema não deixou. Nunca rejeita. */
export async function readClipboard(clip: ClipPort): Promise<Pasted> {
  try {
    if (await clip.hasText()) {
      const text = await clip.getText();
      return text ? { kind: "text", text: lines(text) } : { kind: "denied" };
    }
    if (await clip.hasImage()) {
      const img = await clip.getImage();
      return img ? { kind: "image", data: img.data } : { kind: "denied" };
    }
    return { kind: "empty" };
  } catch {
    return { kind: "denied" };
  }
}

/** Troca a seleção por `text`; devolve também onde o cursor fica. */
export function insertAt(current: string, sel: { start: number; end: number } | null, text: string): { text: string; cursor: number } {
  const start = Math.min(sel?.start ?? current.length, current.length);
  const end = Math.min(Math.max(sel?.end ?? start, start), current.length);
  const add = lines(text);
  return { text: current.slice(0, start) + add + current.slice(end), cursor: start + add.length };
}

export function parseDataImage(data: string): { mime: "image/png" | "image/jpeg"; base64: string } | null {
  const m = /^data:(image\/(?:png|jpeg));base64,([A-Za-z0-9+/=\s]+)$/.exec(data);
  return m ? { mime: m[1] as "image/png" | "image/jpeg", base64: m[2]!.replace(/\s/g, "") } : null;
}

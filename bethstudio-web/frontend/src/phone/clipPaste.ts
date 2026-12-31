// Botão Colar do campo de mensagem do celular: lê a área de transferência e, se não der, diz por quê.
// Sem React (tests/phonePaste.test.ts).
//
// Uma leitura só por toque. No iPhone (Safari e app), cada leitura mostra o balão "Colar" do sistema e só vale
// dentro do toque: chamar readText() e depois read() deixava a segunda fora do toque, e ela era recusada. Por
// isso read() vem direto, sem nada antes, e o texto e a imagem saem dela.

type Item = { types: readonly string[]; getType(type: string): Promise<Blob> };
export interface PasteClipboard {
  read?: () => Promise<Item[]>;
  readText?: () => Promise<string>;
}

export type PasteResult =
  | { kind: "text"; text: string }
  | { kind: "images"; files: File[] }
  /** nada copiado */
  | { kind: "empty" }
  /** há algo copiado, mas nem texto nem imagem que o navegador entregue (no iPhone, foto em JPEG/HEIC) */
  | { kind: "unsupported" }
  /** sem navigator.clipboard: endereço sem https ou navegador antigo */
  | { kind: "unavailable" }
  /** o sistema ou o navegador não deixou ler */
  | { kind: "denied" };

/** text/uri-list: um endereço por linha; as que começam com # são comentários. */
export function uriListText(s: string): string {
  return s
    .split(/\r?\n/)
    .filter((l) => l.trim() && !l.startsWith("#"))
    .join("\n");
}

function htmlText(html: string): string {
  const lines = html.replace(/<br\s*\/?>|<\/(p|div|li|tr|h[1-6])>/gi, "$&\n");
  const doc = new DOMParser().parseFromString(lines, "text/html");
  doc.querySelectorAll("style, script, title").forEach((e) => e.remove());
  return (doc.body.textContent ?? "").trim();
}

/** Chame dentro do toque, sem await antes. Nunca rejeita. */
export async function readPaste(clip: PasteClipboard | undefined, toText: (html: string) => string = htmlText): Promise<PasteResult> {
  if (!clip || (!clip.read && !clip.readText)) return { kind: "unavailable" };
  let items: Item[];
  try {
    if (!clip.read) {
      const text = await clip.readText!();
      return text ? { kind: "text", text: text.replace(/\r\n?/g, "\n") } : { kind: "empty" };
    }
    items = await clip.read();
  } catch {
    return { kind: "denied" };
  }
  // Um tipo que não abre não impede os outros.
  const get = async (it: Item, type: string): Promise<Blob | null> => {
    try {
      return await it.getType(type);
    } catch {
      return null;
    }
  };
  const firstText = async (type: string, conv: (s: string) => string): Promise<PasteResult | null> => {
    for (const it of items) {
      const blob = it.types.includes(type) ? await get(it, type) : null;
      const text = blob ? conv(await blob.text()).replace(/\r\n?/g, "\n") : "";
      if (text) return { kind: "text", text };
    }
    return null;
  };

  const plain = await firstText("text/plain", (s) => s);
  if (plain) return plain;
  const files: File[] = [];
  for (const it of items) {
    const type = it.types.find((t) => t.startsWith("image/"));
    const blob = type ? await get(it, type) : null;
    if (type && blob) files.push(new File([blob], "colado", { type }));
  }
  if (files.length) return { kind: "images", files };
  // Link compartilhado por um app e texto formatado às vezes vêm sem text/plain.
  const other = (await firstText("text/uri-list", uriListText)) ?? (await firstText("text/html", toText));
  if (other) return other;
  // Só text/plain, e vazio: não há nada copiado.
  return items.every((it) => it.types.length > 0 && it.types.every((t) => t === "text/plain")) ? { kind: "empty" } : { kind: "unsupported" };
}

export type PastePlace = "ios" | "android-app" | "other";

export function pastePlace(nav: { userAgent: string; maxTouchPoints?: number }, inApp: boolean): PastePlace {
  // o iPad se apresenta como Mac
  if (/iPhone|iPad|iPod/.test(nav.userAgent) || (/Macintosh/.test(nav.userAgent) && (nav.maxTouchPoints ?? 0) > 1)) return "ios";
  return inApp && /Android/.test(nav.userAgent) ? "android-app" : "other";
}

const HOLD = "toque e segure no campo e escolha Colar";

/** O que dizer quando nada foi colado: o motivo e o que fazer. */
export function pasteProblem(kind: Exclude<PasteResult["kind"], "text" | "images">, place: PastePlace): string {
  if (kind === "empty") return "Não há nada copiado. Copie o texto ou a imagem e toque em Colar de novo.";
  if (kind === "unsupported") return "O que está copiado não é um texto nem uma imagem que a página consiga ler. Se for uma foto, use o botão de imagem, ao lado.";
  if (kind === "unavailable") return `Aqui o botão não consegue ler o que foi copiado (o endereço precisa ser https). Para colar, ${HOLD}.`;
  if (place === "ios") return `O iPhone não liberou a leitura. Toque em Colar de novo e, no balão que aparece, toque em “Colar”, sem tocar em outro lugar antes. Se o balão não aparecer, ${HOLD}.`;
  if (place === "android-app") return `O app não tem acesso ao que foi copiado. Para colar, ${HOLD}.`;
  return `O navegador não deixou ler o que foi copiado. Permita o acesso à área de transferência nas configurações do site ou ${HOLD}.`;
}

/** A leitura não respondeu ainda: em geral há um pedido de permissão na tela. */
export const PASTE_WAIT_MS = 6000;
export const PASTE_WAITING = `O navegador ainda não respondeu. Se ele pediu permissão, toque em Permitir; se não, ${HOLD}.`;

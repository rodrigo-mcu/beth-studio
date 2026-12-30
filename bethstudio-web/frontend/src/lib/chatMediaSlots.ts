// Onde entram o botão Abrir e a miniatura dentro do markdown já desenhado (components/ChatMedia.tsx).
// Testado em tests/chatMedia.test.ts.
import { chatMediaPath, chatMediaTries, mediaKind, type MediaKind } from "./chatImagePaths.ts";
import { extractUserImages } from "./chatImages.ts";
import { citedFiles, FileBook, type FileInfo } from "./chatPaths.ts";
import type { PaneLinkCtx } from "./localFile.ts";

export interface MediaSlot {
  /** o caminho como o agente escreveu, ou o endereço http(s) */
  raw: string;
  kind: MediaKind | null;
  url: boolean;
  /** palpite (caminho com espaço, solto no texto): se não existir, nada aparece */
  guess: boolean;
  el: Element;
  /** onde vai a miniatura: no fim do parágrafo ou do item, para não partir a frase. Só na primeira citação da imagem. */
  shot: Element | null;
}

const BLOCK = "li, p, td, th, h1, h2, h3, h4, h5, h6, blockquote";

function shotPlace(root: Element, slot: Element): Element {
  const block = slot.closest(BLOCK);
  const host = block && root.contains(block) ? block : root;
  const old = [...host.children].find((c) => c.classList.contains("bc-shots"));
  if (old) return old;
  const el = root.ownerDocument.createElement("span");
  el.className = "bc-shots";
  // item com sublista: a miniatura é do item, vem antes dela
  host.insertBefore(el, [...host.children].find((c) => /^[UO]L$/.test(c.tagName)) ?? null);
  return el;
}

export function mediaSlots(root: Element): MediaSlot[] {
  const seen = new Set<string>();
  return [...root.querySelectorAll<HTMLElement>(".bc-slot")].map((el) => {
    const url = el.dataset.bcUrl !== undefined;
    const raw = decodeURIComponent((url ? el.dataset.bcUrl : el.dataset.bcFile) ?? "");
    const kind = url ? null : mediaKind(raw);
    const first = kind === "image" && !seen.has(raw);
    if (first) seen.add(raw);
    return { raw, kind, url, guess: el.dataset.guess !== undefined, el, shot: first ? shotPlace(root, el) : null };
  });
}

/** Arquivos que a pessoa citou na mensagem dela e que ainda não aparecem como miniatura. */
export function userMedia(text: string, ctx: PaneLinkCtx): string[] {
  const shown = extractUserImages(text);
  const norm = (p: string) => p.replace(/\//g, "\\").toLowerCase();
  return citedFiles(text).filter((raw) => {
    const p = chatMediaPath(raw, ctx);
    return p !== null && !shown.some((s) => norm(s) === norm(p));
  });
}

export interface MediaInfo extends FileInfo {
  path?: string;
  error?: string;
}

type Ask = (files: { raw: string; tries: string[] }[]) => Promise<MediaInfo[]>;

/** As respostas do PC sobre os arquivos deste terminal, guardadas: voltar à aba não pergunta tudo de novo. */
export function mediaBook(owner: object, ctx: PaneLinkCtx, ask: Ask): FileBook {
  const old = mediaBookOf(owner, ctx);
  if (old) return old;
  let mine = books.get(owner);
  if (!mine) books.set(owner, (mine = new Map()));
  const book = new FileBook((raws) => ask(raws.map((raw) => ({ raw, tries: chatMediaTries(raw, ctx) }))));
  mine.set(bookKey(ctx), book);
  while (mine.size > 24) mine.delete(mine.keys().next().value as string);
  return book;
}
const books = new WeakMap<object, Map<string, FileBook>>();
const bookKey = (c: PaneLinkCtx) => JSON.stringify([c.paneKind, c.paneWsl, c.paneDistro, c.paneCwd]);
export const mediaBookOf = (owner: object, ctx: PaneLinkCtx): FileBook | undefined => books.get(owner)?.get(bookKey(ctx));

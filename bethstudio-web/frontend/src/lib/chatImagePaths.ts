// Caminho local de imagem, PDF, áudio ou vídeo escrito pelo agente, para abrir a partir do chat do PC.
// O texto do agente não é confiável: caminho de rede não abre (o Windows mandaria a credencial da
// pessoa ao servidor), só o do WSL. O Go valida de novo. Testado em tests/chatImagePaths.test.ts.
import type { ChatImage } from "./chatImages.ts";
import { IMAGE_FILE_EXT, localFileKind, paneIsWsl, paneWslDistro, resolveLinkPath, stripFileScheme, windowsDriveInPosixForm, wslUncPath, type PaneLinkCtx } from "./localFile.ts";
import { upPaths } from "./upPaths.ts";

export type MediaKind = "image" | "pdf" | "audio" | "video";

// os mesmos tipos de chat_files.go
const MEDIA_EXT: Record<MediaKind, readonly string[]> = {
  image: IMAGE_FILE_EXT,
  pdf: [".pdf"],
  audio: [".mp3", ".m4a", ".aac", ".wav", ".ogg", ".opus", ".flac"],
  video: [".mp4", ".m4v", ".mov", ".webm", ".mkv", ".avi"],
};
export const MEDIA_FILE_EXT: readonly string[] = Object.values(MEDIA_EXT).flat();

export function mediaKind(path: string): MediaKind | null {
  const ext = /\.[a-z0-9]+$/.exec(path.toLowerCase())?.[0];
  return ext ? ((Object.keys(MEDIA_EXT) as MediaKind[]).find((k) => MEDIA_EXT[k].includes(ext)) ?? null) : null;
}

/** O tipo do arquivo de um endereço http(s), pelo nome no fim do caminho. */
export function mediaUrlKind(url: string): MediaKind | null {
  try {
    const u = new URL(url);
    return /^https?:$/.test(u.protocol) && u.host ? mediaKind(u.pathname) : null;
  } catch {
    return null;
  }
}

export const WSL_UNC = /^\\\\wsl(?:\$|\.localhost)\\[^\\/]+\\/i;
// "cp a.png b.png" entre crases é comando, não um caminho com espaço
export const COMMAND = /^(?:cat|cd|chafa|code|convert|cp|curl|del|explorer|feh|file|git|go|ls|magick|move|mv|node|npm|open|pnpm|python3?|rm|start|wget|xdg-open)\s/i;
export const INNER_ARG = /(?:^|\s)-|\.(?:png|jpe?g|gif|webp|bmp|svg|pdf|mp[34]|m4[av]|aac|wav|ogg|opus|flac|mov|webm|mkv|avi|exe|cmd|bat|sh|ps1|py|m?js|ts)["']?\s|\s(?:[a-z]:[\\/]|~[\\/]|\/)/i;

function safePlace(p: string | null): p is string {
  return !!p && !p.includes("..") && !p.includes("/") && (/^(?:[A-Za-z]:|~)\\/.test(p) || WSL_UNC.test(p));
}
function safe(p: string | null, is: (p: string) => boolean): p is string {
  return safePlace(p) && /[^\\]\.[a-z0-9]+$/i.test(p) && is(p);
}

/** A pasta do usuário no Linux, vista na pasta do terminal ("/home/ana/x" -> "/home/ana"). */
function linuxHome(ctx: PaneLinkCtx): string | null {
  const cwd = stripFileScheme(ctx.paneCwd ?? "").replace(/^\\\\wsl(?:\$|\.localhost)\\[^\\]+/i, "").replace(/\\/g, "/");
  return /^\/(?:home\/[^/]+|root)(?=\/|$)/.exec(cwd)?.[0] ?? null;
}

const isImage = (p: string) => localFileKind(p) === "image";
const isMedia = (p: string) => mediaKind(p) !== null;

/** Caminho pronto para /api/local-file, ou null (não é imagem, é de rede, tem ".." ou não dá para saber onde fica). */
export function chatImagePath(raw: string, ctx: PaneLinkCtx): string | null {
  return resolve(raw, ctx, isImage);
}

/** O mesmo, para imagem, PDF, áudio e vídeo. */
export function chatMediaPath(raw: string, ctx: PaneLinkCtx): string | null {
  return resolve(raw, ctx, isMedia);
}

function resolve(raw: string, ctx: PaneLinkCtx, is: (p: string) => boolean): string | null {
  if (!is(raw.trim())) return null;
  const p = resolveAny(raw, ctx);
  return safe(p, is) ? p : null;
}

/** Qualquer arquivo ou pasta: o caminho completo, ou null (de rede, com ".." ou sem saber onde fica). Não diz se existe. */
export function resolveAny(raw: string, ctx: PaneLinkCtx): string | null {
  const t = raw.trim();
  if (!t || t.length > 1024 || /[*?"<>|{}\x00-\x1f]/.test(t)) return null;
  if (/\s/.test(t) && (COMMAND.test(t) || INNER_ARG.test(t))) return null;
  const p = stripFileScheme(t);
  if (/^[\\/]{2}/.test(p) && !WSL_UNC.test(p)) return null;
  if (/^~[\\/]/.test(p) && paneIsWsl(ctx)) {
    const home = linuxHome(ctx);
    const distro = paneWslDistro(ctx);
    const full = home && distro ? wslUncPath(distro, home + p.slice(1).replace(/\\/g, "/")) : null;
    return safePlace(full) ? full : null;
  }
  const r = resolveLinkPath(windowsDriveInPosixForm(p) ?? p, ctx);
  return safePlace(r) ? r : null;
}

/** O caminho e, se for relativo, o mesmo visto das pastas de cima, como no clique do terminal. */
export function chatMediaTries(raw: string, ctx: PaneLinkCtx): string[] {
  const p = chatMediaPath(raw, ctx);
  return p ? withUp(raw, p, ctx).filter((u) => safe(u, isMedia)) : [];
}

export const withUp = (raw: string, p: string, ctx: PaneLinkCtx): string[] => [p, ...upPaths(raw, p, ctx).filter(safePlace)];

export function chatImageTries(raw: string, ctx: PaneLinkCtx): string[] {
  return chatMediaTries(raw, ctx).filter(isImage);
}

/** Imagens do visualizador, na ordem da conversa. O mesmo arquivo citado de novo não repete; vale o que já carregou. */
export function viewerList(all: ChatImage[], clicked: number): { images: ChatImage[]; start: number } {
  const images: ChatImage[] = [];
  const at = new Map<string, number>();
  let start = 0;
  all.forEach((im, i) => {
    const old = im.path ? at.get(im.path) : undefined;
    // duas miniaturas da mesma imagem continuam as duas
    const merge = old !== undefined && !(im.src && images[old].src);
    const k = merge ? old : images.push(im) - 1;
    if (merge && im.src) images[k] = im;
    if (im.path && !merge) at.set(im.path, k);
    if (i === clicked) start = k;
  });
  return { images, start };
}

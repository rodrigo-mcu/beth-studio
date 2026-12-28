// Caminho local de imagem escrito pelo agente, para o clique no chat do PC abrir no visualizador.
// O texto do agente não é confiável: caminho de rede não abre (o Windows mandaria a credencial da
// pessoa ao servidor), só o do WSL. O Go valida de novo. Testado em tests/chatImagePaths.test.ts.
import type { ChatImage } from "./chatImages.ts";
import { localFileKind, paneIsWsl, paneWslDistro, resolveLinkPath, stripFileScheme, windowsDriveInPosixForm, wslUncPath, type PaneLinkCtx } from "./localFile.ts";
import { upPaths } from "./upPaths.ts";

const WSL_UNC = /^\\\\wsl(?:\$|\.localhost)\\[^\\/]+\\/i;
// "cp a.png b.png" entre crases é comando, não um caminho com espaço
const COMMAND = /^(?:cat|cd|chafa|code|convert|cp|curl|del|explorer|feh|file|git|go|ls|magick|move|mv|node|npm|open|pnpm|python3?|rm|start|wget|xdg-open)\s/i;
const INNER_ARG = /(?:^|\s)-|\.(?:png|jpe?g|gif|webp|bmp|svg|exe|cmd|bat|sh|ps1|py|m?js|ts)["']?\s|\s(?:[a-z]:[\\/]|~[\\/]|\/)/i;

function safe(p: string | null): p is string {
  return !!p && !p.includes("..") && !p.includes("/") && (/^(?:[A-Za-z]:|~)\\/.test(p) || WSL_UNC.test(p)) && /[^\\]\.[a-z]+$/i.test(p) && localFileKind(p) === "image";
}

/** A pasta do usuário no Linux, vista na pasta do terminal ("/home/ana/x" -> "/home/ana"). */
function linuxHome(ctx: PaneLinkCtx): string | null {
  const cwd = stripFileScheme(ctx.paneCwd ?? "").replace(/^\\\\wsl(?:\$|\.localhost)\\[^\\]+/i, "").replace(/\\/g, "/");
  return /^\/(?:home\/[^/]+|root)(?=\/|$)/.exec(cwd)?.[0] ?? null;
}

/** Caminho pronto para /api/local-file, ou null (não é imagem, é de rede, tem ".." ou não dá para saber onde fica). */
export function chatImagePath(raw: string, ctx: PaneLinkCtx): string | null {
  const t = raw.trim();
  if (!t || t.length > 1024 || /[*?"<>|{}\x00-\x1f]/.test(t) || localFileKind(t) !== "image") return null;
  if (/\s/.test(t) && (COMMAND.test(t) || INNER_ARG.test(t))) return null;
  const p = stripFileScheme(t);
  if (/^[\\/]{2}/.test(p) && !WSL_UNC.test(p)) return null;
  if (/^~[\\/]/.test(p) && paneIsWsl(ctx)) {
    const home = linuxHome(ctx);
    const distro = paneWslDistro(ctx);
    const full = home && distro ? wslUncPath(distro, home + p.slice(1).replace(/\\/g, "/")) : null;
    return safe(full) ? full : null;
  }
  const r = resolveLinkPath(windowsDriveInPosixForm(p) ?? p, ctx);
  return safe(r) ? r : null;
}

/** O caminho e, se for relativo, o mesmo visto das pastas de cima, como no clique do terminal. */
export function chatImageTries(raw: string, ctx: PaneLinkCtx): string[] {
  const p = chatImagePath(raw, ctx);
  return p ? [p, ...upPaths(raw, p, ctx).filter(safe)] : [];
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

// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/chatImages.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

import { IMAGE_FILE_EXT, isUncPath, isWindowsAbsolutePath, windowsDriveInPosixForm } from "./localPath";

export interface ChatImage {
  /** ausente = ainda não foi lida: o visualizador busca `tries` quando ela aparecer */
  src?: string;
  /** caminhos a tentar, em ordem (caminho citado pelo agente) */
  tries?: string[];
  /** caminho no disco (Windows ou UNC), quando é arquivo local */
  path?: string;
  name: string;
}

const IMG_EXT = IMAGE_FILE_EXT.map((e) => e.slice(1)).join("|");
// ![alt](caminho) ou um caminho absoluto solto terminado em extensão de imagem
const MD_RE = /!\[[^\]]*\]\(\s*<?([^)\s>]+(?:\s[^)>]*)?)>?\s*\)/g;
const BARE_RE = new RegExp(String.raw`(?:[A-Za-z]:[\\/]|\\\\|/mnt/[a-zA-Z]/)[^\s"'<>|*?]+?\.(?:${IMG_EXT})(?![\w])`, "gi");

/** O que o Studio põe antes da imagem que abre a mensagem, para o "!" não virar comando no agente (paste_bang.go). */
const IMAGE_LEAD = /^\s*Imagem: (?=!\[image\]\()/;

/** Caminho local de imagem que o Studio pode abrir (Windows, UNC ou /mnt/c); sem "..". Senão null. */
export function localImagePath(raw: string): string | null {
  let p = raw.trim().replace(/^<|>$/g, "");
  const fileUrl = /^file:\/\/\/([A-Za-z]:[\/].*)$/i.exec(p);
  if (fileUrl) p = fileUrl[1]!;
  if (!p || /^[a-z][a-z0-9+.-]*:\/\//i.test(p) || p.includes("..")) return null;
  const drive = windowsDriveInPosixForm(p);
  if (drive) p = drive;
  if (!isWindowsAbsolutePath(p) && !isUncPath(p)) return null;
  if (!new RegExp(String.raw`\.(${IMG_EXT})$`, "i").test(p)) return null;
  return p;
}

/** Imagens locais citadas no texto de uma mensagem (na ordem, sem repetir). */
export function extractUserImages(text: string): string[] {
  const out: string[] = [];
  const add = (r: string) => {
    const p = localImagePath(r);
    if (p && !out.includes(p)) out.push(p);
  };
  for (const m of text.matchAll(MD_RE)) add(m[1]!);
  const rest = text.replace(MD_RE, " ");
  for (const m of rest.matchAll(BARE_RE)) add(m[0]);
  return out;
}

/**
 * Texto da mensagem sem os ![alt](imagem local) que `shown(caminho)` diz estar
 * aparecendo como miniatura (o texto original continua intacto para copiar/reenviar).
 */
export function hideImageMarkdown(text: string, shown: (path: string) => boolean): string {
  let changed = false;
  const out = text.replace(IMAGE_LEAD, "").replace(MD_RE, (all, raw: string) => {
    const p = localImagePath(raw);
    if (!p || !shown(p)) return all;
    changed = true;
    return "";
  });
  if (!changed) return text;
  return out.replace(/[ \t]+\n/g, "\n").replace(/\n[ \t]+/g, "\n").replace(/[ \t]{2,}/g, " ").trim();
}

export function imageName(path: string): string {
  return path.split(/[\\/]/).pop() || path;
}

/** Índice vizinho com volta nas pontas. */
export function stepIndex(i: number, n: number, d: number): number {
  return n <= 0 ? 0 : (((i + d) % n) + n) % n;
}

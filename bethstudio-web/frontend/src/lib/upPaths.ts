// Caminho relativo escrito pelo agente que não existe na pasta do terminal:
// muitos citam a partir da pasta dos repositórios ("acesso/src/x.c" com o
// terminal em repo/mobi-lab/neurotec). Procura nas pastas de cima, da mais
// perto para a mais longe. Testado em tests/upPaths.test.ts.
import { hasScheme, isPosixAbsolutePath, isUncPath, isWindowsAbsolutePath, resolveLinkPath, type PaneLinkCtx } from "./localFile.ts";

const MAX_UP = 8;

/**
 * Os mesmos caminhos relativos, vistos das pastas de cima. Só com pasta no
 * nome: um "README.md" solto na pasta de cima seria outro arquivo.
 */
export function upPaths(raw: string, path: string, ctx: PaneLinkCtx): string[] {
  const t = raw.trim().replace(/^["'`<([]+/, "");
  if (!t || /^~|^\.\./.test(t) || isWindowsAbsolutePath(t) || isUncPath(t) || isPosixAbsolutePath(t) || hasScheme(t)) return [];
  const base = (ctx.paneCwd ? resolveLinkPath(ctx.paneCwd, ctx) : null)?.replace(/[\\/]+$/, "");
  if (!base || !path.startsWith(`${base}\\`)) return [];
  const rel = path.slice(base.length + 1);
  if (!rel.includes("\\") || rel.split("\\").includes("..")) return [];
  // raiz: "C:", "\\wsl.localhost\Debian" ou "\\servidor\pasta"
  const root = isUncPath(base) ? /^\\\\[^\\]+\\[^\\]+/.exec(base)?.[0] : base.slice(0, 2);
  if (!root) return [];
  const out: string[] = [];
  for (let dir = base; dir.length > root.length && out.length < MAX_UP; ) {
    dir = dir.slice(0, dir.lastIndexOf("\\"));
    out.push(`${dir}\\${rel}`);
  }
  return out;
}

/** O primeiro que existe, ou null. `list` devolve os nomes de uma pasta (erro = não existe). */
export async function firstExisting(paths: string[], list: (dir: string) => Promise<string[]>): Promise<string | null> {
  for (const p of paths) {
    const i = p.lastIndexOf("\\");
    const name = p.slice(i + 1);
    const dir = p.slice(0, i);
    const wsl = /^\\\\wsl/i.test(p); // no Linux, maiúscula e minúscula são nomes diferentes
    const names = await list(/^[A-Za-z]:$/.test(dir) ? `${dir}\\` : dir).catch(() => [] as string[]);
    if (names.some((n) => (wsl ? n === name : n.toLowerCase() === name.toLowerCase()))) return p;
  }
  return null;
}

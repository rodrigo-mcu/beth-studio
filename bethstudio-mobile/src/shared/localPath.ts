// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/localPath.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Caminhos de arquivo do Windows, UNC e /mnt/c citados num texto. Puras; usadas por lib/localFile.ts e pelo chat.

export const IMAGE_FILE_EXT = [".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg"] as const;

export function isWindowsAbsolutePath(s: string): boolean {
  return /^[A-Za-z]:[\\/]/.test(s);
}

/** UNC "\\servidor\share\..." (inclui "\\wsl$\..." e "\\wsl.localhost\..."). */
export function isUncPath(s: string): boolean {
  return /^\\\\[^\\]/.test(s);
}

/** "/C:/x" ou "/mnt/c/x" -> "C:\x" (convenções que aparecem depois de tirar o "file://"). */
export function windowsDriveInPosixForm(s: string): string | null {
  const drive = /^\/([A-Za-z]):(\/.*)?$/.exec(s);
  if (drive) return `${drive[1]!.toUpperCase()}:${(drive[2] ?? "\\").replace(/\//g, "\\")}`;
  // /mnt/<UMA letra>/... e' a unidade do Windows montada pelo WSL; qualquer
  // outro /mnt/<nome>/ (disco montado so' no Linux) fica no WSL.
  const mnt = /^\/mnt\/([a-zA-Z])(\/.*)?$/.exec(s);
  if (mnt) return `${mnt[1]!.toUpperCase()}:${(mnt[2] ?? "\\").replace(/\//g, "\\")}`;
  return null;
}

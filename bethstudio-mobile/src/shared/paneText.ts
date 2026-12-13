// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/paneText.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Nome e pasta de um terminal como a lista mostra. Puro; compartilhado com o
// app nativo (bethstudio-mobile/src/shared).

import type { PaneInfo } from "./paneInfo";
import { paneIdentity } from "./paneIdentity";

/** file://host/C:/x/y -> C:\x\y ; file://host/home/u/x -> ~/x ; encurta. */
export function shortCwd(cwd: string, maxSegments = 3): string {
  if (!cwd) return "";
  const { path, sep } = cwdPath(cwd);
  const parts = path.split(sep);
  if (parts.length <= maxSegments + 1) return path;
  return `…${sep}` + parts.slice(-maxSegments).join(sep);
}

/**
 * cwd do host ("file://host/caminho") como caminho legivel: decodificado,
 * "/C:/x" vira "C:\x", sem barra no fim, e a pasta do usuario vira "~".
 */
export function cwdPath(cwd: string): { path: string; sep: "/" | "\\" } {
  let path = cwd;
  if (path.startsWith("file://")) {
    const rest = path.slice("file://".length);
    const slash = rest.indexOf("/");
    path = slash >= 0 ? rest.slice(slash) : "/";
    try {
      path = decodeURIComponent(path);
    } catch {
      /* mantem como veio */
    }
  }
  let sep: "/" | "\\" = "/";
  if (/^\/[A-Za-z]:\//.test(path)) {
    path = path.slice(1).replace(/\//g, "\\");
    sep = "\\";
  }
  if (path.length > 3) path = path.replace(/[\\/]+$/, "");
  const home = [/^C:\\Users\\[^\\]+/i, /^\/home\/[^/]+/, /^\/root(?=\/|$)/];
  for (const re of home) {
    if (re.test(path)) {
      path = path.replace(re, "~");
      break;
    }
  }
  return { path, sep };
}

/**
 * Titulo que e' so' o caminho do executavel do shell
 * (`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`).
 * O PowerShell 5.1 grava isso no titulo do console; nao e' a pasta do terminal.
 */
export function isShellExeTitle(title: string): boolean {
  const t = title.trim();
  return /(?:^|[\\/])(powershell|pwsh|cmd|wsl|bash|conhost|openconsole)(\.exe)?$/i.test(t);
}

/** Nome mostrado na aba e na barra lateral. A ferramenta vence o título
 * do shell (`brian`), para os dois lugares dizerem a mesma coisa. */
export function paneLabel(p: PaneInfo): string {
  const id = paneIdentity({ title: p.title, kind_label: p.kind_label, tool: p.tool, agent: p.agent_name }, "");
  if (id.tool) return id.name;
  // SSH: preferir user@host:port (kind_label / ssh_host) — o titulo do
  // processo Windows às vezes vira "bethstudio-tool.exe" / ".old".
  if (p.kind === "ssh") {
    const host = p.ssh_host?.trim();
    if (host) return host;
    const kl = p.kind_label?.replace(/^SSH\s*·\s*/i, "").trim();
    if (kl) return kl;
  }
  const t = p.title?.trim();
  const shellExe = !!t && isShellExeTitle(t);
  if (t && !shellExe && !/bethstudio-tool(\.exe)?(\.old)?/i.test(t)) return t;
  if (shellExe) {
    const kl = p.kind_label?.trim();
    if (kl && p.kind && p.kind !== "unknown" && p.kind !== "other") return kl;
    const base = t!.split(/[\\/]/).pop();
    if (base) return base;
  }
  if (p.kind === "ssh" && p.kind_label) return p.kind_label.replace(/^SSH\s*·\s*/i, "").trim() || t || `Terminal ${p.pane_id}`;
  return t || `Terminal ${p.pane_id}`;
}

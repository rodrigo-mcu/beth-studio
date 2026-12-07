// Diagnóstico da ponte de agentes (ponte_diag.go, ponte v2): "Ponte: 34 de 38
// agentes conectados" e, por agente fora, o porquê e o que o botão faz.
// Testado em tests/ponteDiag.test.ts.

export interface PonteDiagItem {
  pane: number;
  side: "windows" | "wsl";
  distro?: string;
  tool: string;
  cwd?: string;
  pid?: number;
  name?: string;
  ok: boolean;
  code: string;
  reason: string;
  /** setup = registrar de novo; firewall = liberar a porta do WSL */
  fix?: "setup" | "firewall" | "";
}

export interface PonteDiagView {
  enabled: boolean;
  total: number;
  connected: number;
  summary: string;
  items: PonteDiagItem[];
  notes?: string[];
  checked?: number;
}

export function isPonteDiagView(v: unknown): v is PonteDiagView {
  if (!v || typeof v !== "object") return false;
  const o = v as Record<string, unknown>;
  return typeof o.summary === "string" && typeof o.total === "number" && Array.isArray(o.items);
}

const toolNames: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  grok: "Grok",
  cursor: "Cursor",
  muse: "Muse Code",
  opencode: "OpenCode",
};

/** "Claude no WSL (Debian)", "Codex no Windows". */
export function ponteDiagWho(it: Pick<PonteDiagItem, "tool" | "side" | "distro">): string {
  const t = toolNames[it.tool] ?? it.tool;
  if (it.side === "wsl") return it.distro ? `${t} no WSL (${it.distro})` : `${t} no WSL`;
  return `${t} no Windows`;
}

/** O último nome da pasta. */
export function ponteDiagFolder(cwd?: string): string {
  if (!cwd) return "";
  const parts = cwd.replace(/\\/g, "/").replace(/\/+$/, "").split("/");
  return parts[parts.length - 1] ?? "";
}

/** O texto do botão de cada item ("" = sem botão). */
export function ponteDiagFixLabel(it: Pick<PonteDiagItem, "fix" | "code">): string {
  if (it.fix === "firewall") return "Liberar no firewall";
  if (it.fix === "setup") return it.code === "reg_missing" ? "Registrar" : "Registrar de novo";
  return "";
}

/** O pedido do botão: rota e corpo. */
export function ponteDiagFixRequest(it: PonteDiagItem): { path: string; body: Record<string, string> } | null {
  if (it.fix === "firewall") return { path: "/api/ponte/wsl-linux", body: { action: "firewall", distro: it.distro ?? "" } };
  if (it.fix === "setup") {
    const body: Record<string, string> = { target: it.side, distro: it.distro ?? "", action: "add" };
    if (it.tool !== "claude") body.tool = it.tool;
    return { path: "/api/ponte/setup", body };
  }
  return null;
}

/** Tom do resumo: ok (todos), aviso (algum fora ou nota), neutro (ninguém rodando). */
export function ponteDiagTone(v: Pick<PonteDiagView, "enabled" | "total" | "connected" | "notes">): "ok" | "warn" | "muted" {
  if (!v.enabled || v.total === 0) return (v.notes?.length ?? 0) > 0 ? "warn" : "muted";
  return v.connected < v.total || (v.notes?.length ?? 0) > 0 ? "warn" : "ok";
}

/** Os itens que merecem linha na tela: os de fora e os conectados com aviso. */
export function ponteDiagProblems(v: PonteDiagView): PonteDiagItem[] {
  return v.items.filter((it) => !it.ok || it.code !== "ok");
}

/** Um passo do "Registrar tudo": o pedido e o rótulo de progresso. */
export interface PonteFixStep {
  path: string;
  body: Record<string, string>;
  label: string;
  /** "ouvir sozinho": só regrava se já estava ligado neste lado (hook-check antes) */
  hookIfOn?: boolean;
}

/**
 * "Registrar tudo": um registro por ferramenta e lado (sem repetir), na ordem
 * da lista; o firewall fica de fora (pede administrador, tem botão próprio).
 * Onde o Claude é registrado de novo, o "ouvir sozinho" daquele lado também é
 * migrado, se já estava ligado.
 */
export function ponteDiagFixAll(v: PonteDiagView): PonteFixStep[] {
  const steps: PonteFixStep[] = [];
  const seen = new Set<string>();
  for (const it of ponteDiagProblems(v)) {
    if (it.fix !== "setup") continue;
    const req = ponteDiagFixRequest(it);
    if (!req) continue;
    const key = `${it.tool}|${it.side}|${it.distro ?? ""}`;
    if (seen.has(key)) continue;
    seen.add(key);
    steps.push({ ...req, label: ponteDiagWho(it) });
    if (it.tool === "claude") {
      steps.push({
        path: "/api/ponte/setup",
        body: { target: it.side, distro: it.distro ?? "", action: "hook-add" },
        label: `Ouvir sozinho (${it.side === "wsl" ? "WSL" : "Windows"})`,
        hookIfOn: true,
      });
    }
  }
  return steps;
}

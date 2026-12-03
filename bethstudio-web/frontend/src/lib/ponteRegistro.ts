// Registro estragado da ponte de agentes no Claude (ponte_registro.go).
// Testado em tests/ponteRegistro.test.ts.

export interface PonteRegProblem {
  target: "windows" | "wsl";
  distro?: string;
  problem: string;
}

export interface PonteRegView {
  enabled: boolean;
  problems: PonteRegProblem[];
}

export function isPonteRegView(v: unknown): v is PonteRegView {
  if (!v || typeof v !== "object") return false;
  const o = v as Record<string, unknown>;
  return typeof o.enabled === "boolean" && Array.isArray(o.problems);
}

/** "Claude no Windows" / "Claude no WSL (Debian)". */
export function ponteSideLabel(p: { target: string; distro?: string }): string {
  if (p.target === "wsl") return p.distro ? `Claude no WSL (${p.distro})` : "Claude no WSL";
  return "Claude no Windows";
}

/** A frase da faixa para um problema. */
export function ponteRegText(p: PonteRegProblem): string {
  return `Ponte de agentes: o registro no ${ponteSideLabel(p)} está estragado (${p.problem}). Os agentes desse lado não entram na ponte.`;
}

/** Chave para "Agora não" (some até o problema mudar). */
export function ponteRegKey(p: PonteRegProblem): string {
  return `${p.target}|${p.distro ?? ""}|${p.problem}`;
}

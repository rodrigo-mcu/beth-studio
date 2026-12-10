// Papéis de agentes e nota de progresso (papeis.go). Testado em tests/papeis.test.ts.
// Desligado por padrão: Configurações > Sessões e processos > Papéis de agentes.

export interface Papel {
  id: string;
  name: string;
  instructions: string;
}

export interface PapelRepo {
  path: string;
  text: string;
}

export interface PapeisView {
  enabled: boolean;
  note: boolean;
  papeis: Papel[];
  repos: PapelRepo[];
  modelos?: Papel[];
}

/** Agentes que aceitam instrução extra ao abrir (Claude e Codex). */
export function papelTool(command: string): "claude" | "codex" | null {
  const first = command.trim().split(/\s+/)[0] ?? "";
  const base = first
    .toLowerCase()
    .split(/[\\/]/)
    .pop()!
    .replace(/\.(exe|cmd)$/, "");
  return base === "claude" || base === "codex" ? base : null;
}

/** Mostrar a escolha de papel: chave ligada, papéis existentes e agente que aceita. */
export function showPapelPicker(v: PapeisView | null, command: string | undefined): boolean {
  return !!v?.enabled && v.papeis.length > 0 && !!command && papelTool(command) !== null;
}

/** Validação do formulário antes de salvar (o servidor confere de novo). */
export function papeisDraftError(v: Pick<PapeisView, "papeis" | "repos">): string | null {
  for (const [i, p] of v.papeis.entries()) {
    if (!p.name.trim()) return `Papel ${i + 1}: falta o nome`;
    if (p.name.trim().length > 40) return `${p.name}: nome com até 40 caracteres`;
    if (!p.instructions.trim()) return `${p.name}: escreva as instruções`;
  }
  for (const r of v.repos) {
    if (!r.path.trim() && !r.text.trim()) continue;
    if (!/^(?:[A-Za-z]:[\\/]|\\\\|\/|~)/.test(r.path.trim())) return `${r.path || "Repositório"}: use o caminho completo da pasta`;
    if (!r.text.trim()) return `${r.path}: escreva as instruções`;
  }
  return null;
}

// Cache da configuração para a página: a seção de Configurações avisa ao salvar.
let cached: PapeisView | null = null;
const listeners = new Set<(v: PapeisView | null) => void>();

export function papeisCached(): PapeisView | null {
  return cached;
}

export function setPapeisCached(v: PapeisView | null): void {
  cached = v;
  for (const l of listeners) l(v);
}

export function onPapeis(l: (v: PapeisView | null) => void): () => void {
  listeners.add(l);
  return () => listeners.delete(l);
}

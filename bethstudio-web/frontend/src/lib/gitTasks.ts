// Tarefas isoladas em git worktree (opcional): tipos e funções puras.
// Backend: bethstudio-web/git_tasks*.go. Desenho:
// docs/superpowers/specs/2026-12-10-tarefa-isolada-design.md

export interface TaskRepo {
  id: string;
  name: string;
  shell_id: string;
  path: string;
  worktrees_dir?: string;
  copy?: string[];
  setup?: string;
  cleanup?: string;
  agent?: string;
  base?: string;
}

export interface TaskGitState {
  exists: boolean;
  branch: string;
  upstream: boolean;
  ahead: number;
  behind: number;
  dirty: number;
  unpushed: number;
  error?: string;
  pane_open: boolean;
  compare_base?: string;
}

export interface GitTask {
  id: string;
  repo_id: string;
  repo_name?: string;
  name: string;
  slug: string;
  branch: string;
  base: string;
  path: string;
  root: string;
  shell_id: string;
  pane?: number;
  agent?: string;
  issue?: { number: number; title: string; url: string };
  created: number;
  state?: TaskGitState;
}

export interface TasksView {
  enabled: boolean;
  repos: TaskRepo[];
  tasks: GitTask[];
  shells: { id: string; label: string }[];
  agents: string[];
}

export interface TaskRemote {
  kind: "github" | "gitea" | "";
  host: string;
  web: string;
  owner: string;
  repo: string;
}

export interface ShipInfo {
  root: string;
  branch: string;
  base: string;
  changes: { path: string; status: string }[];
  secrets: string[];
  suggested: string;
  remote?: TaskRemote;
  state: TaskGitState;
  agent_pane?: number;
  task_id?: string;
  task_name?: string;
}

export interface ShipResult {
  committed?: string;
  pushed: boolean;
  pr_url?: string;
  pr_existed?: boolean;
  compare_url?: string;
  warnings: string[];
}

export const TASK_AGENTS: { id: string; label: string }[] = [
  { id: "claude", label: "Claude" },
  { id: "codex", label: "Codex" },
  { id: "grok", label: "Grok" },
  { id: "gemini", label: "Gemini" },
  { id: "opencode", label: "OpenCode" },
  { id: "cursor", label: "Cursor" },
];

/** Evento disparado quando a configuração muda (liga/desliga a opção). */
export const TASKS_CHANGED_EVENT = "bt-git-tasks-changed";

const FOLD: Record<string, string> = {};
for (const [to, from] of Object.entries({ a: "áàâãäå", e: "éèêë", i: "íìîï", o: "óòôõö", u: "úùûü", c: "ç", n: "ñ" })) {
  for (const ch of from) FOLD[ch] = to;
}

/** Mesmo slug do Go (taskSlug): prévia da branch beth/<slug>. */
export function taskSlug(s: string): string {
  let out = "";
  let dash = false;
  for (let ch of s.toLowerCase()) {
    ch = FOLD[ch] ?? ch;
    if (/[a-z0-9]/.test(ch)) {
      out += ch;
      dash = false;
    } else if (!dash && out.length > 0) {
      out += "-";
      dash = true;
    }
    if (out.length >= 40) break;
  }
  return out.replace(/^-+|-+$/g, "");
}

/** Número da issue num link ou "#12"/"12"; null se não parece issue. */
export function issueNumber(ref: string): number | null {
  const t = ref.trim();
  const m = /\/issues\/(\d+)\b/.exec(t) ?? /^#?(\d+)$/.exec(t);
  if (!m) return null;
  const n = Number(m[1]);
  return n > 0 ? n : null;
}

/** Resumo curto do git de uma tarefa: "2 à frente · 1 atrás · 3 sem commit". */
export function taskStateSummary(st: TaskGitState | undefined): string {
  if (!st) return "…";
  if (st.error) return st.error;
  const parts: string[] = [];
  const ref = st.upstream ? "" : st.compare_base ? ` de ${st.compare_base}` : "";
  if (st.ahead) parts.push(`${st.ahead} à frente${ref}`);
  if (st.behind) parts.push(`${st.behind} atrás${ref}`);
  if (st.dirty) parts.push(`${st.dirty} sem commit`);
  if (!st.upstream && st.ahead) parts.push("não enviada");
  return parts.length ? parts.join(" · ") : "limpa";
}

/** O que se perde ao arquivar, em frases. */
export function archiveRisks(st: TaskGitState): string[] {
  const out: string[] = [];
  if (st.dirty) out.push(`${st.dirty} arquivo${st.dirty > 1 ? "s" : ""} com mudanças não commitadas (serão apagados)`);
  if (st.unpushed) out.push(`${st.unpushed} commit${st.unpushed > 1 ? "s" : ""} não enviado${st.unpushed > 1 ? "s" : ""} (perdidos se apagar a branch)`);
  if (st.pane_open) out.push("o terminal da tarefa será fechado (o agente para)");
  return out;
}

/** Nome do lado do repositório pelo shell. */
export function repoSideLabel(shellId: string): string {
  return shellId.startsWith("wsl.") ? `WSL ${shellId === "wsl.default" ? "(padrão)" : shellId.slice(4)}` : "neste computador";
}

/** Texto de linhas → lista (vazias fora). */
export function linesToList(text: string): string[] {
  return text
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
}

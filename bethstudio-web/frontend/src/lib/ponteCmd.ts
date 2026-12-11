// Ponte que abre e comanda agentes (ponte_comanda.go): as opções e o "Pedir
// revisão a outro agente". Tudo desligado por padrão.

export type PonteCmdChild = { pane: number; owner_name: string; name: string; tool: string; cwd: string; side: string; depth: number; at: number };

export type PonteCmdView = {
  enabled: boolean;
  comandar: boolean;
  qualquer: boolean;
  encadear: boolean;
  agents: PonteCmdChild[];
  /** com ?folder=: os agentes da ponte nessa pasta */
  ponte_agents?: { name: string; tool?: string; online: boolean }[];
};

export const PONTE_CMD_OFF: PonteCmdView = { enabled: false, comandar: false, qualquer: false, encadear: false, agents: [] };

/** Os agentes que a ponte sabe abrir (o mesmo de ponteCmdTools no Go). */
export const REVIEW_TOOLS: { id: string; label: string }[] = [
  { id: "codex", label: "Codex" },
  { id: "claude", label: "Claude" },
  { id: "cursor", label: "Cursor" },
  { id: "gemini", label: "Gemini" },
  { id: "opencode", label: "OpenCode" },
  { id: "grok", label: "Grok" },
];

export function ponteCmdPath(folder?: string): string {
  return folder ? `/api/ponte/comandar?folder=${encodeURIComponent(folder)}` : "/api/ponte/comandar";
}

export type ReviewMode = "revisar" | "conflitos";

/** O revisor escolhido: "new:<ferramenta>" (agente novo) ou "pane:<n>" (um já aberto). */
export type ReviewPick = string;

export function reviewBody(opts: {
  folder: string;
  mode: ReviewMode;
  pick: ReviewPick;
  replyTo?: string;
  file?: string;
}): { folder: string; mode: ReviewMode; tool?: string; pane?: number; reply_to?: string; file?: string } | null {
  const body: { folder: string; mode: ReviewMode; tool?: string; pane?: number; reply_to?: string; file?: string } = { folder: opts.folder, mode: opts.mode };
  if (opts.pick.startsWith("new:")) {
    const tool = opts.pick.slice(4);
    if (!REVIEW_TOOLS.some((t) => t.id === tool)) return null;
    body.tool = tool;
  } else if (opts.pick.startsWith("pane:")) {
    const n = Number(opts.pick.slice(5));
    if (!Number.isInteger(n) || n < 0) return null;
    body.pane = n;
  } else {
    return null;
  }
  if (opts.replyTo) body.reply_to = opts.replyTo;
  if (opts.file && opts.mode === "revisar") body.file = opts.file;
  return body;
}

/** O revisor padrão: outro agente que não o da pasta (Codex revisa o Claude, e o contrário). */
export function defaultReviewPick(folderTools: string[]): ReviewPick {
  const has = (t: string) => folderTools.some((x) => x.toLowerCase() === t);
  if (has("codex") && !has("claude")) return "new:claude";
  return "new:codex";
}

export function conflictOpLabel(op?: string): string {
  switch (op) {
    case "rebase":
      return "rebase";
    case "merge":
      return "merge";
    case "cherry-pick":
      return "cherry-pick";
    case "revert":
      return "revert";
  }
  return "merge/rebase";
}

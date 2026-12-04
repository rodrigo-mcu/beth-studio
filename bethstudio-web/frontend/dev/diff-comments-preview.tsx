// Conferência visual do "Comentar mudanças": só desenvolvimento (/dev/diff-comments-preview.html), fora do build.
// Conexão falsa e diff inventado; não toca o Studio nem o host. ?on=0 desliga a opção; ?agents=2 dois agentes; ?phase=running|waiting
import { createRoot } from "react-dom/client";
import "../src/index.css";
import { applyUI, VSCODE_DARK } from "../src/lib/uiTheme.ts";
import { GitDiffPanel } from "../src/components/GitDiffPanel.tsx";
import { setDiffCommentsEnabled } from "../src/lib/diffCommentsStore.ts";

applyUI(VSCODE_DARK);
const q = new URLSearchParams(location.search);
setDiffCommentsEnabled(q.get("on") !== "0");

const PATCH = [
  "@@ -10,7 +10,9 @@ export function load()",
  " function load(path: string) {",
  "-  const raw = read(path);",
  "+  const raw = readFileSync(path, 'utf8');",
  "+  if (!raw) return null;",
  "   return parse(raw);",
  " }",
  " ",
  "+export const VERSION = 2;",
].join("\n");

const sent: string[] = [];
(window as unknown as { __sent: string[] }).__sent = sent;
const conn = {
  api: async (path: string, body?: Record<string, unknown>) => {
    if (path === "/api/worktree/diff") return { status: "alterado", binary: false, patch: PATCH, rel: "src/load.ts" };
    sent.push(`${path} ${JSON.stringify(body ?? {}).slice(0, 4000)}`);
    return { text: "Mensagem longa (digitada). Leia o arquivo: /tmp/x.txt", view: {} };
  },
  paste: (pane: number, data: string) => (sent.push(`paste ${pane} ${data}`), true),
  send: (pane: number, data: string) => (sent.push(`send ${pane} ${JSON.stringify(data)}`), true),
} as never;

const phase = q.get("phase") ?? "ready";
const agents = [{ pane: 3, label: "Claude (api)", phase }].concat(q.get("agents") === "2" ? [{ pane: 5, label: "Codex (web)", phase: "ready" }] : []);

createRoot(document.getElementById("root")!).render(
  <GitDiffPanel conn={conn} path="C:\proj\src\load.ts" folder="C:\proj" onClose={() => undefined} agents={agents} queueEnabled={q.get("queue") === "1"} />,
);

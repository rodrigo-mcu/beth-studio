// Página de conferência visual das abas: só desenvolvimento (npm run dev, /dev/tabs-preview.html),
// NÃO entra no build. Parâmetros: ?theme=dark|light|navy&look=original|mac&tab=strong|soft
import { createRoot } from "react-dom/client";
import type { ComponentProps } from "react";
import "../src/index.css";
import { applyUI, LIGHT, NAVY_DARK, VSCODE_DARK } from "../src/lib/uiTheme.ts";
import { TabBar } from "../src/components/TabBar.tsx";
import { setOriginalStyle } from "../src/lib/uiStyle.ts";
import { parseTabHighlight, saveTabHighlight } from "../src/lib/tabHighlight.ts";

const q = new URLSearchParams(location.search);
const theme = q.get("theme") ?? "light";
applyUI(theme === "light" ? LIGHT : theme === "navy" ? NAVY_DARK : VSCODE_DARK);
const orig = q.get("look") !== "mac";
setOriginalStyle(orig);
saveTabHighlight(parseTabHighlight(q.get("tab")));

const names = ["PROJETO-A", "FISCAL", "COMERCIAL", "CONCORRENTES", "ATENDIMENTO", "site"];
const layout = {
  active: "t3",
  tabs: names.map((name, i) => ({ id: `t${i}`, name, root: { type: "leaf", id: `l${i}`, pane: i + 1 } })),
};
const noop = () => undefined;
const props = {
  layout, onActivate: noop, onAdd: noop, onRename: noop, onClose: noop, onMoveTab: noop, onDropPane: noop, onSearch: noop,
  onGrid: noop, onToggleFiles: noop, onGeneral: noop, waitingTabs: new Set(["t1"]), sidebarCollapsed: true, onToggleSidebar: noop,
  tabTitle: (t: { name: string }) => t.name, tabIdentity: (t: { name: string }) => ({ name: t.name, tool: "claude" }), hideActions: true,
} as unknown as ComponentProps<typeof TabBar>;

createRoot(document.getElementById("root")!).render(
  <div className="bt-main" style={orig ? { background: "rgb(var(--bt-bg-body))" } : undefined}>
    <TabBar {...props} />
    <div className={orig ? "m-2 rounded-md border border-border" : "bt-term-frame"} style={{ height: 90, background: "rgb(var(--bt-bg-term))" }} />
  </div>,
);

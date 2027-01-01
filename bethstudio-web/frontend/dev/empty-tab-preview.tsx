// Página de conferência visual da aba vazia: só desenvolvimento (npm run dev, /dev/empty-tab-preview.html),
// NÃO entra no build. Parâmetros: ?theme=dark|light|navy&look=original|mac
import { createRoot } from "react-dom/client";
import type { ComponentProps } from "react";
import "../src/index.css";
import { applyUI, LIGHT, NAVY_DARK, VSCODE_DARK } from "../src/lib/uiTheme.ts";
import { EmptyTabBoard } from "../src/components/EmptyTabBoard.tsx";
import { setOriginalStyle } from "../src/lib/uiStyle.ts";

const q = new URLSearchParams(location.search);
const theme = q.get("theme") ?? "light";
applyUI(theme === "light" ? LIGHT : theme === "navy" ? NAVY_DARK : VSCODE_DARK);
setOriginalStyle(q.get("look") !== "mac");
const noop = () => undefined;
const props = {
  conn: { requestShells: noop },
  shells: [
    { id: "wsl.default", label: "WSL (default distro)" }, { id: "powershell", label: "PowerShell 5.1" },
    { id: "pwsh", label: "PowerShell 7+ (perfil do cliente com um nome bem comprido)" }, { id: "cmd", label: "cmd.exe" }, { id: "gitbash", label: "Git Bash" },
  ],
  panes: [
    { pane_id: 1, title: "API da loja com um título de sessão bem comprido", kind: "wsl", kind_label: "WSL", tool: "claude" },
    { pane_id: 2, title: "cmd.exe", kind: "cmd", kind_label: "cmd" },
  ],
  readOnly: false, dragging: false, onDrop: noop, onOpen: noop, onSpawn: noop, onOpenTools: noop,
} as unknown as ComponentProps<typeof EmptyTabBoard>;

createRoot(document.getElementById("root")!).render(
  <div className="flex h-screen">
    <EmptyTabBoard {...props} />
  </div>,
);

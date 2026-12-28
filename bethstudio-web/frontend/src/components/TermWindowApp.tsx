import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { PanelTopOpen } from "lucide-react";
import { Connection } from "@/lib/connection";
import { setDiagSender } from "@/lib/diagReport";
import { loadCatalog, useCatalog } from "@/lib/appearance";
import { paneLabel } from "@/lib/panes";
import { isMacTitlebar, useWindowState, winCommand } from "@/lib/windowFrame";
import { LIGHT, NAVY_DARK, VSCODE_DARK, applyUI, deriveUI, followedTermTheme, normalizeUIMode, type UIColors } from "@/lib/uiTheme";
import type { ChatState } from "@/lib/chat";
import { IconButton } from "./IconButton";
import { ListenDock } from "./Listen";
import { TerminalView } from "./TerminalView";
import { TopResizeEdges, WindowControls } from "./WindowControls";

const conn = new Connection();
setDiagSender((b) => conn.api("/api/log/event", b));
// Temas e fontes: sem isto o terminal cai no tema padrao (visual diferente do da aba).
void loadCatalog(conn);
const pane = Number(new URLSearchParams(window.location.search).get("pane"));

function closeMacWindow() {
  const w = window as unknown as {
    webkit?: { messageHandlers?: { bethDrag?: { postMessage: (v: string) => void } } };
  };
  w.webkit?.messageHandlers?.bethDrag?.postMessage("close");
  window.close();
}

/**
 * Processo --term: um terminal destacado em janela nativa. Usa o mesmo
 * servidor e o mesmo host do Studio. Fechar a janela NUNCA encerra o terminal.
 *
 * macOS: uma barra só (FullSizeContentView) — a header do TerminalView é a
 * titlebar, com espaço para os semáforos. Windows: chrome frameless próprio.
 */
export function TermWindowApp() {
  const snap = useSyncExternalStore(conn.subscribe, conn.getSnapshot);
  const winState = useWindowState();
  const catalog = useCatalog();
  const mac = isMacTitlebar();
  const info = useMemo(() => snap.panes?.find((p) => p.pane_id === pane), [snap.panes]);

  // mesmo tema da interface do Studio
  const colors = useMemo<UIColors>(() => {
    const m = snap.settings?.ui_theme;
    const mode = normalizeUIMode(m?.mode);
    if (mode === "dark") return VSCODE_DARK;
    if (mode === "navy") return NAVY_DARK;
    if (mode === "light") return LIGHT;
    const followId = followedTermTheme(snap.settings);
    if (mode === "follow" && !followId) return VSCODE_DARK;
    const t = catalog.themeById.get(mode === "follow" ? followId : (m?.theme_id ?? ""));
    return t ? deriveUI(t) : VSCODE_DARK;
  }, [snap.settings, catalog]);
  useEffect(() => applyUI(colors), [colors]);

  useEffect(() => {
    conn.setWatched([pane]);
  }, []);

  // o Studio sabe ler a conversa deste terminal? (botão "Ouvir a última resposta")
  const [canListen, setCanListen] = useState(false);
  useEffect(() => {
    const load = () => {
      if (document.visibilityState === "hidden") return;
      conn
        .api<ChatState>("/api/chat")
        .then((v) => setCanListen(!!v.panes[String(pane)]))
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, 4000);
    return () => window.clearInterval(t);
  }, []);

  const title = info ? paneLabel(info) : `Terminal ${pane}`;
  useEffect(() => {
    // Windows: FindWindow usa "Terminal N". Mac: título útil no Mission Control.
    document.title = mac ? title : `Terminal ${pane}`;
  }, [mac, title, pane]);

  const attach = () => {
    void conn.api("/api/term/drag", { pane_id: pane, x: 0, y: 0, end: true, attach: true }).catch(() => undefined);
  };

  const close = () => {
    if (mac) closeMacWindow();
    else winCommand("close");
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-bg-body text-text-1">
      {!mac && (
        <>
          <TopResizeEdges state={winState} />
          <div
            className="flex h-7 shrink-0 select-none items-start gap-2 border-b border-border px-2 pt-1"
            onMouseDown={(e) => {
              if (e.button === 0 && !(e.target as HTMLElement).closest("button,[data-no-drag]")) winCommand("drag");
            }}
            onDoubleClick={(e) => {
              if (!(e.target as HTMLElement).closest("button,[data-no-drag]")) winCommand("toggle");
            }}
          >
            <span className="min-w-0 flex-1 truncate pl-1 text-xs leading-6 text-text-2">{title}</span>
            <div className="flex h-6 items-center">
              <IconButton label="Encaixar de volta no Beth Studio" onClick={attach}>
                <PanelTopOpen size={15} />
              </IconButton>
            </div>
            <WindowControls state={winState} closeTitle="Fechar a janela (o terminal continua rodando)" />
          </div>
        </>
      )}
      <div className={mac ? "flex min-h-0 flex-1" : "flex min-h-0 flex-1 p-1"}>
        <TerminalView
          conn={conn}
          paneId={pane}
          pane={info}
          listLoaded={snap.panes !== null}
          readOnly={snap.status?.read_only ?? false}
          settings={snap.settings}
          focused={false}
          canClose={false}
          onFocus={() => undefined}
          onClose={close}
          onAttach={mac ? attach : undefined}
          macWindowChrome={mac}
          aloneInHost
          listen={canListen}
        />
        <ListenDock conn={conn} panes={snap.panes} label={() => title} />
      </div>
    </div>
  );
}

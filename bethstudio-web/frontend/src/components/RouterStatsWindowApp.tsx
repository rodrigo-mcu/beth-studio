import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { BarChart3 } from "lucide-react";
import { loadCatalog, useCatalog } from "@/lib/appearance";
import { chooseCstTab } from "@/lib/claudeRouter";
import { Connection } from "@/lib/connection";
import { setDiagSender } from "@/lib/diagReport";
import { installLinkGuard } from "@/lib/links";
import { startSettingsRelay } from "@/lib/settingsRelay";
import { onSettingsMessage, settingsChannel } from "@/lib/settingsWindow";
import { useNoFileDrop, useStudioLook } from "@/lib/studioWindow";
import type { UIColors } from "@/lib/uiTheme";
import { startDrag, useWindowState, winCommand } from "@/lib/windowFrame";
import { RouterStatsPage } from "./RouterStatsPage";
import { TooltipLayer } from "./TooltipLayer";
import { TopResizeEdges, WindowControls } from "./WindowControls";
import { ZoomBadge } from "./ZoomBadge";

const conn = new Connection();
setDiagSender((b) => conn.api("/api/log/event", b));
installLinkGuard(conn);
void loadCatalog(conn);

/** Ferramentas > Estatísticas do Router em janela própria do Windows (settings_window.go). */
export function RouterStatsWindowApp() {
  const snap = useSyncExternalStore(conn.subscribe, conn.getSnapshot);
  const winState = useWindowState();
  const catalog = useCatalog();
  const [notice, setNotice] = useState<string | null>(null);
  const [preview, setPreview] = useState<UIColors | null>(null);
  const shown = useStudioLook(snap.settings, catalog, preview);
  useNoFileDrop();
  useEffect(startSettingsRelay, []);
  useEffect(() => {
    // um tema em prova nas Configurações aparece aqui também; fechadas, volta o salvo
    const offMsg = onSettingsMessage(settingsChannel(), (m) => m.t === "preview" && setPreview(m.colors));
    const offOpen = conn.onUiOpen((what) => what === "config-janela-fechou" && setPreview(null));
    return () => {
      offMsg();
      offOpen();
    };
  }, []);
  useEffect(() => {
    if (!notice) return;
    const t = window.setTimeout(() => setNotice(null), 2600);
    return () => window.clearTimeout(t);
  }, [notice]);

  const openModels = useCallback(async () => {
    chooseCstTab("modelos");
    winCommand("allow-front");
    await new Promise((r) => window.setTimeout(r, 80));
    await conn.api("/api/settings/window", { action: "studio", what: "config-abrir", section: "claude-studio" }).catch((e: Error) => setNotice(`Erro: ${e.message}`));
  }, []);

  if (!shown) return <div id="boot" />; // o mesmo texto de abertura do index.html
  return (
    <div className="flex h-screen w-screen flex-col bg-bg-body text-text-1">
      <TopResizeEdges state={winState} />
      <div className="flex h-8 shrink-0 select-none items-start gap-2 border-b border-border px-2 pt-1" onMouseDown={startDrag} onDoubleClick={(e) => e.target === e.currentTarget && winCommand("toggle")}>
        <span className="pointer-events-none flex h-6 min-w-0 flex-1 items-center gap-2 pl-1 text-[13px] font-semibold">
          <BarChart3 size={14} className="shrink-0 text-accent-text" />
          <span className="truncate">Estatísticas do Router</span>
        </span>
        <WindowControls state={winState} />
      </div>
      <RouterStatsPage conn={conn} onMessage={setNotice} onOpenModels={() => void openModels()} />
      {notice && (
        <div className="pointer-events-none fixed bottom-4 left-1/2 z-[60] -translate-x-1/2 rounded bg-bg-card px-3 py-1.5 text-text-1 shadow-lg ring-1 ring-border" role="status">
          {notice}
        </div>
      )}
      <ZoomBadge />
      <TooltipLayer />
    </div>
  );
}

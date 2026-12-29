import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { PanelTopOpen, Settings } from "lucide-react";
import { loadCatalog, useCatalog } from "@/lib/appearance";
import { Connection } from "@/lib/connection";
import { setDiagSender } from "@/lib/diagReport";
import { installLinkGuard } from "@/lib/links";
import { useNotifyPrefs } from "@/lib/notify";
import { settingsPage, type SettingsSection, type SettingsTarget } from "@/lib/settingsSection";
import { startSettingsRelay } from "@/lib/settingsRelay";
import { parseSettingsEvent, saveSettingsWindow, settingsChannel, type SettingsMessage } from "@/lib/settingsWindow";
import type { SettingsEvent } from "@/lib/types";
import { setOriginalStyle } from "@/lib/uiStyle";
import { applyUI, knownUIColors, type UIColors } from "@/lib/uiTheme";
import { startDrag, useWindowState, winCommand } from "@/lib/windowFrame";
import { SettingsDialog, type SidebarPrefs } from "./SettingsDialog";
import { TooltipLayer } from "./TooltipLayer";
import { TopResizeEdges, WindowControls } from "./WindowControls";
import { ZoomBadge } from "./ZoomBadge";

const conn = new Connection();
setDiagSender((b) => conn.api("/api/log/event", b));
installLinkGuard(conn);
void loadCatalog(conn);

const firstSection = settingsPage((new URLSearchParams(window.location.search).get("sec") ?? undefined) as SettingsTarget | undefined);
const reloaded = (performance.getEntriesByType("navigation")[0] as PerformanceNavigationTiming | undefined)?.type === "reload";

/**
 * Processo --settings (settings_window.go): as Configurações em janela própria do Windows, no
 * servidor do Studio que a abriu. O que só faz sentido no Studio (lista de terminais parados,
 * pausa combinada) é pedido a ele, que vem para a frente.
 */
export function SettingsWindowApp() {
  const snap = useSyncExternalStore(conn.subscribe, conn.getSnapshot);
  const winState = useWindowState();
  const catalog = useCatalog();
  const [notify, setNotify] = useNotifyPrefs();
  const [notice, setNotice] = useState<string | null>(null);
  const [preview, setPreview] = useState<UIColors | null>(null);
  const [asked, setAsked] = useState({ sec: firstSection, n: 0 });
  const section = useRef<SettingsSection>(firstSection);

  // O conteúdo só aparece com o tema e o estilo salvos já aplicados: mostrado antes, ele trocava de
  // cor e de estilo na frente do usuário (a janela piscava ao abrir). Sem resposta, aparece assim mesmo.
  const colors = useMemo(() => knownUIColors(snap.settings, catalog.themes && catalog.themeById), [snap.settings, catalog]);
  const [late, setLate] = useState(false);
  const [shown, setShown] = useState(false);
  useEffect(() => {
    const t = window.setTimeout(() => setLate(true), 1500);
    return () => window.clearTimeout(t);
  }, []);
  const look = snap.settings?.sidebar?.look;
  useLayoutEffect(() => {
    const c = preview ?? colors;
    if (c) applyUI(c);
    if (!c && !late) return;
    setOriginalStyle(look !== "card");
    setShown(true);
  }, [preview, colors, look, late]);
  useEffect(startSettingsRelay, []);

  // pediram outra seção com a janela aberta, ou enquanto ela abria
  useEffect(() => {
    const go = (sec: SettingsSection) => setAsked((a) => ({ sec, n: a.n + 1 }));
    const off = conn.onUiOpen((what) => {
      const e = parseSettingsEvent(what);
      if (e?.kind === "window") go(e.section);
    });
    if (!reloaded)
      conn
        .api<{ section?: SettingsSection }>("/api/settings/window")
        .then((r) => r.section && r.section !== firstSection && go(r.section))
        .catch(() => undefined);
    return off;
  }, []);

  // soltar um arquivo aqui não pode navegar a janela para ele
  useEffect(() => {
    const block = (e: DragEvent) => {
      if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
    };
    window.addEventListener("dragover", block);
    window.addEventListener("drop", block);
    return () => {
      window.removeEventListener("dragover", block);
      window.removeEventListener("drop", block);
    };
  }, []);

  useEffect(() => {
    if (!notice) return;
    const t = window.setTimeout(() => setNotice(null), 2600);
    return () => window.clearTimeout(t);
  }, [notice]);

  const onPreviewUI = (c: UIColors | null) => {
    setPreview(c);
    settingsChannel()?.postMessage({ t: "preview", colors: c } satisfies SettingsMessage);
  };

  const askStudio = async (what: "config" | "parados" | "pausa") => {
    winCommand("allow-front");
    await new Promise((r) => window.setTimeout(r, 80));
    await conn.api("/api/settings/window", { action: "studio", what, section: section.current });
  };
  const failed = (e: Error) => setNotice(`Erro: ${e.message}`);

  const sidebar: SidebarPrefs = snap.settings?.sidebar ?? { collapsed: false, width: 288 };
  const saveSidebar = (p: Partial<SidebarPrefs>) =>
    void conn
      .api<SettingsEvent>("/api/settings/sidebar", { ...sidebar, ...p })
      .then((s) => conn.setSettings(s))
      .catch(failed);

  if (!shown) return <div id="boot" />; // o mesmo "Abrindo Configurações…" do index.html
  return (
    <div className="flex h-screen w-screen flex-col bg-bg-body text-text-1">
      <TopResizeEdges state={winState} />
      <div className="flex h-8 shrink-0 select-none items-start gap-2 border-b border-border px-2 pt-1" onMouseDown={startDrag} onDoubleClick={(e) => e.target === e.currentTarget && winCommand("toggle")}>
        <span className="pointer-events-none flex h-6 min-w-0 flex-1 items-center gap-2 pl-1 text-[13px] font-semibold">
          <Settings size={14} className="shrink-0 text-accent-text" />
          <span className="truncate">Configurações</span>
        </span>
        <button
          type="button"
          className="flex h-6 shrink-0 items-center gap-1.5 rounded px-2 text-[12px] text-text-2 hover:bg-bg-hover hover:text-text-1"
          title="Fecha esta janela; daqui em diante as Configurações abrem dentro do Studio"
          onClick={() => {
            saveSettingsWindow(() => localStorage, false);
            void askStudio("config")
              .then(() => winCommand("close"))
              .catch(failed);
          }}
        >
          <PanelTopOpen size={14} /> Voltar para dentro do Studio
        </button>
        <WindowControls state={winState} />
      </div>
      <SettingsDialog
        standalone
        conn={conn}
        catalog={catalog}
        settings={snap.settings}
        panes={snap.panes}
        defaultThemeId={snap.settings?.default?.theme ?? ""}
        onPreviewUI={onPreviewUI}
        onMessage={setNotice}
        notify={notify}
        onNotify={setNotify}
        sidebar={sidebar}
        saveSidebar={saveSidebar}
        initialSection={asked.sec}
        openedAt={asked.n}
        onSection={(sec) => {
          section.current = sec;
          // "Recarregar interface" volta à mesma seção
          const q = new URLSearchParams(window.location.search);
          q.set("sec", sec);
          window.history.replaceState(null, "", `${window.location.pathname}?${q}`);
        }}
        onIdle={() => void askStudio("parados").catch(failed)}
        onPausa={() => void askStudio("pausa").catch(failed)}
        onClose={() => winCommand("close")}
      />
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

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import type { PaneInfo } from "@/lib/types";
import { paneLabel } from "@/lib/panes";
import { Connection } from "@/lib/connection";
import { checkSession, type SessionState } from "./session";
import { offlineVerdict } from "./retry";
import { AgentList } from "./AgentList";
import { AgentChat } from "./AgentChat";
import { cleanTitle, touchRecent, type Recent } from "./text";
import { prefetchIds, rememberScreen } from "./screenCache";
import { MemAlert } from "./MemAlert";
import { WslDownAlert } from "./WslDownAlert";
import { appStart, backToNativeList, nativeHidden, NATIVE_SIDE_EVENT } from "@/lib/phoneNative";
import { leavingFor, panelIsBase, paneWasPushed, placeOf } from "@/lib/phonePanel";
import { Panel, PanelContext } from "./Panel";

const RECENT_KEY = "bethphone.recent";

function loadRecent(): Recent {
  try {
    const v = JSON.parse(localStorage.getItem(RECENT_KEY) ?? "{}") as Recent;
    return v && typeof v === "object" ? v : {};
  } catch {
    return {};
  }
}

/** Já entrou: abre o socket e alterna entre a lista e um terminal. */
export function Studio({ local, onSession }: { local: boolean; onSession: (s: SessionState) => void }) {
  const connRef = useRef<Connection | null>(null);
  if (!connRef.current) connRef.current = new Connection();
  const conn = connRef.current;
  const snap = useSyncExternalStore(conn.subscribe, conn.getSnapshot);
  // Dentro do app com a lista nativa: a URL diz o que abrir (#pane=, #launch, #grid, #painel). No
  // navegador, só o #painel. O # fica na URL: recarregar (puxar a página, voltar da falha de rede) abre o mesmo terminal.
  const [start] = useState(() => {
    const s = appStart(window.location.hash);
    // a entrada pode guardar a tela de antes de recarregar: vale a que abre agora
    window.history.replaceState(s.panel ? { panel: true, base: true } : null, "");
    return s;
  });
  const [paneId, setPaneId] = useState<number | null>(start.pane);
  const [panel, setPanel] = useState(start.panel);
  const [pcDown, setPcDown] = useState(false);
  const [recent, setRecent] = useState<Recent>(loadRecent);
  const [storedNames, setStoredNames] = useState<Record<string, string>>({});

  // Nomes das abas dados no Studio. Chegam ao vivo quando mudam (evento
  // settings); ao abrir e quando a lista muda, o celular pede de novo.
  const paneKey = snap.panes?.map((p) => p.pane_id).join(",") ?? "";
  useEffect(() => {
    if (snap.socket !== "open") return;
    void conn
      .api<Record<string, string>>("/api/phone/names")
      .then(setStoredNames)
      .catch(() => undefined);
  }, [conn, snap.socket, paneKey]);
  const names = snap.settings?.pane_names ?? storedNames;
  const nameOf = useCallback((p: PaneInfo) => names[String(p.pane_id)]?.trim() || cleanTitle(paneLabel(p)), [names]);

  // Sair do Studio (senha vencida, Sair): fecha o socket antes de trocar de tela.
  const leave = (s: SessionState) => {
    conn.dispose();
    onSession(s);
  };

  // Na lista: busca uma vez a tela dos agentes que esperam e dos abertos por
  // último, para o toque mostrar algo na hora (ver screenCache.ts). Recebida
  // a primeira tela de cada um (ou em 4 s), para de observar: nada de ficar
  // recebendo telas de terminais que não estão abertos.
  const paneIds = snap.panes?.map((p) => p.pane_id) ?? [];
  const prefetch = prefetchIds({ panes: paneIds, waiting: Object.keys(snap.agents).map(Number), recent }).join(",");
  useEffect(() => {
    if (paneId != null) {
      conn.setWatched([paneId]);
      return;
    }
    const ids = prefetch ? prefetch.split(",").map(Number) : [];
    if (snap.socket !== "open" || !ids.length) {
      conn.setWatched([]);
      return;
    }
    const left = new Set(ids);
    const done = () => conn.setWatched([]);
    const stops = ids.map((id) =>
      conn.onScreen(id, (ev) => {
        rememberScreen(ev);
        left.delete(id);
        if (!left.size) done();
      }),
    );
    conn.setWatched(ids);
    const t = window.setTimeout(done, 4000);
    return () => {
      window.clearTimeout(t);
      stops.forEach((s) => s());
    };
  }, [conn, paneId, prefetch, snap.socket]);

  // Voltar do Android/gesto do iPhone fecha o terminal em vez de sair do app.
  useEffect(() => {
    const onPop = (e: PopStateEvent) => {
      // voltou de um arquivo aberto na conversa (Files.tsx): o terminal continua aberto
      if ((e.state as { file?: boolean } | null)?.file === false) return;
      const at = placeOf(e.state);
      setPanel(at.panel);
      setPaneId(at.pane);
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const open = (id: number) => {
    // O último aberto vai para o topo da lista (fica neste celular).
    const alive = snap.panes ? new Set(snap.panes.map((p) => p.pane_id)) : undefined;
    const next = touchRecent(recent, id, Date.now(), alive);
    setRecent(next);
    try {
      localStorage.setItem(RECENT_KEY, JSON.stringify(next));
    } catch {
      /* sem storage */
    }
    window.history.pushState({ pane: id }, "");
    setPanel(false);
    setPaneId(id);
  };
  const openPanel = () => {
    window.history.replaceState(leavingFor(window.history.state, paneId), "");
    window.history.pushState({ panel: true }, "");
    setPaneId(null);
    setPanel(true);
  };
  const closePanel = () => {
    if (!panelIsBase(window.history.state)) return window.history.back();
    if (backToNativeList()) return;
    window.history.replaceState(null, "", window.location.pathname + window.location.search);
    setPanel(false);
  };
  const back = () => {
    // aberto pela lista nativa do app: volta para ela
    const pushed = paneWasPushed(window.history.state);
    if (!pushed && start.pane != null && paneId === start.pane && backToNativeList()) return;
    if (pushed) window.history.back();
    else setPaneId(null);
  };

  // Socket caiu: a senha venceu (volta ao login) ou o PC saiu do ar (aviso). Uma
  // checagem que falha uma vez não prova nada (sinal fraco, proxy trocando de
  // sessão): confere de 3 em 3 s e só avisa depois de várias falhas seguidas.
  useEffect(() => {
    if (snap.socket === "open") {
      setPcDown(false);
      return;
    }
    if (local) return;
    let off = false;
    let fails = 0;
    let t = 0;
    const tick = () => {
      void checkSession().then((s) => {
        if (off) return;
        if (s === "login") return leave("login");
        fails = s === "offline" ? fails + 1 : 0;
        setPcDown(offlineVerdict(fails));
        t = window.setTimeout(tick, 3000);
      });
    };
    t = window.setTimeout(tick, 2500);
    return () => {
      off = true;
      window.clearTimeout(t);
    };
  }, [snap.socket, local, onSession]);

  // Escondida atrás do Chat do app: para de receber a tela do terminal.
  useEffect(() => {
    const onSide = () => conn.setWatchPaused(nativeHidden());
    onSide();
    window.addEventListener(NATIVE_SIDE_EVENT, onSide);
    return () => window.removeEventListener(NATIVE_SIDE_EVENT, onSide);
  }, [conn]);

  // Voltou ao app depois de um tempo: atualiza a lista.
  useEffect(() => {
    const onVis = () => {
      if (document.visibilityState === "visible") conn.refreshList();
    };
    document.addEventListener("visibilitychange", onVis);
    return () => document.removeEventListener("visibilitychange", onVis);
  }, [conn]);

  const info = paneId != null ? snap.panes?.find((p) => p.pane_id === paneId) : undefined;
  const memAlert = <MemAlert conn={conn} items={snap.cpuHogs} />;
  const connBanner =
    snap.socket === "open" ? null : pcDown ? (
      <div className="p-banner p-banner--bad" role="status">
        O PC está desconectado do servidor. Tentando de novo…
      </div>
    ) : (
      <div className="p-banner" role="status">
        Conectando ao PC…
      </div>
    );
  const banner = (
    <>
      {connBanner}
      <WslDownAlert conn={conn} restore={snap.restore} />
      {memAlert}
    </>
  );

  return (
    <PanelContext.Provider value={openPanel}>
      <div className="p-app">
        <div className="p-col">
          {panel ? (
            <Panel conn={conn} panes={snap.panes} agents={snap.agents} nameOf={nameOf} banner={banner} onOpen={open} onBack={closePanel} />
          ) : paneId != null && info ? (
            <AgentChat
              key={info.pane_id}
              conn={conn}
              info={info}
              agent={snap.agents[info.pane_id]}
              name={nameOf(info)}
              readOnly={snap.status?.read_only ?? false}
              banner={banner}
              onBack={back}
            />
          ) : paneId != null && paneId === start.pane && !snap.panes ? (
            <div className="p-scroll">
              <div className="p-empty">
                <strong>Abrindo o terminal…</strong>
              </div>
            </div>
          ) : (
            <AgentList
              conn={conn}
              panes={snap.panes}
              agents={snap.agents}
              recent={recent}
              nameOf={nameOf}
              online={snap.socket === "open"}
              gone={paneId != null && snap.panes != null && !info}
              banner={banner}
              canLogout={!local}
              kindOrder={snap.settings?.sidebar?.kind_order}
              onOpen={open}
              onLogout={() => leave("login")}
              startLaunch={start.launch}
              startGrid={start.grid}
              onAppBack={start.pane != null || start.launch || start.grid || start.panel ? backToNativeList : undefined}
            />
          )}
        </div>
      </div>
    </PanelContext.Provider>
  );
}

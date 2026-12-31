import { useCallback, useEffect, useRef, useState } from "react";
import { BarChart3 } from "lucide-react";
import { pickRoute, type RouterModel, type RouterView } from "@/lib/claudeRouter";
import type { CstView } from "@/lib/claudeStudio";
import { sentence } from "@/lib/claudeStudio";
import { CST_CHANGED, cstRefresh } from "@/lib/claudeStudioHook";
import type { Connection } from "@/lib/connection";
import { ClaudeStudioStats } from "./ClaudeStudioStats";
import { SpendHost } from "./ProviderSpend";
import { FloatingDialog } from "./settings/FloatingDialog";
import { SettingsHint } from "./settings/SettingsUI";

const EVERY = 10_000;

/** As Estatísticas do Router sem o resto das Configurações: em janela própria ou na caixa abaixo. */
export function RouterStatsPage({ conn, onMessage, onOpenModels }: { conn: Connection; onMessage: (m: string) => void; onOpenModels: () => void }) {
  const [view, setView] = useState<RouterView | null>(null);
  const [providers, setProviders] = useState<{ id: string; name: string; panel?: boolean }[]>([]);
  const [err, setErr] = useState("");
  // a resposta de uma leitura começada antes de uma troca não desfaz a troca na tela
  const turn = useRef(0);

  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const names = () =>
      conn
        .api<CstView>("/api/claude-studio")
        .then((v) => alive && setProviders(v.providers))
        .catch(() => undefined); // os nomes também vêm com as medidas
    const read = async () => {
      clearTimeout(timer);
      if (!document.hidden) {
        const mine = turn.current;
        try {
          const v = await conn.api<RouterView>("/api/claude-studio/router");
          if (!alive) return;
          if (mine === turn.current) setView(v);
          setErr("");
        } catch (e) {
          if (alive) setErr(sentence((e as Error).message));
        }
      }
      if (alive) {
        clearTimeout(timer);
        timer = setTimeout(() => void read(), EVERY);
      }
    };
    const changed = () => {
      void names();
      void read();
    };
    changed();
    window.addEventListener(CST_CHANGED, changed);
    return () => {
      alive = false;
      clearTimeout(timer);
      window.removeEventListener(CST_CHANGED, changed);
    };
  }, [conn]);

  const onPick = useCallback(
    async (m: RouterModel, provider: string) => {
      turn.current++;
      try {
        const v = await conn.api<RouterView>("/api/claude-studio/router/model", { model: pickRoute(m, provider) });
        turn.current++;
        setView(v);
        setErr("");
        cstRefresh(conn);
        onMessage(`${m.name}: ${providers.find((p) => p.id === provider)?.name ?? "o provedor"} atende a partir do próximo pedido`);
      } catch (e) {
        setErr(sentence((e as Error).message));
      }
    },
    [conn, onMessage, providers],
  );

  return (
    <div className="bt-rst-page">
      {err && (
        <SettingsHint className="text-status-err">
          <span role="alert">{err}</span>
        </SettingsHint>
      )}
      {!view && !err && <SettingsHint>Lendo as medidas…</SettingsHint>}
      {view && !view.supported && <SettingsHint>O Beth Studio Router não existe neste sistema.</SettingsHint>}
      {view?.supported && (
        <SpendHost conn={conn} providers={providers}>
          <ClaudeStudioStats conn={conn} view={view} providers={providers} onPick={(m, p) => void onPick(m, p)} onOpenModels={onOpenModels} />
        </SpendHost>
      )}
    </div>
  );
}

/** Onde não há janela própria (Mac, navegador), ou se ela não abrir: caixa solta dentro do Studio. */
export function RouterStatsDialog({ onClose, ...page }: { conn: Connection; onMessage: (m: string) => void; onOpenModels: () => void; onClose: () => void }) {
  return (
    <FloatingDialog title="Estatísticas do Router" icon={<BarChart3 size={15} className="shrink-0 text-accent-text" />} className="bt-rst-dialog" onClose={onClose}>
      <RouterStatsPage {...page} />
    </FloatingDialog>
  );
}

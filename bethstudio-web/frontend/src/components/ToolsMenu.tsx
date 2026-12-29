import { useEffect, useRef, useState } from "react";
import { BarChart3, FastForward, MessagesSquare, Network, Search } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { menuFocusStep } from "@/lib/limitStopped";
import { fetchOverview, pauseSign } from "@/lib/ponteMensagens";
import { GlassMenu, MenuItem } from "./GlassMenu";

/** Menu "Ferramentas" da lateral (ao lado de Configurações). Setas, Enter e Esc funcionam. */
export function ToolsMenu({ x, y, conn, onLimit, onBridge, onGroups, onSearchSessions, onRouterStats, onClose }: { x: number; y: number; conn: Connection; onLimit: () => void; onBridge: () => void; onGroups?: () => void; onSearchSessions?: () => void; onRouterStats?: () => void; onClose: (byKey: boolean) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const esc = useRef(false);
  const items = () => Array.from(box.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? []);
  useEffect(() => items()[0]?.focus(), []);
  const [paused, setPaused] = useState(""); // a ponte (ou um agente dela) está pausada
  useEffect(() => {
    fetchOverview(conn)
      .then((v) => setPaused(pauseSign(v)))
      .catch(() => undefined);
  }, [conn]);
  return (
    <GlassMenu x={x} y={y} onClose={() => onClose(esc.current)}>
      <div
        ref={box}
        role="group"
        aria-label="Ferramentas"
        onKeyDown={(e) => {
          if (e.key === "Escape") esc.current = true; // o GlassMenu fecha; o foco volta ao botão
          const list = items();
          const to = menuFocusStep(e.key, list.indexOf(document.activeElement as HTMLButtonElement), list.length);
          if (to === null) return;
          e.preventDefault();
          list[to].focus();
        }}
      >
        <MenuItem
          icon={<FastForward size={14} />}
          symbol="forward"
          label="Continuar agentes parados pelo limite"
          onClick={() => {
            onClose(false);
            onLimit();
          }}
        />
        <MenuItem
          icon={<MessagesSquare size={14} />}
          symbol="bubble.left.and.bubble.right"
          label={paused ? `Mensagens da ponte (${paused})` : "Mensagens da ponte"}
          onClick={() => {
            onClose(false);
            onBridge();
          }}
        />
        {onGroups && (
          <MenuItem
            icon={<Network size={14} />}
            symbol="layout-grid"
            label="Grupos de agentes"
            onClick={() => {
              onClose(false);
              onGroups();
            }}
          />
        )}
        {onSearchSessions && (
          <MenuItem
            icon={<Search size={14} />}
            symbol="magnifyingglass"
            label="Buscar nas sessões"
            onClick={() => {
              onClose(false);
              onSearchSessions();
            }}
          />
        )}
        {onRouterStats && (
          <MenuItem
            icon={<BarChart3 size={14} />}
            symbol="chart.bar"
            label="Estatísticas do Router"
            onClick={() => {
              onClose(false);
              onRouterStats();
            }}
          />
        )}
      </div>
    </GlassMenu>
  );
}

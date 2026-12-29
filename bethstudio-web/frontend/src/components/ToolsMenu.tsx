import { useEffect, useRef } from "react";
import { FastForward, Search } from "lucide-react";
import { menuFocusStep } from "@/lib/limitStopped";
import { GlassMenu, MenuItem } from "./GlassMenu";

/** Menu "Ferramentas" da lateral (ao lado de Configurações). Setas, Enter e Esc funcionam. */
export function ToolsMenu({
  x,
  y,
  onLimit,
  onSearchSessions,
  onClose,
}: {
  x: number;
  y: number;
  onLimit: () => void;
  onSearchSessions?: () => void;
  onClose: (byKey: boolean) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const esc = useRef(false);
  const items = () => Array.from(box.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? []);
  useEffect(() => items()[0]?.focus(), []);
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
      </div>
    </GlassMenu>
  );
}

import type { ReactNode } from "react";
import { cn } from "@/lib/utils";
import { SettingsPanel } from "./SettingsUI";

/**
 * Cartão de estado no topo de uma página de Configurações: o estado em uma
 * frase e a ação principal pronta ao lado ("Ponte ligada — 5 agentes ·
 * [Desligar]"). children: o que vem abaixo da frase (lista curta).
 */
export function StatusCard(p: {
  tone: "ok" | "warn" | "off";
  title: ReactNode;
  detail?: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <SettingsPanel className="space-y-2">
      <div className="flex flex-wrap items-center gap-3">
        <span
          aria-hidden
          className={cn("h-2.5 w-2.5 shrink-0 rounded-full", p.tone === "ok" ? "bg-status-ok" : p.tone === "warn" ? "bg-status-warn" : "bg-text-3")}
        />
        <div className="min-w-0 flex-1">
          <div className="text-[14px] font-semibold text-text-1">{p.title}</div>
          {p.detail && <div className="text-[12px] text-text-2">{p.detail}</div>}
        </div>
        {p.action}
      </div>
      {p.children}
    </SettingsPanel>
  );
}

/** "Avançado": o que quase ninguém precisa, recolhido. */
export function AdvancedBox({ children, label = "Avançado" }: { children: ReactNode; label?: string }) {
  return (
    <details className="group rounded-md border border-border">
      <summary className="cursor-pointer select-none px-3 py-2 text-[13px] font-semibold text-text-1">{label}</summary>
      <div className="space-y-5 border-t border-border px-3 py-3">{children}</div>
    </details>
  );
}

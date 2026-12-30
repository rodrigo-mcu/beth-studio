import { useState } from "react";
import { X } from "lucide-react";
import type { LostAgent } from "@/lib/agentGroups";
import { SettingsBtn } from "./settings/SettingsUI";

const seen = new Set<string>(); // avisos já fechados, enquanto a página está aberta

/** Agentes novos que não entraram no grupo, com o motivo; some ao fechar. */
export function LostAgents({ list, onGoToPane }: { list?: LostAgent[]; onGoToPane: (pane: number) => void }) {
  const [, redraw] = useState(0);
  return (
    <>
      {list
        ?.filter((x) => !seen.has(x.id))
        .map((x) => (
          <div key={x.id} role="alert" className="flex flex-wrap items-center gap-2 rounded-lg bg-status-err/15 px-2.5 py-2 text-[12px] text-text-1">
            <span className="min-w-0 flex-1 basis-40 break-words">{x.text}</span>
            {x.pane >= 0 && <SettingsBtn onClick={() => onGoToPane(x.pane)}>Ver terminal</SettingsBtn>}
            <button
              type="button"
              className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
              title="Fechar o aviso"
              aria-label="Fechar o aviso"
              onClick={() => {
                seen.add(x.id);
                redraw((n) => n + 1);
              }}
            >
              <X size={13} />
            </button>
          </div>
        ))}
    </>
  );
}

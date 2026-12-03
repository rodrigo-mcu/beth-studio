import { PauseCircle } from "lucide-react";
import { SettingsBtn, SettingsHint, SettingsPanel } from "./settings/SettingsUI";

// Configurações > Retomar sessões > Avançado: o mesmo "Reiniciar com pausa combinada" da bandeja (pausa.go).
// Fica fechado por padrão: reiniciar o host é raro e pesado (pedido do Rodrigo, 2026-12-03).
export function PausaSection({ onOpen }: { onOpen: () => void }) {
  return (
    <details className="space-y-2">
      <summary className="cursor-pointer select-none">
        <span className="bt-settings-label inline">Avançado</span>
      </summary>
      <SettingsPanel className="mt-2 space-y-2">
        <SettingsHint>
          <b>Reiniciar com pausa combinada.</b> Reinicia o host (aplicando uma atualização pendente) sem perder o trabalho dos agentes: o
          Studio pede pela ponte a cada agente que está rodando que pare num ponto seguro e grave onde parou, confere a receita dos terminais
          e as conversas, reinicia só quando você confirmar e depois retoma as sessões.
        </SettingsHint>
        <SettingsBtn onClick={onOpen}>
          <PauseCircle size={12} className="mr-1 inline" />
          Reiniciar com pausa combinada…
        </SettingsBtn>
      </SettingsPanel>
    </details>
  );
}

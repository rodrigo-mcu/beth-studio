import { PauseCircle } from "lucide-react";
import { SettingsBtn, SettingsHint, SettingsPanel, SettingsSectionLabel } from "./settings/SettingsUI";

// Configurações > Retomar sessões: o mesmo "Reiniciar com pausa combinada" da bandeja (pausa.go).
export function PausaSection({ onOpen }: { onOpen: () => void }) {
  return (
    <div className="space-y-2">
      <SettingsSectionLabel>Reiniciar com pausa combinada</SettingsSectionLabel>
      <SettingsPanel className="space-y-2">
        <SettingsHint>
          Reinicia o host (aplicando uma atualização pendente) sem perder o trabalho dos agentes: o Studio pede pela ponte a cada agente que
          está rodando que pare num ponto seguro e grave onde parou, confere a receita dos terminais e as conversas, reinicia só quando você
          confirmar e depois retoma as sessões.
        </SettingsHint>
        <SettingsBtn tone="accent" onClick={onOpen}>
          <PauseCircle size={12} className="mr-1 inline" />
          Reiniciar com pausa combinada…
        </SettingsBtn>
      </SettingsPanel>
    </div>
  );
}

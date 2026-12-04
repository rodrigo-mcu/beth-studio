import { useState } from "react";
import { diffCommentsEnabled, setDiffCommentsEnabled } from "@/lib/diffCommentsStore";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Retomar sessões > Comentar mudanças e enviar ao agente. Desligada por padrão.
export function DiffCommentsSection({ onMessage }: { onMessage: (m: string) => void }) {
  const [on, setOn] = useState(diffCommentsEnabled);
  const set = (next: boolean) => {
    setDiffCommentsEnabled(next);
    setOn(next);
    onMessage(next ? "Comentários nas mudanças ligados" : "Comentários nas mudanças desligados");
  };
  return (
    <>
      <SettingsSectionLabel>Comentar mudanças e enviar ao agente</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Comentar mudanças e enviar ao agente"
          hint="No diff da pasta da guia (Mudanças), comente linhas ou faixas e mande todos os comentários ao agente de uma vez."
        >
          <SettingsSwitch on={on} onChange={set} label="Comentar mudanças e enviar ao agente" />
        </SettingsRow>
      </SettingsGroup>
      <SettingsHint>
        Com a opção ligada, clique no número de uma linha do diff (Shift para uma faixa) e escreva o comentário; ele aparece sob a linha e pode ser editado ou
        apagado. Na barra do painel, Enviar ao agente monta um prompt só com arquivo:linhas, o trecho citado e o comentário. Os comentários ficam guardados neste
        computador (por pasta e arquivo) e, se o diff mudar, são achados de novo pelo conteúdo; o que não existe mais fica marcado como desatualizado. Os textos
        nunca vão para os logs.
      </SettingsHint>
    </>
  );
}

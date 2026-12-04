import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import type { QueueView } from "@/lib/msgQueue";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Retomar sessões > Fila de mensagens ao agente (msg_queue.go). Desligada por padrão.
export function MsgQueueSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [on, setOn] = useState<boolean | null>(null);

  useEffect(() => {
    conn
      .api<QueueView>("/api/msgqueue")
      .then((v) => setOn(v.enabled))
      .catch(() => setOn(null));
  }, [conn]);

  const set = (next: boolean) =>
    conn
      .api<QueueView>("/api/msgqueue/enabled", { enabled: next })
      .then((v) => {
        setOn(v.enabled);
        onMessage(v.enabled ? "Fila de mensagens ligada" : "Fila de mensagens desligada");
      })
      .catch((e: Error) => onMessage(e.message));

  return (
    <>
      <SettingsSectionLabel>Fila de mensagens ao agente</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Fila de mensagens ao agente"
          hint="Com o agente (Claude, Codex, Grok…) ocupado, escreva a próxima mensagem numa fila em vez de interromper: uma faixa aparece embaixo do terminal do agente."
        >
          <SettingsSwitch on={!!on} disabled={on === null} onChange={(v) => void set(v)} label="Fila de mensagens ao agente" />
        </SettingsRow>
      </SettingsGroup>
      <SettingsHint>
        Alt+Enter no terminal leva o cursor para a caixa da fila (Enter adiciona, Shift+Enter quebra a linha, Alt+Enter ou Esc volta ao terminal). O Studio manda a
        próxima mensagem sozinho quando o agente fica pronto: uma por vez, e nunca enquanto ele espera uma permissão sua nem num estado que o Studio não
        reconhece. Na faixa você edita, apaga, reordena, pausa a fila ou usa Enviar agora. A fila fica guardada no PC e volta depois de reiniciar o
        Studio. O Studio precisa estar aberto (ou na bandeja com a janela carregada) para a fila andar.
      </SettingsHint>
    </>
  );
}

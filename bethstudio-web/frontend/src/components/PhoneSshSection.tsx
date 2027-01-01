import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

interface PhoneSsh {
  ligado: boolean;
  /** quantos iriam para o celular */
  servidores: number;
  erro?: string;
}

/** Configurações → Celular → Servidores SSH no app (phone_ssh.go). Ligada por padrão; aberta, para a pessoa ver o que sai do PC. */
export function PhoneSshSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [st, setSt] = useState<PhoneSsh | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let alive = true;
    conn
      .api<PhoneSsh>("/api/phone/ssh")
      .then((r) => alive && setSt(r))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [conn]);

  const change = async (ligado: boolean) => {
    setBusy(true);
    try {
      setSt(await conn.api<PhoneSsh>("/api/phone/ssh", { ligado }));
      onMessage(ligado ? "O app pode ver os servidores SSH deste PC" : "O app não recebe mais os servidores SSH");
    } catch (e) {
      onMessage((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  if (!st) return null;
  const count = st.servidores === 1 ? "1 servidor salvo." : `${st.servidores} servidores salvos.`;
  return (
    <div>
      <SettingsSectionLabel>Servidores SSH no app</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow label="Mostrar no celular os servidores salvos neste PC" hint={st.erro ?? count}>
          <SettingsSwitch on={st.ligado} disabled={busy} onChange={(on) => void change(on)} label="Mostrar no celular os servidores SSH salvos neste PC" />
        </SettingsRow>
      </SettingsGroup>
      <SettingsHint className="mt-2">
        Vão nome, endereço, porta, usuário, grupo, cor e a impressão digital do servidor, só para celulares conectados. Senhas, chaves, notas e pastas
        ficam neste PC. Ao desligar, o app apaga a lista na próxima vez que falar com o PC.
      </SettingsHint>
    </div>
  );
}

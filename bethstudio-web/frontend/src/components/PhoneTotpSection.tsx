import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

type Setup = { totp_ready?: boolean; totp_on?: boolean };
type TotpStart = { secret?: string; qr?: string };

/**
 * Configurações → Celular: código do autenticador no login com senha. Usa o
 * mesmo autenticador do Studio remoto (um cadastro só para os dois). Aparelho já
 * pareado e o link de pareamento do PC não pedem código.
 */
export function PhoneTotpSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [st, setSt] = useState<Setup | null>(null);
  const [setup, setSetup] = useState<{ secret: string; qr: string } | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);

  const load = () =>
    void conn
      .api<Setup>("/api/phone/setup")
      .then(setSt)
      .catch(() => undefined);
  useEffect(load, [conn]);

  const call = async <T,>(path: string, body: unknown, ok?: string): Promise<T | null> => {
    setBusy(true);
    try {
      const r = await conn.api<T>(path, body);
      if (ok) onMessage(ok);
      return r;
    } catch (e) {
      onMessage((e as Error).message);
      return null;
    } finally {
      setBusy(false);
    }
  };

  const start = async () => {
    const r = await call<TotpStart>("/api/remote/totp", { action: "start" });
    if (r?.secret && r.qr) {
      setSetup({ secret: r.secret, qr: r.qr });
      setCode("");
    }
  };
  const confirm = async () => {
    const r = await call<unknown>("/api/remote/totp", { action: "confirm", code: code.trim() }, "Autenticador cadastrado");
    if (r) {
      setSetup(null);
      setCode("");
      load();
    }
  };

  if (!st) return null;
  const ready = !!st.totp_ready;
  return (
    <div>
      <SettingsSectionLabel>Código do autenticador no celular</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        Ao entrar com a senha num aparelho novo, o celular pede também o código de 6 dígitos do app autenticador (Google Authenticator, Microsoft
        Authenticator, 1Password, Aegis…). Aparelhos já pareados continuam entrando direto até você revogar, e o link de pareamento que sai deste PC
        não pede código. É o mesmo autenticador do Studio remoto.
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow label="Pedir o código" hint={ready ? undefined : "Cadastre o autenticador abaixo para poder ligar."}>
          <SettingsSwitch
            on={!!st.totp_on}
            disabled={busy || (!ready && !st.totp_on)}
            onChange={(on) =>
              void call<Setup>("/api/phone/totp", { on }, on ? "O celular passa a pedir o código" : "O celular não pede mais o código").then(
                (r) => r && setSt(r),
              )
            }
            label="Pedir o código do autenticador no celular"
          />
        </SettingsRow>
      </SettingsGroup>
      {!ready && !setup && (
        <div className="mt-2">
          <SettingsBtn disabled={busy} onClick={() => void start()}>
            Cadastrar o autenticador
          </SettingsBtn>
        </div>
      )}
      {setup && (
        <SettingsPanel className="mt-2 flex flex-wrap items-start gap-4">
          <img src={setup.qr} alt="QR do autenticador" width={180} height={180} className="rounded bg-white p-1" />
          <div className="min-w-0 flex-1">
            <p className="text-[13px] text-text-2">Leia o QR com o app autenticador. Sem câmera, digite a chave:</p>
            <p className="mt-1 break-all font-mono text-[13px] text-text-1">{setup.secret.replace(/(.{4})/g, "$1 ").trim()}</p>
            <label className="mt-3 block text-[12px] text-text-3" htmlFor="phone-totp-code">
              Código que o app mostra agora
            </label>
            <div className="mt-1 flex gap-2">
              <input
                id="phone-totp-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={7}
                value={code}
                className="w-28 bt-field bg-bg-term px-2.5 py-1.5 font-mono text-[14px] text-text-1 outline-none"
                onChange={(e) => setCode(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && code.trim().length >= 6 && void confirm()}
              />
              <SettingsBtn tone="accent" disabled={busy || code.trim().length < 6} onClick={() => void confirm()}>
                Confirmar
              </SettingsBtn>
              <SettingsBtn onClick={() => setSetup(null)}>Cancelar</SettingsBtn>
            </div>
          </div>
        </SettingsPanel>
      )}
    </div>
  );
}

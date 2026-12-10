import { useCallback, useEffect, useRef, useState } from "react";
import type { Connection } from "@/lib/connection";
import {
  accessStatusLine,
  agoLabel,
  connectMode,
  countdownLabel,
  deviceTitle,
  isAppPairing,
  pairingState,
  shouldAutoPair,
  type DevicesView,
  type Pairing,
  type PhoneAccess,
  type PhoneDevice,
} from "@/lib/phoneDevices";
import {
  SettingsBtn,
  SettingsGroup,
  SettingsHint,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
} from "./settings/SettingsUI";

/**
 * Configurações → Celular, topo da página: o quadro "Conectar celular" (um QR
 * só, https://<domínio>/#pair=<token>, que serve ao app e à câmera do iPhone;
 * gerado sozinho ao abrir a página quando o acesso está pronto) e a lista de
 * aparelhos (renomear, revogar, revogar todos). Sem acesso configurado, mostra
 * o passo a passo e o botão que abre a "Configuração do acesso" (onSetup).
 * O Studio remoto não vê isto.
 */
export function PhoneDevicesSection({
  conn,
  onMessage,
  onSetup,
}: {
  conn: Connection;
  onMessage: (m: string) => void;
  onSetup?: () => void;
}) {
  const [view, setView] = useState<DevicesView | null>(null);
  const [access, setAccess] = useState<PhoneAccess | null>(null);
  const [missing, setMissing] = useState(false); // Studio antigo, sem esta API
  const [pairing, setPairing] = useState<Pairing | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<{ id: string; name: string } | null>(null);
  const [confirmAll, setConfirmAll] = useState(false);
  const autoDone = useRef(false); // o QR automático sai uma vez por abertura da página

  const load = useCallback(() => {
    void conn
      .api<DevicesView>("/api/phone/devices")
      .then((v) => {
        // Studio antigo: a rota não existe (404, ou a página no lugar do JSON)
        if (!Array.isArray(v?.devices)) {
          setMissing(true);
          return;
        }
        setView(v);
        setMissing(false);
      })
      .catch((e: Error & { status?: number }) => {
        if (e.status === 404) setMissing(true);
      });
    void conn
      .api<PhoneAccess>("/api/phone/setup")
      .then(setAccess)
      .catch(() => undefined);
  }, [conn]);

  useEffect(() => {
    load();
    const t = window.setInterval(() => {
      setNow(Date.now());
      load();
    }, 2000);
    return () => window.clearInterval(t);
  }, [load]);

  async function post(path: string, body: unknown = {}) {
    setBusy(true);
    try {
      const v = await conn.api<DevicesView>(path, body);
      setView(v);
      return true;
    } catch (e) {
      onMessage((e as Error).message);
      return false;
    } finally {
      setBusy(false);
    }
  }

  // app=false: o link https universal (o QR da página). app=true: bethstudio://pair,
  // que a câmera do iPhone abre direto no app (opção discreta abaixo do QR).
  const generate = useCallback(
    async (app = false) => {
      setBusy(true);
      try {
        const p = await conn.api<Pairing>("/api/phone/devices/pairing", app ? { app: true } : {});
        setPairing(p);
        // o token novo está pendente; sem isto o quadro mostraria "Conectado" até a próxima leitura
        setView((v) => (v ? { ...v, pending: Math.max(1, v.pending) } : v));
        setNow(Date.now());
        load();
      } catch (e) {
        onMessage((e as Error).message);
      } finally {
        setBusy(false);
      }
    },
    [conn, load, onMessage],
  );

  const configured = view?.configured ?? false;
  useEffect(() => {
    if (!shouldAutoPair({ configured, hasPairing: pairing !== null, autoDone: autoDone.current, busy })) return;
    autoDone.current = true;
    void generate();
  }, [configured, pairing, busy, generate]);

  async function copyLink() {
    if (!pairing) return;
    try {
      await navigator.clipboard.writeText(pairing.link);
      onMessage("Link copiado. Vale uma vez, por poucos minutos.");
    } catch {
      onMessage("Não deu para copiar. Selecione o link e copie.");
    }
  }

  if (missing) return null;
  const pending = view?.pending ?? 0;
  const state = pairingState(pairing, pending, now);
  const left = pairing ? countdownLabel(pairing.expires_at, now) : null;
  const devices: PhoneDevice[] = view?.devices ?? [];
  const forApp = isAppPairing(pairing);
  const mode = connectMode(view);
  const status = accessStatusLine(access);

  return (
    <div className="space-y-6">
      <div aria-label="Conectar celular">
        <SettingsSectionLabel>Conectar celular</SettingsSectionLabel>
        {mode === "steps" && (
          <SettingsPanel className="max-w-xl space-y-3">
            <ol className="list-decimal space-y-1 pl-5 text-[13px] text-text-1">
              <li>Escolha como o celular chega a este PC: pela Cloudflare (grátis, sem servidor) ou por um servidor seu.</li>
              <li>Crie a senha do celular (no mesmo lugar).</li>
              <li>Volte aqui e escaneie o QR code.</li>
            </ol>
            {onSetup && (
              <SettingsBtn tone="accent" onClick={onSetup}>
                Configurar o acesso
              </SettingsBtn>
            )}
          </SettingsPanel>
        )}
        {mode === "qr" && (
          <SettingsPanel className="flex max-w-xl flex-wrap items-start gap-4">
            {pairing && state === "waiting" ? (
              <img
                src={pairing.qr}
                alt={forApp ? "QR code que abre o app Beth Studio" : "QR code para conectar o celular"}
                width={200}
                height={200}
                className="rounded bg-white p-2"
              />
            ) : (
              <div className="flex h-[200px] w-[200px] items-center justify-center rounded border border-border text-center text-[13px] text-text-3">
                {state === "used" ? "Conectado" : state === "expired" ? "QR code vencido" : busy ? "Gerando…" : "Sem QR code"}
              </div>
            )}
            <div className="min-w-0 flex-1 space-y-2 text-[13px] text-text-2">
              {status && <p className="text-text-1">{status}</p>}
              {state === "waiting" && (
                <>
                  <p>No app Beth Studio toque em Escanear QR code, ou aponte a câmera do iPhone.</p>
                  <p>Vence em {left}. Só vale uma vez.</p>
                </>
              )}
              {state === "used" && <p className="text-status-ok">Celular conectado. Ele aparece na lista abaixo.</p>}
              {state === "expired" && <p>O QR code venceu.</p>}
              <div className="flex flex-wrap gap-2">
                <SettingsBtn tone={state === "waiting" ? undefined : "accent"} disabled={busy} onClick={() => void generate()}>
                  {state === "used" ? "Conectar outro" : state === "idle" ? "Gerar QR code" : "Gerar outro"}
                </SettingsBtn>
                {pairing && state === "waiting" && !forApp && <SettingsBtn onClick={() => void copyLink()}>Copiar link</SettingsBtn>}
              </div>
              {pairing && state === "waiting" && (
                <details className="text-[12px] text-text-3">
                  <summary className="cursor-pointer select-none">Mais opções</summary>
                  <div className="mt-2 space-y-2">
                    <input
                      readOnly
                      value={pairing.link}
                      aria-label="Link para conectar o celular"
                      className="w-full bt-field bg-bg-term px-2 py-1.5 font-mono text-[12px] text-text-1"
                      onFocus={(e) => e.currentTarget.select()}
                    />
                    <div className="flex flex-wrap gap-2">
                      {!forApp && (
                        <SettingsBtn disabled={busy} onClick={() => void generate(true)}>
                          QR que abre direto o app
                        </SettingsBtn>
                      )}
                      {forApp && (
                        <SettingsBtn disabled={busy} onClick={() => void generate()}>
                          Voltar ao QR comum
                        </SettingsBtn>
                      )}
                      <SettingsBtn
                        onClick={() => void post("/api/phone/devices/pairing/cancel").then((ok) => ok && setPairing(null))}
                      >
                        Cancelar este QR
                      </SettingsBtn>
                    </div>
                  </div>
                </details>
              )}
            </div>
          </SettingsPanel>
        )}
      </div>

      <div aria-label="Aparelhos conectados">
        <SettingsSectionLabel>Aparelhos conectados</SettingsSectionLabel>
        {devices.length === 0 ? (
          <SettingsHint>Nenhum celular conectado ainda.</SettingsHint>
        ) : (
          <SettingsGroup>
            {devices.map((d) => (
              <SettingsRow
                key={d.id}
                label={
                  editing?.id === d.id ? (
                    <span className="flex gap-2">
                      <input
                        autoFocus
                        value={editing.name}
                        maxLength={40}
                        aria-label="Nome do aparelho"
                        className="w-48 bt-field bg-bg-term px-2 py-1 text-[13px] text-text-1"
                        onChange={(e) => setEditing({ id: d.id, name: e.target.value })}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            e.preventDefault();
                            void post("/api/phone/devices/rename", { id: d.id, name: editing.name }).then((ok) => ok && setEditing(null));
                          }
                        }}
                      />
                      <SettingsBtn
                        tone="accent"
                        onClick={() => void post("/api/phone/devices/rename", { id: d.id, name: editing.name }).then((ok) => ok && setEditing(null))}
                      >
                        Salvar
                      </SettingsBtn>
                      <SettingsBtn onClick={() => setEditing(null)}>Cancelar</SettingsBtn>
                    </span>
                  ) : (
                    deviceTitle(d)
                  )
                }
                hint={
                  <>
                    Conectado em {new Date(d.created).toLocaleDateString("pt-BR")} · último uso {agoLabel(d.last_used, now)}
                    {d.last_ip ? ` · IP ${d.last_ip}` : ""}
                  </>
                }
              >
                {editing?.id !== d.id && (
                  <>
                    <SettingsBtn onClick={() => setEditing({ id: d.id, name: deviceTitle(d) })}>Renomear</SettingsBtn>
                    <SettingsBtn
                      tone="danger"
                      onClick={() => void post("/api/phone/devices/revoke", { id: d.id }).then((ok) => ok && onMessage(`${deviceTitle(d)} desconectado`))}
                    >
                      Revogar
                    </SettingsBtn>
                  </>
                )}
              </SettingsRow>
            ))}
          </SettingsGroup>
        )}
        {devices.length > 0 &&
          (confirmAll ? (
            <p className="mt-2 text-[13px] text-text-1">
              Desconectar todos os celulares agora?{" "}
              <SettingsBtn
                tone="danger"
                onClick={() => void post("/api/phone/devices/revoke-all").then((ok) => ok && setConfirmAll(false))}
              >
                Sim, revogar todos
              </SettingsBtn>{" "}
              <SettingsBtn onClick={() => setConfirmAll(false)}>Não</SettingsBtn>
            </p>
          ) : (
            <div className="mt-2">
              <SettingsBtn tone="danger" onClick={() => setConfirmAll(true)}>
                Revogar todos
              </SettingsBtn>
            </div>
          ))}
        <SettingsHint className="mt-2">Trocar a senha do celular não desconecta os aparelhos já conectados. Use Revogar.</SettingsHint>
      </div>
    </div>
  );
}

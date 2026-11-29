import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { openExternal } from "@/lib/links";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

export type PhoneCF = {
  busy: boolean;
  step: string;
  error: string;
  ready: boolean;
  notes: string[];
  active: boolean;
  created: boolean;
  host: string;
  api_token_saved: boolean;
  done?: string[];
};

type PhoneSetupLink = { configured: boolean; link: "off" | "connecting" | "up" | "down"; detail: string; mode?: string };

const TOKEN_URL = "https://dash.cloudflare.com/profile/api-tokens";

/**
 * Configurações → Celular: o celular pelo túnel da Cloudflare, sem VPS. O
 * dono digita o token de API e o endereço; o Studio cria o túnel e o DNS,
 * baixa o cloudflared oficial e o mantém ligado.
 */
export function PhoneCloudflareSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [cf, setCf] = useState<PhoneCF | null>(null);
  const [link, setLink] = useState<PhoneSetupLink | null>(null);
  const [token, setToken] = useState("");
  const [host, setHost] = useState("");
  const [password, setPassword] = useState("");
  const [keep, setKeep] = useState(true);
  const [sending, setSending] = useState(false);
  const [done, setDone] = useState<string[]>([]);

  useEffect(() => {
    let stop = false;
    const load = () => {
      void Promise.all([conn.api<PhoneCF>("/api/phone/cloudflare"), conn.api<PhoneSetupLink>("/api/phone/setup")])
        .then(([c, s]) => {
          if (stop) return;
          setCf(c);
          setLink(s);
          setHost((h) => h || c.host || "");
        })
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, 1500);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn]);

  async function post(body: Record<string, unknown>) {
    setSending(true);
    try {
      const r = await conn.api<PhoneCF>("/api/phone/cloudflare", body);
      setCf(r);
      return r;
    } catch (e) {
      onMessage((e as Error).message);
      return null;
    } finally {
      setSending(false);
    }
  }

  async function configure() {
    const r = await post({ action: "configure", token: token.trim(), host: host.trim(), password, keep_token: keep });
    if (r) {
      setToken("");
      setPassword("");
      setDone([]);
    }
  }

  async function remove() {
    const r = await post({ action: "remove", token: token.trim() });
    if (r) {
      setDone(r.done ?? []);
      setToken("");
      onMessage("Túnel da Cloudflare removido");
    }
  }

  const active = !!cf?.active;
  const up = active && link?.link === "up";
  const busy = !!cf?.busy;
  const needsToken = !cf?.api_token_saved;
  const status = busy
    ? cf?.step || "Configurando…"
    : !active
      ? "Desligado"
      : up
        ? "Conectado"
        : link?.link === "connecting"
          ? "Conectando…"
          : "Desconectado";

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Celular pela Cloudflare (sem servidor)</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          Grátis e sem VPS. Você digita um token de API da Cloudflare e o endereço que quer usar; o Beth Studio cria o túnel e o DNS, baixa o programa oficial
          da Cloudflare (cloudflared) e o mantém ligado junto com o Studio. Ele só liga deste PC para fora: não abre porta no roteador nem cria VPN. O domínio
          precisa estar com o DNS na Cloudflare.
        </SettingsHint>
        <SettingsGroup>
          <SettingsRow
            label={status}
            hint={
              <>
                {active && cf?.host && <>No celular, abra https://{cf.host}</>}
                {!busy && active && !up && link?.detail && <span className="block">{link.detail}</span>}
                {!busy && cf?.error && <span className="block text-status-err">{cf.error}</span>}
              </>
            }
          >
            <span
              className={`h-2 w-2 shrink-0 rounded-full ${up ? "bg-status-ok" : busy || link?.link === "connecting" ? "animate-pulse bg-status-busy" : active ? "bg-status-err" : "bg-text-3"}`}
            />
          </SettingsRow>
        </SettingsGroup>
        {!!cf?.notes?.length && (
          <SettingsHint className="mt-2">
            {cf.notes.map((n) => (
              <span key={n} className="block">
                {n}
              </span>
            ))}
          </SettingsHint>
        )}
        {done.length > 0 && (
          <SettingsHint className="mt-2">
            {done.map((n) => (
              <span key={n} className="block">
                {n}
              </span>
            ))}
          </SettingsHint>
        )}
      </div>
      <SettingsPanel className="space-y-3">
        <label className="block text-[12px] text-text-3" htmlFor="cf-host">
          Endereço do celular
        </label>
        <input
          id="cf-host"
          value={host}
          spellCheck={false}
          placeholder="celular.seudominio.com.br"
          className="w-full max-w-xl bt-field bg-bg-term px-2.5 py-2 font-mono text-[13px] text-text-1 outline-none"
          onChange={(e) => setHost(e.target.value)}
        />
        <label className="block text-[12px] text-text-3" htmlFor="cf-token">
          Token de API da Cloudflare{!needsToken && " (guardado; deixe em branco para usar o mesmo)"}
        </label>
        <input
          id="cf-token"
          type="password"
          value={token}
          autoComplete="off"
          className="w-full max-w-xl bt-field bg-bg-term px-2.5 py-2 font-mono text-[13px] text-text-1 outline-none"
          onChange={(e) => setToken(e.target.value)}
        />
        <SettingsHint>
          Crie em{" "}
          <button type="button" className="text-accent underline" onClick={() => void openExternal(conn, TOKEN_URL)}>
            dash.cloudflare.com/profile/api-tokens
          </button>{" "}
          → Create Token → Custom token, com: Account › Cloudflare Tunnel › Edit; Zone › DNS › Edit; Zone › Zone › Read.
        </SettingsHint>
        <label className="block text-[12px] text-text-3" htmlFor="cf-password">
          Senha do celular{link?.configured || cf?.active ? " (em branco mantém a atual)" : " (mínimo de 8 caracteres)"}
        </label>
        <input
          id="cf-password"
          type="password"
          value={password}
          autoComplete="new-password"
          className="w-full max-w-xl bt-field bg-bg-term px-2.5 py-2 text-[14px] text-text-1 outline-none"
          onChange={(e) => setPassword(e.target.value)}
        />
        <SettingsRow label="Guardar o token de API neste PC" hint="Cifrado no Windows. Serve para remover o túnel ou mudar o endereço sem digitar de novo.">
          <SettingsSwitch on={keep} onChange={setKeep} label="Guardar o token de API" />
        </SettingsRow>
        <div className="flex flex-wrap gap-2">
          {busy ? (
            <SettingsBtn onClick={() => void post({ action: "cancel" })}>Cancelar</SettingsBtn>
          ) : (
            <SettingsBtn tone="accent" disabled={sending || !host.trim() || (needsToken && !token.trim())} onClick={() => void configure()}>
              {active ? "Configurar de novo" : "Configurar"}
            </SettingsBtn>
          )}
          {(active || cf?.created) && !busy && (
            <SettingsBtn tone="danger" disabled={sending || (needsToken && !token.trim())} onClick={() => void remove()}>
              Remover
            </SettingsBtn>
          )}
        </div>
      </SettingsPanel>
    </div>
  );
}

import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel } from "./settings/SettingsUI";

type PhoneSetup = {
  domain: string;
  configured: boolean;
  link: "off" | "connecting" | "up" | "down";
  detail: string;
  mode?: "proxy" | "cloudflare";
};

function applySetup(s: PhoneSetup, set: { domain: (v: string) => void; configured: (v: boolean) => void; link: (v: PhoneSetup["link"]) => void; detail: (v: string) => void }) {
  set.domain(s.domain || "");
  set.configured(!!s.configured);
  set.link(s.link || "off");
  set.detail(s.detail || "");
}

/** Configurações → Celular: código do bethstudio-proxy e senha do celular. */
export function PhoneRemoteSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [domain, setDomain] = useState("");
  const [configured, setConfigured] = useState(false);
  const [link, setLink] = useState<PhoneSetup["link"]>("off");
  const [detail, setDetail] = useState("");
  const [busy, setBusy] = useState(false);
  const [mode, setMode] = useState<PhoneSetup["mode"]>("proxy");

  useEffect(() => {
    let stop = false;
    const load = () => {
      void conn
        .api<PhoneSetup>("/api/phone/setup")
        .then((s) => {
          if (stop) return;
          setMode(s.mode ?? "proxy");
          applySetup(s, { domain: setDomain, configured: setConfigured, link: setLink, detail: setDetail });
        })
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, 2000);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn]);

  async function save() {
    setBusy(true);
    try {
      const s = await conn.api<PhoneSetup>("/api/phone/setup", {
        code: code.trim(),
        password,
      });
      applySetup(s, { domain: setDomain, configured: setConfigured, link: setLink, detail: setDetail });
      setPassword("");
      setCode("");
      onMessage(s.configured ? `Salvo. Conectando em ${s.domain}` : "Senha do celular salva");
    } catch (e) {
      onMessage((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const up = link === "up";
  const busyLink = link === "connecting";
  const statusText = mode === "cloudflare"
    ? "Fora de uso: o celular está indo pela Cloudflare. Salvar a linha abaixo volta a usar o servidor."
    : !configured
    ? "Cole a linha do servidor"
    : up
      ? "Conectado"
      : busyLink
        ? "Conectando…"
        : detail
          ? `Desconectado. ${detail}`
          : "Desconectado";

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Celular pelo seu servidor (VPS)</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          No servidor, copie a linha que começa com bethstudio://link e cole abaixo. A senha é a que você digita no celular. Mínimo de 8 caracteres. Deixe a senha em
          branco para manter a atual.
        </SettingsHint>
        <SettingsGroup>
          <SettingsRow
            label={statusText}
            hint={
              <>
                {mode !== "cloudflare" && configured && domain && <>No celular, abra https://{domain}</>}
                {mode !== "cloudflare" && configured && link === "down" && <span className="block">O computador tenta de novo sozinho.</span>}
              </>
            }
          >
            <span
              className={`h-2 w-2 shrink-0 rounded-full ${mode === "cloudflare" ? "bg-text-3" : up ? "bg-status-ok" : busyLink ? "animate-pulse bg-status-busy" : configured ? "bg-status-err" : "bg-text-3"}`}
            />
          </SettingsRow>
        </SettingsGroup>
      </div>
      <SettingsPanel className="space-y-3">
        <label className="block text-[12px] text-text-3" htmlFor="phone-code">
          Linha do servidor
        </label>
        <textarea
          id="phone-code"
          value={code}
          rows={3}
          spellCheck={false}
          placeholder="bethstudio://link?domain=..."
          className="w-full max-w-xl resize-none bt-field bg-bg-term px-2.5 py-2 font-mono text-[13px] text-text-1 outline-none"
          onChange={(e) => setCode(e.target.value)}
        />
        <label className="block text-[12px] text-text-3" htmlFor="phone-password">
          Senha do celular
        </label>
        <input
          id="phone-password"
          type="password"
          value={password}
          autoComplete="new-password"
          className="w-full max-w-xl bt-field bg-bg-term px-2.5 py-2 text-[14px] text-text-1 outline-none"
          onChange={(e) => setPassword(e.target.value)}
        />
        <SettingsBtn tone="accent" disabled={busy || !code.trim()} onClick={() => void save()}>
          Salvar
        </SettingsBtn>
      </SettingsPanel>
    </div>
  );
}

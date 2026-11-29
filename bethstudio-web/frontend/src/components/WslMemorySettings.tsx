import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel } from "./settings/SettingsUI";

interface WslMemory {
  configured_gb: number;
  effective_gb: number;
  host_gb: number;
  avail_gb?: number;
  distro?: string;
  path: string;
}

const gb = (n: number) => n.toFixed(1).replace(".", ",");

/**
 * Configurações > Terminais > Memória do WSL (wsl_memory.go): o memory= do
 * .wslconfig. "Salvar e reiniciar o WSL" derruba o WSL e os terminais WSL
 * reabrem sozinhos (init do WSL, mesmas pastas, sessões).
 */
export function WslMemorySettings({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [st, setSt] = useState<WslMemory | null>(null);
  const [value, setValue] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const load = () =>
    void conn
      .api<WslMemory>("/api/wsl/memory")
      .then((s) => {
        setSt(s);
        setValue((v) => v || (s.configured_gb ? String(s.configured_gb) : ""));
      })
      .catch(() => undefined);
  useEffect(load, [conn]);

  if (!st) return null;
  const n = Number(value);
  const max = Math.max(4, Math.floor(st.host_gb) - 8);
  const valid = Number.isInteger(n) && n >= 4 && n <= max;

  const save = (restart: boolean) => {
    setBusy(true);
    setResult(null);
    conn
      .api<{ ok: boolean; message: string; status: WslMemory }>("/api/wsl/memory", { gb: n, restart })
      .then((r) => {
        setResult({ ok: true, text: r.message });
        setSt(r.status);
        onMessage("Salvo");
      })
      .catch((e: Error) => setResult({ ok: false, text: e.message }))
      .finally(() => {
        setBusy(false);
        setConfirm(false);
      });
  };

  return (
    <div className="px-4 pb-2 pt-5">
      <SettingsSectionLabel>Memória do WSL</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        O teto de memória da máquina do WSL (<code>memory=</code> em {st.path}). No Windows 10 o WSL não devolve ao Windows a memória que já usou, então o
        teto é o quanto ele pode segurar do PC. Este PC tem {gb(st.host_gb)} GB.
        {st.effective_gb > 0 &&
          ` Agora o WSL${st.distro ? ` (${st.distro})` : ""} roda com ${gb(st.effective_gb)} GB${st.avail_gb !== undefined ? `, ${gb(st.avail_gb)} GB livres lá dentro` : ""}.`}{" "}
        O Studio avisa quando a memória do WSL fica abaixo de 10%.
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow label="Teto de memória" hint={`De 4 a ${max} GB. ${st.configured_gb ? `Configurado: ${st.configured_gb} GB.` : "Sem teto configurado (o WSL usa até metade da RAM)."}`}>
          <span className="inline-flex items-center gap-1">
            <input
              className="w-16 rounded border border-border bg-bg-term px-2 py-0.5 text-right"
              inputMode="numeric"
              value={value}
              onChange={(e) => setValue(e.target.value.replace(/\D/g, ""))}
            />
            GB
          </span>
        </SettingsRow>
      </SettingsGroup>
      {confirm ? (
        <SettingsPanel className="mt-2 space-y-2 border border-warn text-[12px] text-text-1">
          <p>
            O WSL vai ser desligado agora para o teto de {n} GB valer. Os terminais do WSL fecham e o Studio os reabre sozinho nas mesmas pastas, roda o init do
            WSL se faltar o disco e retoma as sessões dos agentes. O que estiver rodando neles agora (builds, testes) é interrompido.
          </p>
          <div className="flex gap-2">
            <SettingsBtn tone="accent" disabled={busy} onClick={() => save(true)}>
              {busy ? "Reiniciando o WSL…" : "Reiniciar o WSL agora"}
            </SettingsBtn>
            <SettingsBtn disabled={busy} onClick={() => setConfirm(false)}>
              Cancelar
            </SettingsBtn>
          </div>
        </SettingsPanel>
      ) : (
        <div className="mt-2 flex flex-wrap gap-2">
          <SettingsBtn disabled={busy || !valid} onClick={() => save(false)}>
            Salvar (vale no próximo início do WSL)
          </SettingsBtn>
          <SettingsBtn tone="accent" disabled={busy || !valid} onClick={() => setConfirm(true)}>
            Salvar e reiniciar o WSL
          </SettingsBtn>
        </div>
      )}
      {result && <p className={cn("mt-2 text-[12px]", result.ok ? "text-status-ok" : "text-status-err")}>{result.text}</p>}
    </div>
  );
}

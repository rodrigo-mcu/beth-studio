import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import type { CpuHogSettings } from "@/lib/cpuHogs";
import { isMacOS } from "@/lib/windowFrame";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Consumo alto de CPU (cpu_hogs.go).
export function CpuHogsSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [cfg, setCfg] = useState<CpuHogSettings | null>(null);
  const [cores, setCores] = useState("1");
  const [minutes, setMinutes] = useState("10");
  const [err, setErr] = useState<string | null>(null);

  const show = (s: CpuHogSettings) => {
    setCfg(s);
    setCores(String(s.cores).replace(".", ","));
    setMinutes(String(s.minutes));
  };

  useEffect(() => {
    conn
      .api<{ settings: CpuHogSettings }>("/api/cpu-hogs")
      .then((r) => show(r.settings))
      .catch(() => undefined);
  }, [conn]);

  const save = (next: CpuHogSettings) => {
    setErr(null);
    conn
      .api<{ settings: CpuHogSettings }>("/api/cpu-hogs/settings", next)
      .then((r) => {
        show(r.settings);
        onMessage("Salvo");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  };

  if (!cfg) return null;
  const field = "w-14 rounded border border-border bg-bg-term px-2 py-0.5 text-right";
  return (
    <div>
      <SettingsSectionLabel>Consumo alto de CPU</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        {isMacOS()
          ? "No Windows o Studio avisa quando um processo fica muito tempo usando muita CPU. Neste Mac o aviso ainda não roda."
          : "O Studio acompanha a CPU de cada processo do Windows e das distros do WSL que já estão rodando. Quando um passa do limite pelo tempo abaixo, avisa na bandeja e mostra um medidor na barra de abas, com o terminal de onde ele veio. Nunca encerra sozinho."}
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow
          label="Avisar sobre consumo alto"
          hint={
            <span className="inline-flex flex-wrap items-center gap-1">
              acima de
              <input
                className={field}
                inputMode="decimal"
                value={cores}
                disabled={cfg.off}
                onChange={(e) => setCores(e.target.value.replace(/[^\d,.]/g, ""))}
                onBlur={() => {
                  const n = Number(cores.replace(",", "."));
                  if (n && n !== cfg.cores) save({ ...cfg, cores: n });
                  else setCores(String(cfg.cores).replace(".", ","));
                }}
              />
              núcleo(s) por mais de
              <input
                className={field}
                inputMode="numeric"
                value={minutes}
                disabled={cfg.off}
                onChange={(e) => setMinutes(e.target.value.replace(/\D/g, ""))}
                onBlur={() => {
                  const n = Number(minutes);
                  if (n && n !== cfg.minutes) save({ ...cfg, minutes: n });
                  else setMinutes(String(cfg.minutes));
                }}
              />
              min
            </span>
          }
        >
          <SettingsSwitch on={!cfg.off} onChange={(on) => save({ ...cfg, off: !on })} label="Avisar sobre consumo alto" />
        </SettingsRow>
      </SettingsGroup>
      {err && <div className="mt-2 text-status-err">{err}</div>}
    </div>
  );
}

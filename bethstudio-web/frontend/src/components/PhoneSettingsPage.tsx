import { useState } from "react";
import type { Connection } from "@/lib/connection";
import { PhoneDevicesSection } from "./PhoneDevicesSection";
import { PhoneCloudflareSection } from "./PhoneCloudflareSection";
import { PhoneIAChatSection } from "./PhoneIAChatSection";
import { PhoneRemoteSection } from "./PhoneRemoteSection";
import { VpsInstallWizard } from "./VpsInstallWizard";
import { PhoneSshSection } from "./PhoneSshSection";
import { PhoneTotpSection } from "./PhoneTotpSection";
import { LaunchersSection } from "./LaunchersSection";
import { RemoteStudioSection } from "./RemoteStudioSection";
import { SettingsHint } from "./settings/SettingsUI";

const CF_ANCHOR = "phone-access-cloudflare";

/**
 * Configurações → Celular (pedido do Rodrigo, 2026-12-10: "tem que simplificar
 * a vida para os humanos"). No topo o que se usa: conectar um aparelho por QR
 * e a lista de aparelhos. Todo o resto (Cloudflare, servidor próprio,
 * instalador do VPS, autenticador, atalhos, Studio remoto) fica em
 * "Configuração do acesso", recolhido por padrão.
 */
export function PhoneSettingsPage({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [open, setOpen] = useState(false);

  function openSetup() {
    setOpen(true);
    window.requestAnimationFrame(() => document.getElementById(CF_ANCHOR)?.scrollIntoView({ block: "start", behavior: "smooth" }));
  }

  return (
    <>
      <PhoneDevicesSection conn={conn} onMessage={onMessage} onSetup={openSetup} />
      <PhoneSshSection conn={conn} onMessage={onMessage} />
      <PhoneIAChatSection conn={conn} onMessage={onMessage} />
      <details open={open} onToggle={(e) => setOpen(e.currentTarget.open)} className="space-y-5">
        <summary className="cursor-pointer select-none">
          <span className="bt-settings-label inline">Configuração do acesso</span>
        </summary>
        <SettingsHint>Cloudflare ou servidor próprio, senha do celular, código do autenticador, atalhos e Studio remoto.</SettingsHint>
        <div id={CF_ANCHOR} className="scroll-mt-4">
          <PhoneCloudflareSection conn={conn} onMessage={onMessage} />
        </div>
        <PhoneRemoteSection conn={conn} onMessage={onMessage} />
        <VpsInstallWizard conn={conn} onMessage={onMessage} />
        <PhoneTotpSection conn={conn} onMessage={onMessage} />
        <LaunchersSection conn={conn} onMessage={onMessage} />
        <RemoteStudioSection conn={conn} onMessage={onMessage} />
      </details>
    </>
  );
}

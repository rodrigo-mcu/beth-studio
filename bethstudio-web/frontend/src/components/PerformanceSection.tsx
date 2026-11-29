import { useState } from "react";
import type { Connection } from "@/lib/connection";
import { isRemote } from "@/lib/remote";
import { readRendererPref, writeRendererPref, type RendererPref } from "@/lib/termRenderer";
import { SettingsChoice, SettingsHint, SettingsSectionLabel } from "./settings/SettingsUI";

const RENDERERS: { id: RendererPref; title: string; sub: string }[] = [
  { id: "auto", title: "Automático (recomendado)", sub: "usa a placa de vídeo (WebGL) quando há uma de verdade; sem ela, ou se falhar, usa o modo compatível" },
  { id: "webgl", title: "Sempre WebGL", sub: "mais rápido na placa de vídeo; use se o automático escolher o modo compatível sem precisar" },
  { id: "dom", title: "Modo compatível", sub: "o desenho mais lento, mas funciona em qualquer PC; use se o WebGL causar falhas na tela" },
];

/** Configurações > Terminais > Desempenho: desenho do terminal (o antivírus tem página própria). */
export function PerformanceSection({ onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [pref, setPref] = useState<RendererPref>(() => readRendererPref());
  const remote = isRemote();

  const choose = (p: RendererPref) => {
    writeRendererPref(p);
    setPref(p);
    onMessage("Salvo. Vale para os terminais abertos daqui em diante; recarregue a interface para aplicar a todos.");
  };

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Desempenho: desenho do terminal</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          Se o Beth Studio está lento neste computador, o desenho do terminal é o primeiro lugar para olhar. Esta escolha vale só para esta tela.
        </SettingsHint>
        <div className="bt-settings-choice-grid">
          {RENDERERS.map((r) => (
            <SettingsChoice key={r.id} on={pref === r.id} onClick={() => choose(r.id)} title={r.title} sub={r.sub} />
          ))}
        </div>
      </div>
      {!remote && (
        <SettingsHint>As pastas que o Windows Defender deixa de examinar ficam em Configurações → Antivírus.</SettingsHint>
      )}
    </div>
  );
}


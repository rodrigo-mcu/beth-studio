import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { isRemote } from "@/lib/remote";
import { askTypingFlush, isSettingsWindow, settingsChannel } from "@/lib/settingsWindow";
import { readRendererPref, writeRendererPref, type RendererPref } from "@/lib/termRenderer";
import { applyTypingMeter, flushTypingMeter, readTypingMeterPref, writeTypingMeterPref } from "@/lib/typingMeter";
import { SettingsBtn, SettingsChoice, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

const RENDERERS: { id: RendererPref; title: string; sub: string }[] = [
  { id: "auto", title: "Automático (recomendado)", sub: "usa a placa de vídeo (WebGL) quando há uma de verdade; sem ela, ou se falhar, usa o modo compatível" },
  { id: "webgl", title: "Sempre WebGL", sub: "mais rápido na placa de vídeo; use se o automático escolher o modo compatível sem precisar" },
  { id: "dom", title: "Modo compatível", sub: "o desenho mais lento, mas funciona em qualquer PC; use se o WebGL causar falhas na tela" },
];

/** Configurações > Terminais > Desempenho: desenho do terminal (o antivírus tem página própria). */
export function PerformanceSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [pref, setPref] = useState<RendererPref>(() => readRendererPref());
  const remote = isRemote();
  const [meterOn, setMeterOn] = useState(() => readTypingMeterPref());
  const [report, setReport] = useState<{ text: string; file: string } | null>(null);

  useEffect(() => {
    if (remote) return;
    let alive = true;
    void conn
      .api<{ text?: string; file?: string }>("/api/typing-meter")
      .then((r) => alive && setReport({ text: r.text ?? "", file: r.file ?? "" }))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [conn, remote]);

  const toggleMeter = (on: boolean) => {
    writeTypingMeterPref(on);
    setMeterOn(on);
    // na janela separada quem mede é o Studio, que vê a preferência mudar
    if (!isSettingsWindow()) applyTypingMeter(on, (b) => conn.api("/api/typing-meter", b));
    onMessage(on ? "Medição ligada. Um resumo por minuto de digitação vai para o arquivo abaixo." : "Medição desligada.");
  };

  const flushNow = () => {
    void (isSettingsWindow() ? askTypingFlush(settingsChannel()) : flushTypingMeter((path, body) => conn.api(path, body)))
      .then((text) => {
        setReport((r) => ({ text: text || r?.text || "", file: r?.file ?? "" }));
        if (!text) onMessage("Nada medido ainda: digite em um terminal e tente de novo.");
      })
      .catch(() => onMessage("Não deu para gravar o resumo agora."));
  };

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
        <div>
          <SettingsSectionLabel>Medir a digitação</SettingsSectionLabel>
          <SettingsGroup>
            <SettingsRow
              label="Medir o tempo da tecla até a tela"
              hint="Para achar a causa de engasgos ao digitar. Mede quanto cada tecla leva até aparecer, o que segurava a tela e quais terminais despejavam mais saída. É leve; pode ficar ligado o dia todo. Grava só números, nunca o que aparece nos terminais."
            >
              <SettingsSwitch on={meterOn} onChange={toggleMeter} label="Medir a digitação" />
            </SettingsRow>
            {meterOn && (
              <SettingsRow label="Resumo" hint={report?.file ? `Um por minuto de digitação, em ${report.file}` : undefined}>
                <SettingsBtn onClick={flushNow}>Gravar resumo agora</SettingsBtn>
              </SettingsRow>
            )}
          </SettingsGroup>
          {meterOn && report?.text && (
            <pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap rounded border border-border bg-bg-term p-2 text-[11px] leading-snug">{report.text}</pre>
          )}
        </div>
      )}
      {!remote && (
        <SettingsHint>As pastas que o Windows Defender deixa de examinar ficam em Configurações → Antivírus.</SettingsHint>
      )}
    </div>
  );
}


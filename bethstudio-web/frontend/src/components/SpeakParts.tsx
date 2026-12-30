import { GAIN_DB_MAX, GAIN_DB_MIN, formatGainDb, gainToDb, type MicTuning } from "@/lib/micTuning";

// Volume de entrada e processamento do microfone, iguais na janela "Falar" e no ditado do chat.

export function GainRow({ tuning, setGainDb }: { tuning: MicTuning; setGainDb: (db: number) => void }) {
  return (
    <div className="flex items-center gap-2 text-[12px] text-text-2">
      <span className="shrink-0">Volume de entrada</span>
      <input
        type="range"
        className="min-w-0 flex-1 accent-[var(--accent,#3B82F6)]"
        min={GAIN_DB_MIN}
        max={GAIN_DB_MAX}
        step={1}
        value={gainToDb(tuning.gain)}
        onChange={(e) => setGainDb(Number(e.target.value))}
        title="Aumenta ou diminui o volume do que é gravado, na hora"
      />
      <span className="w-14 shrink-0 text-right font-mono text-text-1">{formatGainDb(gainToDb(tuning.gain))}</span>
      {gainToDb(tuning.gain) !== 0 && (
      <button
        className="shrink-0 rounded px-1.5 py-0.5 text-text-2 hover:bg-bg-hover hover:text-text-1 disabled:opacity-40"
        onClick={() => setGainDb(0)}
        title="Voltar para 0 dB"
      >
        0 dB
      </button>)}
    </div>
  );
}

export function ProcToggles({ tuning, toggleProc }: { tuning: MicTuning; toggleProc: (k: "agc" | "ns" | "echo") => void }) {
  return (
    <div className="space-y-1 bt-field bg-bg-panel p-2 text-[12px] text-text-1">
      {(
        [
          ["agc", "Controle automático de ganho", "O navegador sobe e desce o volume sozinho. Desligue se o volume pulando atrapalha."],
          ["ns", "Supressão de ruído", "Reduz ventilador e chiado. Desligue se estiver cortando o início das palavras."],
          ["echo", "Cancelamento de eco", "Só faz diferença se o som do computador volta para o microfone."],
        ] as const
      ).map(([k, label, tip]) => (
        <label key={k} className="flex cursor-pointer items-center gap-2" title={tip}>
          <input type="checkbox" checked={tuning[k]} onChange={() => toggleProc(k)} />
          {label}
        </label>
      ))}
    </div>
  );
}

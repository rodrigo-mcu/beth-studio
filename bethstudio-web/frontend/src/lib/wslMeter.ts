/**
 * Medidor de memória do WSL2 na barra lateral (pinguim), abaixo do de RAM.
 * O valor vem junto de /api/sysmon/lite (campo `wsl`, só no Windows).
 */
export interface WSLLite {
  measured: boolean;
  running: boolean;
  distros?: string[];
  used: number; // bytes
  total: number; // bytes
  load: number; // %
}

export interface WSLGauge {
  /** null = medidor apagado com "—" */
  pct: number | null;
  title: string;
}

function gbNum(b: number): string {
  return (b / 1024 ** 3).toFixed(1).replace(".", ",");
}

export function gbText(b: number): string {
  return gbNum(b) + " GB";
}

/** null = não mostrar o medidor (fora do Windows). */
export function wslGauge(w: WSLLite | null | undefined): WSLGauge | null {
  if (!w) return null;
  if (w.running && w.measured && w.total > 0) {
    const names = w.distros?.length ? ` (${w.distros.join(", ")})` : "";
    return {
      pct: Math.round(w.load),
      title: `WSL${names}: ${gbNum(w.used)} de ${gbText(w.total)} (${Math.round(w.load)}%)`,
    };
  }
  if (w.running) return { pct: null, title: "WSL: medindo a memória…" };
  if (!w.measured) return { pct: null, title: "WSL: ainda sem leitura" };
  return { pct: null, title: "WSL parado" };
}

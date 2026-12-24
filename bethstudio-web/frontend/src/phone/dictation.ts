// Tela cheia da gravação (VoiceSheet.tsx): a onda da gravação inteira e o que a tela mostra em
// cada momento. Funções puras, testadas em tests/phoneDictation.test.ts.

import type { NativeVoice } from "@/lib/phoneNative";

// --- onda -----------------------------------------------------------------------------------------

/** Colunas da onda. Cheia, junta as colunas duas a duas: a gravação inteira continua à vista. */
export const WAVE_SLOTS = 72;

export interface Wave {
  /** maior nível (0..1) de cada coluna fechada */
  bars: number[];
  /** medições do microfone por coluna (dobra a cada junção) */
  per: number;
  /** coluna aberta: maior nível e quantas medições já entraram */
  peak: number;
  count: number;
}

export const EMPTY_WAVE: Wave = { bars: [], per: 1, peak: 0, count: 0 };

/** Mais uma medição do microfone. Memória fixa, qualquer que seja a duração. */
export function pushLevel(w: Wave, level: number, slots = WAVE_SLOTS): Wave {
  const v = Number.isFinite(level) ? Math.min(1, Math.max(0, level)) : 0;
  const peak = Math.max(w.peak, v);
  const count = w.count + 1;
  if (count < w.per) return { ...w, peak, count };
  const bars = [...w.bars, peak];
  if (bars.length < slots) return { bars, per: w.per, peak: 0, count: 0 };
  const half: number[] = [];
  for (let i = 0; i < bars.length; i += 2) half.push(Math.max(bars[i], bars[i + 1] ?? 0));
  return { bars: half, per: w.per * 2, peak: 0, count: 0 };
}

/** As colunas para desenhar, com a que ainda está aberta. */
export function waveBars(w: Wave): number[] {
  return w.count ? [...w.bars, w.peak] : w.bars;
}

// --- o que a tela mostra --------------------------------------------------------------------------

/** Etapa guardada pelo Composer; null = tela fechada (o ditado segue na barra e no campo). */
export type SheetStage = "capture" | "review" | "problem" | null;

export type SheetView = "recording" | "working" | "correcting" | "review" | "problem";

export interface SheetInput {
  stage: SheetStage;
  /** fase do Composer (microfone da página) */
  phase: string;
  /** microfone do app nativo */
  native: boolean;
  nativeRec: boolean;
  voice: NativeVoice | null;
  /** o app parou de gravar e não há áudio a esperar (sem som, descartado, sem notícia) */
  nativeError: string | null;
}

export function sheetView(i: SheetInput): SheetView | null {
  if (!i.stage) return null;
  if (i.stage === "problem") return "problem";
  if (i.stage === "review") return i.phase === "correcting" ? "correcting" : "review";
  if (i.native) {
    if (i.nativeRec) return "recording";
    if (i.voice) return i.voice.phase === "failed" || i.voice.phase === "canceled" ? "problem" : "working";
    return i.nativeError ? "problem" : "working";
  }
  return i.phase === "starting" || i.phase === "recording" ? "recording" : "working";
}

/**
 * Texto que o app mandou é do ditado que está na tela? Com outra gravação em andamento, ou com
 * outro áudio sendo acompanhado, é da fila antiga: entra no campo e não pode sumir no Cancelar.
 */
export function isThisTake(o: { stage: SheetStage; nativeRec: boolean; voiceId?: string; textId?: unknown }): boolean {
  if (o.stage !== "capture" || o.nativeRec) return false;
  return !o.voiceId || typeof o.textId !== "string" || o.voiceId === o.textId;
}

/** A nota do campo repete o título da tela no começo ("Não deu para transcrever: …"): na tela, sai. */
export function withoutTitle(title: string, text: string): string {
  if (!text.startsWith(title) || !/^[.:]\s/.test(text.slice(title.length))) return text;
  const rest = text.slice(title.length + 1).trim();
  return rest.charAt(0).toUpperCase() + rest.slice(1);
}

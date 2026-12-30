// O que as gravações do Falar (a janela e o campo do chat) dividem: um microfone por vez, e o áudio de quem saiu
// do chat no meio do ditado. Sem React; testado em tests/speakSession.test.ts.
import type { VoiceErrorKind } from "./voicePipeline.ts";

export type SpeakPlace = "window" | "field";

let owner: { id: object; place: SpeakPlace } | null = null;

/** Pega o microfone para esta gravação; false = outra está gravando. */
export function claimMic(id: object, place: SpeakPlace): boolean {
  if (owner && owner.id !== id) return false;
  owner = { id, place };
  return true;
}

export function releaseMic(id: object): void {
  if (owner?.id === id) owner = null;
}

/** Onde se grava agora; null = ninguém grava. */
export const micOwner = (): SpeakPlace | null => owner?.place ?? null;

export const MIC_TAKEN: Record<SpeakPlace, string> = {
  window: "A janela Falar já está gravando. Termine ou cancele por lá primeiro.",
  field: "Você já está gravando no campo do chat. Termine ou cancele por lá primeiro.",
};

export interface Parked {
  state: "working" | "failed";
  blob?: Blob;
  audioMs?: number;
  error?: string;
  kind?: VoiceErrorKind;
}

const parked = new Map<string, Parked>();
const subs = new Set<() => void>();

/** Ditado cujo campo saiu da tela: a transcrição segue, e a que falhou espera aqui com o áudio. */
export const parkedOf = (key: string): Parked | undefined => parked.get(key);

export function park(key: string, p: Parked | null): void {
  if (p) parked.set(key, p);
  else if (!parked.delete(key)) return;
  subs.forEach((fn) => fn());
}

/** Tira o que falhou, para tentar de novo com o mesmo áudio. */
export function takeParked(key: string): Parked | undefined {
  const p = parked.get(key);
  if (p?.state !== "failed") return undefined;
  park(key, null);
  return p;
}

export function subscribeParked(fn: () => void): () => void {
  subs.add(fn);
  return () => void subs.delete(fn);
}

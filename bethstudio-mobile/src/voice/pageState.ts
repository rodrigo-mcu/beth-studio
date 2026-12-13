// Estado do áudio que acabou de ser gravado, para a barra de voz da página do celular
// (bethstudio-web/frontend/src/phone/voiceStatus.ts, window.__bethAppVoice). Puro: testado em
// __tests__/pageState.test.ts.
//
// Antes (até 2026-12-13), depois de parar a gravação nada aparecia na página até o texto cair na
// caixa; se falhasse, só a lista do app sabia. Agora a página mostra "Transcrevendo…", "Sem
// conexão" (o áudio está na fila e vai sozinho), "Não deu para transcrever" ou "Transcrição
// cancelada", com os botões de cada um.

import { CANCELED_ERROR, type Take } from "./queue";

export type PageVoicePhase = "transcribing" | "waiting" | "offline" | "failed" | "canceled";

export interface PageVoiceState {
  id: string;
  phase: PageVoicePhase;
  part?: number;
  parts?: number;
  retryAt?: number;
  attempt?: number;
  error?: string;
}

/** null: nada a mostrar (gravando, texto pronto indo para a caixa, ou áudio já entregue/descartado). */
export function pageVoiceState(t: Take | undefined, online: boolean): PageVoiceState | null {
  if (!t) return null;
  const parts = t.parts.length > 1 ? { part: Math.max(1, t.parts.findIndex((p) => p.text === null) + 1), parts: t.parts.length } : {};
  switch (t.status) {
    case "recording":
    case "ready":
      return null;
    case "sending":
      return { id: t.id, phase: "transcribing", ...parts };
    case "pending":
      if (!online) return { id: t.id, phase: "offline" };
      if (t.attempts === 0) return { id: t.id, phase: "transcribing", ...parts };
      return { id: t.id, phase: "waiting", retryAt: t.nextAttemptAt, attempt: t.attempts };
    case "failed":
      if (t.lastError === CANCELED_ERROR) return { id: t.id, phase: "canceled" };
      return t.lastError ? { id: t.id, phase: "failed", error: t.lastError } : { id: t.id, phase: "failed" };
  }
  return null;
}

// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/voiceStatus.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// O que a barra de voz do Composer mostra depois de parar de gravar: transcrevendo, corrigindo,
// esperando a rede, falhou ou cancelado, com os botões de cada estado. Função pura, testada em
// tests/phoneVoiceStatus.test.ts. Vale para os dois microfones: o da página (fase do Composer) e o
// do app nativo (window.__bethAppVoice, lib/phoneNative.ts).

export type NativeVoicePhase = "transcribing" | "waiting" | "offline" | "failed" | "canceled";

export interface NativeVoice {
  id: string;
  phase: NativeVoicePhase;
  /** trecho sendo transcrito (gravação longa, em trechos) */
  part?: number;
  parts?: number;
  /** quando o app tenta de novo (ms desde 1970, relógio do próprio aparelho) */
  retryAt?: number;
  /** tentativa que falhou por último */
  attempt?: number;
  error?: string;
}

export type VoiceTone = "busy" | "wait" | "err";
export type VoiceAction = "cancel" | "skip" | "retry" | "discard";

export interface VoiceStatus {
  tone: VoiceTone;
  /** frase principal, curta ("Transcrevendo…") */
  title: string;
  /** explicação, quando há (o que aconteceu e o que vai acontecer) */
  detail?: string;
  actions: VoiceAction[];
}

/** Microfone da página: só transcrevendo e corrigindo têm barra (o erro usa a barra do áudio guardado). */
export function webVoiceStatus(phase: string): VoiceStatus | null {
  if (phase === "transcribing") return { tone: "busy", title: "Transcrevendo…", actions: ["cancel"] };
  if (phase === "correcting") return { tone: "busy", title: "Corrigindo…", detail: "O texto já está na caixa; a correção o melhora.", actions: ["skip"] };
  return null;
}

/** Microfone do app: o áudio está na fila de envio dele, que tenta de novo sozinha. */
export function nativeVoiceStatus(v: NativeVoice | null, now: number): VoiceStatus | null {
  if (!v) return null;
  switch (v.phase) {
    case "transcribing":
      return {
        tone: "busy",
        title: v.part && v.parts ? `Transcrevendo… (parte ${v.part} de ${v.parts})` : "Transcrevendo…",
        actions: ["cancel"],
      };
    case "waiting": {
      const s = v.retryAt ? Math.max(1, Math.ceil((v.retryAt - now) / 1000)) : null;
      return {
        tone: "wait",
        title: "Sem resposta do PC",
        detail: `O áudio está guardado na fila do app.${s ? ` Tento de novo em ${s} s` : " Tento de novo em instantes"}${v.attempt ? ` (tentativa ${v.attempt + 1})` : ""}.`,
        actions: ["cancel"],
      };
    }
    case "offline":
      return {
        tone: "wait",
        title: "Sem conexão",
        detail: "O áudio ficou guardado na fila do app. Quando a rede voltar, ele é transcrito sozinho e o texto entra aqui.",
        actions: ["cancel"],
      };
    case "failed":
      return {
        tone: "err",
        title: "Não deu para transcrever",
        detail: v.error ? `${/[.!?]$/.test(v.error) ? v.error : `${v.error}.`} O áudio continua guardado.` : "O áudio continua guardado.",
        actions: ["retry", "discard"],
      };
    case "canceled":
      return { tone: "err", title: "Transcrição cancelada", detail: "O áudio continua guardado na fila do app.", actions: ["retry", "discard"] };
  }
  return null;
}

export const ACTION_LABEL: Record<VoiceAction, string> = {
  cancel: "Cancelar",
  skip: "Pular correção",
  retry: "Tentar de novo",
  discard: "Descartar",
};

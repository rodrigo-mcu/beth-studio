import { pageVoiceState } from "../pageState";
import { CANCELED_ERROR, cancelSend, finishRecording, newTake, sendFailed, startSending, type Take } from "../queue";

function take(over: Partial<Take> = {}): Take {
  const t = newTake("t1", 1000);
  return { ...finishRecording({ ...t, parts: [{ uri: "file:///a.m4a", seconds: 5, text: null }] }, 5, 2000), ...over };
}

describe("pageVoiceState: a barra de voz da página depois de parar", () => {
  it("nada antes de parar, nada quando o texto ficou pronto, nada sem áudio", () => {
    expect(pageVoiceState(undefined, true)).toBeNull();
    expect(pageVoiceState(newTake("t1", 0), true)).toBeNull();
    expect(pageVoiceState(take({ status: "ready", text: "oi" }), true)).toBeNull();
  });

  it("parou: Transcrevendo (na fila e enviando)", () => {
    expect(pageVoiceState(take(), true)).toEqual({ id: "t1", phase: "transcribing" });
    expect(pageVoiceState(startSending(take()), true)).toEqual({ id: "t1", phase: "transcribing" });
  });

  it("gravação longa: diz qual parte está sendo transcrita", () => {
    const t = take({
      status: "sending",
      parts: [
        { uri: "a", seconds: 120, text: "um" },
        { uri: "b", seconds: 30, text: null },
      ],
    });
    expect(pageVoiceState(t, true)).toEqual({ id: "t1", phase: "transcribing", part: 2, parts: 2 });
  });

  it("falhou e vai tentar de novo: esperando, com a hora e a tentativa; sem rede: offline", () => {
    const t = sendFailed(startSending(take()), new TypeError("Network request failed"), 5000);
    expect(t.status).toBe("pending");
    expect(pageVoiceState(t, true)).toEqual({ id: "t1", phase: "waiting", retryAt: t.nextAttemptAt, attempt: 1 });
    expect(pageVoiceState(t, false)).toEqual({ id: "t1", phase: "offline" });
    expect(pageVoiceState(take(), false)).toEqual({ id: "t1", phase: "offline" });
  });

  it("desistiu: falhou com o motivo; cancelado pela pessoa: cancelado", () => {
    expect(pageVoiceState(take({ status: "failed", lastError: "Sem crédito no provedor." }), true)).toEqual({ id: "t1", phase: "failed", error: "Sem crédito no provedor." });
    expect(pageVoiceState(cancelSend(take()), true)).toEqual({ id: "t1", phase: "canceled" });
  });
});

describe("cancelSend", () => {
  it("pára de tentar e guarda o áudio e o que já foi transcrito", () => {
    const t = take({ status: "sending", parts: [{ uri: "a", seconds: 5, text: "já foi" }] });
    const c = cancelSend(t);
    expect(c.status).toBe("failed");
    expect(c.lastError).toBe(CANCELED_ERROR);
    expect(c.parts).toEqual(t.parts);
  });
});

import { DEVICE_VOICE, type ReadingVoice } from "@/shared/readingVoice";
import { iosRate, pickDeviceVoice, problemText, START_MS, type ReaderApi } from "../reader";
import { flush } from "./fakes";
import { fakeReader } from "./readerFakes";

jest.mock("@/i18n/lang", () => ({ deviceLang: () => "pt" }));

const cloud: ReadingVoice = { engine: "elevenlabs", picks: { elevenlabs: { voice: "voz123", name: "Ana", model: "eleven_v4" } } };

function pcApi(choice: ReadingVoice = DEVICE_VOICE, fail?: Error) {
  const asked: string[] = [];
  const api: ReaderApi = {
    api: async <T>() => ({ saved: true, choice }) as T,
    download: async (_path, body) => {
      const text = (body as { text: string }).text;
      asked.push(text);
      if (fail) throw fail;
      return `file:///${asked.length}.mp3`;
    },
  };
  return { api, asked };
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

it("nada de áudio antes do toque; lê o texto limpo com a voz do aparelho e devolve o áudio no fim", async () => {
  const f = fakeReader();
  expect(f.log).toEqual([]);
  await f.reader.toggle("a", "**Pronto.** Veja:\n\n```sh\nls\n```", pcApi().api);
  expect(f.log).toEqual(["sessão: pega", "fala 1 Pronto."]);
  f.ev().start();
  f.ev().end();
  f.ev().end();
  f.ev().end();
  await flush();
  expect(f.log.slice(2)).toEqual(["fala 1 Veja:", "fala 1 Trecho de código.", "sessão: devolve"]);
  expect(f.reader.getSnapshot().status).toBe("idle");
});

it("uma leitura por vez: outra resposta substitui; o mesmo botão para", async () => {
  const f = fakeReader();
  const { api } = pcApi();
  await f.reader.toggle("a", "Primeira.", api);
  const old = f.ev();
  await f.reader.toggle("b", "Segunda.", api);
  expect(f.reader.getSnapshot()).toMatchObject({ status: "playing", key: "b" });
  old.end(); // aviso atrasado da leitura cortada
  expect(f.reader.getSnapshot().key).toBe("b");
  await f.reader.toggle("b", "Segunda.", api);
  await flush();
  expect(f.reader.getSnapshot().status).toBe("idle");
  expect(f.log.at(-1)).toBe("sessão: devolve");
});

it("voz de um serviço: pede o áudio ao PC, adianta o próximo, continua do ponto e muda a velocidade sem recomeçar", async () => {
  const f = fakeReader();
  const { api, asked } = pcApi(cloud);
  const long = [1, 2, 3, 4].map((n) => `A frase ${n} é comprida o bastante para encher o primeiro bloco.`).join(" ");
  await f.reader.toggle("a", long, api);
  await flush();
  expect(asked).toHaveLength(2);
  expect(f.log).toContain("toca file:///1.mp3 1 0");
  f.ev().start();
  f.port.position = 2.5;
  f.reader.pause();
  await f.reader.resume();
  await flush();
  expect(f.log).toContain("toca file:///1.mp3 1 2.5");
  expect(asked).toHaveLength(2); // o já pago não é pedido de novo
  f.reader.cycleRate();
  expect(f.log.slice(-2)).toEqual(["rate 1.25", "guarda 1.25"]);
});

it("erro do PC: pausa e diz o motivo; PC antigo diz para reiniciar o Studio", async () => {
  const f = fakeReader();
  await f.reader.toggle("a", "Oi.", pcApi(cloud, new Error("falta a chave da ElevenLabs no PC")).api);
  await flush();
  const s = f.reader.getSnapshot();
  expect(s).toMatchObject({ status: "paused", problem: "cloud" });
  expect(problemText(s)).toBe("Falta a chave da ElevenLabs no PC. Toque em Continuar para tentar de novo.");

  const old = fakeReader();
  await old.reader.toggle("a", "Oi.", pcApi(cloud, Object.assign(new Error("HTTP 404"), { status: 404 })).api);
  await flush();
  expect(problemText(old.reader.getSnapshot())).toContain("reinicie o Studio");
});

it("aparelho que não começa a falar vira aviso", async () => {
  const f = fakeReader();
  await f.reader.toggle("a", "Oi.", pcApi().api);
  await jest.advanceTimersByTimeAsync(START_MS);
  expect(f.reader.getSnapshot()).toMatchObject({ status: "paused", problem: "failed" });
});

it("parar antes de o PC responder não fala nada; com o microfone em uso, o toque não lê", async () => {
  const f = fakeReader();
  let answer = (_: unknown) => {};
  const api: ReaderApi = { api: <T>() => new Promise<T>((r) => (answer = r as typeof answer)), download: async () => "x" };
  const reading = f.reader.toggle("a", "Oi.", api);
  expect(f.reader.getSnapshot().loading).toBe("a");
  await f.reader.stop();
  answer({ saved: false });
  await reading;
  expect(f.log).toEqual([]);

  await f.reader.setMuted(true);
  await f.reader.toggle("a", "Oi.", pcApi().api);
  expect(f.log).toEqual([]);
});

it("começar a gravar para a leitura e só segue depois de devolver o áudio", async () => {
  const f = fakeReader();
  await f.reader.toggle("a", "Oi.", pcApi().api);
  await f.reader.setMuted(true);
  expect(f.log.at(-1)).toBe("sessão: devolve");
  expect(f.reader.getSnapshot().status).toBe("idle");
});

it("voz do aparelho: português do Brasil primeiro; velocidade do iPhone sobe devagar", () => {
  const v = (language: string, quality = "Default") => ({ identifier: language + quality, name: "x", language, quality });
  expect(pickDeviceVoice([v("en-US"), v("pt-PT"), v("pt-BR"), v("pt-BR", "Enhanced")])?.identifier).toBe("pt-BREnhanced");
  expect(pickDeviceVoice([v("en-US")])).toBeNull();
  expect(pickDeviceVoice([])).toBeUndefined();
  expect([iosRate(0.8), iosRate(1), iosRate(2)]).toEqual([0.8, 1, 1.25]);
});

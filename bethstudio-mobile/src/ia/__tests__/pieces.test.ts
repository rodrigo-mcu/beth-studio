import { flush } from "@/chat/__tests__/fakes";
import { placeTake, takesFor } from "@/chat/dictation";
import type { Take } from "@/voice/queue";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { choose, IaDirectory } from "../directory";
import { iaLocal, wipeIa } from "../local";
import { reportUrl, sendReport } from "../report";
import { acceptedText, priceText, replyNote, spendText, splitStable, usd } from "../texts";
import { catalog, CONV, fakePc } from "./fakePc";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

it("valores e frases", () => {
  expect([0, 0.00001, 0.0012, 0.38, 5, 2.5].map(usd)).toEqual(["US$ 0", "menos de US$ 0,0001", "US$ 0,0012", "US$ 0,38", "US$ 5", "US$ 2,50"]);
  expect(priceText({ id: "x", nome: "X" })).toBe("preço não informado");
  expect(priceText({ id: "x", nome: "X", entrada: 0.1, saida: 0.5, longo_acima: 100_000, longo_entrada: 0.5, longo_saida: 2.5 })).toBe("US$ 0,10 de entrada e US$ 0,50 de saída; acima de 100 mil tokens, US$ 0,50 e US$ 2,50");
  expect(priceText({ id: "x", nome: "X", entrada: 0.037, saida: 0.5625 })).toBe("US$ 0,037 de entrada e US$ 0,5625 de saída");
  expect(acceptedText({ ...catalog(), aceitos: ["A", "B", "C"] })).toBe("A, B ou C");
  expect(acceptedText(catalog())).toBe("Anthropic ou OpenAI"); // PC anterior não manda a lista
  expect(spendText({ mes: "2027-01", limite_usd: 5, gasto_usd: 0.25, reservado_usd: 0.2 })).toBe("Este mês: US$ 0,25 (mais US$ 0,20 reservados) de US$ 5");
  const m = { id: "r", papel: "modelo", texto: "", em: 0 } as const;
  expect(replyNote({ ...m, estado: "interrompida", erro: "Cortada.", pode_ter_cobrado: true })).toBe("Cortada. Pode ter sido cobrada.");
  expect(replyNote({ ...m, estado: "pronta" })).toBeNull();
  expect(replyNote({ ...m, estado: "pronta", nota: "tamanho" })).toContain("tamanho máximo");
});

it("o texto que chega: só o último bloco é redesenhado, e nunca corta um bloco de código", () => {
  expect(splitStable("um")).toEqual(["", "um"]);
  expect(splitStable("um\n\ndois\n\ntrês")).toEqual(["um\n\ndois\n\n", "três"]);
  expect(splitStable("um\n\n```ts\na\n\nb")).toEqual(["um\n\n", "```ts\na\n\nb"]);
  expect(splitStable("```\na\n\nb\n```\n\nfim")).toEqual(["```\na\n\nb\n```\n\n", "fim"]);
});

it("modelo: o da conversa, senão o último usado, senão o primeiro; o que saiu do PC não volta", () => {
  const c = catalog();
  expect(choose(c, { provedor: "openai", modelo: "o1" })?.model.id).toBe("o1");
  expect(choose(c, { provedor: "openai", modelo: "velho" }, { provedor: "anthropic", modelo: "m2" })?.model.id).toBe("m2");
  expect(choose(c, null)?.model.id).toBe("m1");
  expect(choose({ ...c, provedores: [] })).toBeNull();
  expect(choose(null)).toBeNull();
});

it("catálogo: PC antigo, desligada, sem conexão", async () => {
  const pc = await fakePc();
  const d = new IaDirectory(pc.api, pc.local);
  pc.state.hook = () => ({ status: 404, body: "404 page not found", headers: {} });
  await d.refresh();
  expect(d.getSnapshot()).toMatchObject({ state: "old" });
  expect(d.getSnapshot().message).toContain("Atualize o Beth Studio");
  pc.state.hook = undefined;
  pc.state.catalog = catalog({ ligado: false });
  await d.refresh();
  expect(d.getSnapshot().state).toBe("off");
  pc.state.off = true;
  await d.refresh();
  expect(d.getSnapshot().state).toBe("offline");
  expect(await d.consent("anthropic", true)).toContain("Sem conexão com o PC");
});

it("consentimento: manda a versão do aviso de cada provedor, e não aceita o que não sabe mostrar", async () => {
  const pc = await fakePc();
  const sent: unknown[] = [];
  pc.state.hook = (path, body) => {
    if (path === "POST consentimento") sent.push(body);
    return undefined;
  };
  const [a, o] = catalog().provedores;
  pc.state.catalog = catalog({ provedores: [a!, { ...o!, id: "mistral", consentimento_versao: 2, avisos: ["x"] }, { ...o!, id: "futuro", consentimento_versao: 3 }] });
  const d = new IaDirectory(pc.api, pc.local);
  await d.loadCatalog();
  expect(await d.consent("anthropic", true)).toBeNull();
  expect(await d.consent("mistral", true)).toBeNull();
  expect(await d.consent("futuro", true)).toContain("Atualize o aplicativo");
  expect(sent).toEqual([
    { provedor: "anthropic", aceito: true, versao: 1 },
    { provedor: "mistral", aceito: true, versao: 2 },
  ]);
});

it("lista: renomear, apagar e apagada em outro aparelho", async () => {
  const pc = await fakePc();
  const d = new IaDirectory(pc.api, pc.local);
  pc.server.accept({ id: "envio-9999", revisao: 0, texto: "assunto", provedor: "anthropic", modelo: "m1" });
  await d.refresh();
  expect(d.getSnapshot().items.map((s) => s.titulo)).toEqual(["assunto"]);
  await d.rename(CONV, "Novo");
  expect(d.getSnapshot().items[0]?.titulo).toBe("Novo");
  pc.local.saveCopy(pc.state.conv!);
  pc.local.drafts.set(CONV, { text: "rascunho secreto", voice: false, raw: null });
  pc.state.deleted = true;
  pc.state.conv = null;
  await d.refresh();
  await flush();
  expect(d.getSnapshot().items).toEqual([]);
  expect([...pc.kv.m.values()].join()).not.toMatch(/assunto|secreto/);
});

it("trocar de servidor apaga as cópias, e uma tela atrasada não as traz de volta", async () => {
  const pc = await fakePc();
  pc.server.accept({ id: "envio-9999", revisao: 0, texto: "particular", provedor: "anthropic", modelo: "m1" });
  const s = await iaLocal("a.com.br");
  s.saveCopy(pc.state.conv!);
  await s.flush();
  expect((await AsyncStorage.getAllKeys()).length).toBeGreaterThan(0);
  await wipeIa();
  s.saveCopy(pc.state.conv!);
  await flush();
  expect((await AsyncStorage.getAllKeys()).filter((k) => k.startsWith("bethapp.ia"))).toEqual([]);
});

it("ditado de uma conversa não entra num terminal, e entra uma vez só na conversa", async () => {
  const pc = await fakePc();
  const t: Take = { id: "t1", createdAt: 1, seconds: 2, parts: [], status: "ready", attempts: 0, nextAttemptAt: 0, lastError: null, text: "falado", chat: CONV };
  expect(takesFor([t], 7)).toEqual([]);
  const ack = jest.fn();
  await placeTake(t, CONV, pc.local.drafts, ack);
  await placeTake(t, CONV, pc.local.drafts, ack);
  expect(pc.local.drafts.get(CONV).text).toBe("falado");
});

it("denúncia: sem destino não há envio; só um 2xx conta como recebida", async () => {
  expect(reportUrl({ iaReportUrl: "" })).toBeNull();
  expect(reportUrl({ iaReportUrl: "http://a.com/x" })).toBeNull();
  expect(reportUrl(undefined)).toBeNull();
  expect(reportUrl({ iaReportUrl: "https://mcu.example/denuncia" })).toBe("https://mcu.example/denuncia");
  const r = { motivo: "Outro", trecho: "x", comentario: "", provedor: "anthropic", modelo: "m1", app: "1" };
  const reply = (status: number) => ({ request: async () => ({ status, body: "", headers: {} }) });
  expect(await sendReport(reply(204), "https://x.example", r)).toBeNull();
  expect(await sendReport(reply(500), "https://x.example", r)).toContain("não foi recebida");
  expect(await sendReport({ request: () => Promise.reject(new Error("x")) }, "https://x.example", r)).toContain("não foi enviada");
});

// As telas da conversa com IA montadas com um PC falso. Teclado, rolagem e áudio de verdade só no aparelho.
import { act, type ReactElement } from "react";
import { Alert, type AlertButton } from "react-native";
import { HOST } from "@/chat/__tests__/fakes";
import { catalog, CONV, fakePc } from "@/ia/__tests__/fakePc";
import type { Take } from "@/voice/queue";
import { IaConversationScreen } from "../IaConversationScreen";
import { IaListScreen } from "../IaListScreen";

/* eslint-disable @typescript-eslint/no-require-imports */
type Node = { props: Record<string, (...a: unknown[]) => void> & { accessibilityLabel?: string; disabled?: boolean }; children: (Node | string)[] };
interface Tree {
  root: { findAll(f: (n: Node) => boolean): Node[] };
  unmount(): void;
}
const { create } = require("react-test-renderer") as { create(e: ReactElement): Tree };

let mockPc: Awaited<ReturnType<typeof fakePc>>;
const mockVoice = { takes: [] as Take[], recording: null, level: 0, notice: null };
const mockDelivered = jest.fn();
const mockCopied = jest.fn();
let mockExtra: Record<string, unknown> = {};
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));
let mockLang = "pt";
jest.mock("@/i18n/lang", () => ({ deviceLang: () => mockLang }));
jest.mock("expo-crypto", () => ({ randomUUID: () => `envio-${Math.random().toString(36).slice(2)}0000` }));
jest.mock("expo-constants", () => ({ __esModule: true, default: { get expoConfig() { return { version: "1", extra: mockExtra }; } } }));
jest.mock("expo-network", () => ({ addNetworkStateListener: () => ({ remove() {} }) }));
jest.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 47, bottom: 34, left: 0, right: 0 }) }));
jest.mock("expo-clipboard", () => ({ setStringAsync: async (t: string) => mockCopied(t) }));
jest.mock("@expo/vector-icons/Ionicons", () => () => null);
jest.mock("expo-router", () => ({ useFocusEffect: (fn: () => () => void) => require("react").useEffect(fn, [fn]) }));
jest.mock("@/phone/nativeSession", () => ({ nativeSession: () => mockPc.session }));
jest.mock("@/voice/http", () => ({ nativeHttp: { request: (r: never) => mockPc.http.request(r) } }));
jest.mock("@/ia/local", () => ({ ...jest.requireActual("@/ia/local"), iaLocal: async () => mockPc.local }));
jest.mock("@/voice/service", () => ({ voice: { subscribe: () => () => undefined, getSnapshot: () => mockVoice, delivered: (id: string) => mockDelivered(id) } }));

const text = (n: Node | string): string => (typeof n === "string" ? n : n.children.map(text).join(""));
const screen = (t: Tree) => text(t.root.findAll(() => true)[0]!);
const find = (t: Tree, label: string) => t.root.findAll((x) => typeof x.props.onPress === "function" && (x.props.accessibilityLabel === label || text(x) === label))[0];
const button = (t: Tree, label: string) => {
  const n = find(t, label);
  if (!n) throw new Error(`sem o botão ${label}: ${screen(t)}`);
  return n;
};
const field = (t: Tree) => t.root.findAll((x) => typeof x.props.onChangeText === "function" && x.props.accessibilityLabel === "Mensagem para o modelo")[0]!;

jest.setTimeout(60_000);
let tree: Tree | undefined;
let alert: jest.SpyInstance;
beforeEach(async () => {
  jest.useFakeTimers();
  alert = jest.spyOn(Alert, "alert").mockImplementation(() => undefined);
  mockPc = await fakePc();
  mockExtra = {};
});
afterEach(() => {
  act(() => tree?.unmount());
  tree = undefined;
  mockVoice.takes = [];
  mockDelivered.mockClear();
  jest.useRealTimers();
  alert.mockRestore();
});

const run = (ms = 50) => act(async () => void (await jest.advanceTimersByTimeAsync(ms)));
const press = async (t: Tree, label: string) => {
  await act(async () => button(t, label).props.onPress!());
  await run();
};
/** Toca num botão do último Alert. */
const answer = async (label: string) => {
  const buttons = alert.mock.calls.at(-1)![2] as AlertButton[];
  await act(async () => buttons.find((b) => b.text === label)!.onPress?.());
  await run();
};
async function open() {
  const back = jest.fn();
  await act(async () => {
    tree = create(<IaConversationScreen host={HOST} id={CONV} onBack={back} />);
  });
  await run();
  return { t: tree!, back };
}
const type = (t: Tree, v: string) => act(() => field(t).props.onChangeText!(v));

it("primeiro envio pede a permissão da empresa; 'Agora não' não envia nada", async () => {
  mockPc.state.catalog = catalog({ provedores: catalog().provedores.map((p) => ({ ...p, consentimento: false })) });
  const { t } = await open();
  expect(screen(t)).toContain("Modelo Um · Anthropic · chave de API");
  type(t, "oi");
  await press(t, "Enviar");
  expect(screen(t)).toContain("Enviar texto para Anthropic, PBC?");
  expect(screen(t)).toContain("todo o histórico desta conversa");
  await press(t, "Agora não");
  expect(mockPc.state.posts).toHaveLength(0);
  expect(field(t).props.value).toBe("oi");
  await press(t, "Enviar");
  await press(t, "Permitir");
  expect(mockPc.state.accepted).toHaveLength(1);
  expect(field(t).props.value).toBe("");
  expect(screen(t)).toContain("Pensando…");
});

it("o aviso mostra o que é próprio do provedor: país, treino e idade", async () => {
  mockPc.state.catalog = catalog({ provedores: [{ ...catalog().provedores[0]!, consentimento: false, consentimento_versao: 2, avisos: ["Fica na França.", "PODE usar o texto para treinar."] }] });
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  expect(screen(t)).toContain("Sobre Anthropic");
  expect(screen(t)).toContain("PODE usar o texto para treinar.");
  expect(mockPc.state.posts).toHaveLength(0);
});

it("resposta chegando, parar, copiar, gerar de novo e a anterior guardada", async () => {
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  await act(async () => mockPc.server.say("**primeiro**\n\nsegundo"));
  await run();
  expect(screen(t)).toContain("primeirosegundo");
  expect(find(t, "Enviar")).toBeUndefined();
  await press(t, "Parar a resposta");
  expect(screen(t)).toContain("pode ser cobrado");
  await press(t, "Copiar");
  expect(mockCopied).toHaveBeenCalledWith("**primeiro**\n\nsegundo");
  await press(t, "Gerar de novo");
  expect(mockPc.state.accepted[1]?.refazer).toBe(`${CONV}.1`);
  expect(screen(t)).toContain("Mostrar a resposta anterior");
});

it("limite do mês: diz por que não foi e devolve o texto", async () => {
  mockPc.state.hook = (p) => (p.endsWith("/mensagens") ? { status: 402, headers: {}, body: JSON.stringify({ error: "Este envio pode passar do limite do mês. Nada foi enviado.", codigo: "limite" }) } : undefined);
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  expect(screen(t)).toContain("Nada foi enviado. Este mês: US$ 0,25 de US$ 5.");
  expect(field(t).props.value).toBe("oi");
});

it("modelo: preço com data, 'não informado', e trocar de empresa avisa do histórico", async () => {
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  await act(async () => mockPc.server.finish({ texto: "pronto" }));
  await run();
  await act(async () => t.root.findAll((x) => (x.props as { accessibilityHint?: string }).accessibilityHint === "Abre a escolha do modelo" && typeof x.props.onPress === "function")[0]!.props.onPress!());
  for (const s of ["US$ 2 de entrada e US$ 10 de saída", "preço não informado", "conferido em 01/01/2027", "Com chave de API: Este mês"]) expect(screen(t)).toContain(s);
  await press(t, "Modelo O, US$ 1 de entrada e US$ 5 de saída");
  expect(alert.mock.calls.at(-1)![1]).toContain("a conversa inteira também vai para OpenAI");
  await answer("Trocar");
  expect(screen(t)).toContain("Modelo O · OpenAI · chave de API");
});

const account = { id: "conta-claude", nome: "Claude (sua conta)", empresa: "Anthropic, PBC", politica: "https://a.example/p", gasto_em: "claude.ai", consentimento: false, consentimento_versao: 2, avisos: ["Gasta a cota."], tipo: "conta" as const, uso: "Usa a conta logada neste PC e gasta a cota da sua assinatura.", modelos: [{ id: "opus", nome: "Opus 5.6" }, { id: "haiku", nome: "Haiku 5.5" }] };
const openModels = (t: Tree) => act(async () => t.root.findAll((x) => (x.props as { accessibilityHint?: string }).accessibilityHint === "Abre a escolha do modelo" && typeof x.props.onPress === "function")[0]!.props.onPress!());

it("conta logada no PC: já vem escolhida, sem falar em chave nem em preço", async () => {
  mockPc.state.catalog = catalog({ provedores: [account, ...catalog().provedores] });
  const { t } = await open();
  expect(screen(t)).toContain("Opus 5.6 · Claude (sua conta)");
  expect(screen(t)).not.toContain("chave de API");
  type(t, "oi");
  await press(t, "Enviar");
  expect(screen(t)).toContain("pela conta já logada no seu PC");
  await press(t, "Permitir");
  expect(mockPc.state.accepted[0]).toMatchObject({ provedor: "conta-claude", modelo: "opus" });
  await openModels(t);
  expect(screen(t)).toContain("gasta a cota da sua assinatura");
  expect(screen(t).match(/preço não informado/g)).toHaveLength(1); // só o da chave de API
});

it("a cota acabou: diz quando volta e não troca de empresa sozinho", async () => {
  mockPc.state.catalog = catalog({ provedores: [{ ...account, consentimento: true }, ...catalog().provedores] });
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  mockPc.state.catalog = catalog({ provedores: [...catalog().provedores, { ...account, consentimento: true }], indisponiveis: [{ id: "conta-claude", nome: "Claude (sua conta)", motivo: "Sem cota por enquanto. Volta às 15:00." }] });
  await act(async () => mockPc.server.finish({ estado: "falhou", codigo: "cota", erro: "A cota de Claude (sua conta) acabou. Volta às 15:00.", cota: true }));
  await run();
  expect(screen(t)).toContain("Sem cota por enquanto. Volta às 15:00. Para continuar já, toque no nome do modelo");
  expect(screen(t)).toContain("Escolher o modelo");
  type(t, "de novo");
  expect(button(t, "Enviar").props.disabled).toBe(true);
  await openModels(t);
  await press(t, "Modelo Um, US$ 2 de entrada e US$ 10 de saída");
  expect(alert.mock.calls.at(-1)![1]).toContain("também vai para Anthropic, PBC");
  await answer("Trocar");
  expect(screen(t)).toContain("Modelo Um · Anthropic · chave de API");
});

it("centenas de modelos: a lista completa só vem ao abrir, e a busca acha", async () => {
  const many = Array.from({ length: 300 }, (_, i) => ({ id: `x/m-${i}`, nome: `Motor ${i}` }));
  const asked: string[] = [];
  const short = { ...account, tipo: "provedor" as const, nome: "Muitos", modelos: many.slice(0, 2), mais_modelos: 298 };
  mockPc.state.catalog = catalog({ provedores: [short] });
  const { t } = await open();
  const request = mockPc.http.request.bind(mockPc.http);
  mockPc.http.request = (r) => {
    asked.push(r.url);
    if (r.url.endsWith("todos=1")) mockPc.state.catalog = catalog({ provedores: [{ ...short, modelos: many, mais_modelos: undefined }] });
    return request(r);
  };
  await openModels(t);
  await run();
  expect(asked.filter((u) => u.includes("todos=1"))).toHaveLength(1);
  expect(screen(t)).toContain("Mais 288: procure pelo nome.");
  act(() => t.root.findAll((x) => typeof x.props.onChangeText === "function" && x.props.accessibilityLabel === "Procurar modelo")[0]!.props.onChangeText!("motor 257"));
  await press(t, "Motor 257, Muitos");
  expect(screen(t)).toContain("Motor 257 · Muitos · Claude Studio");
});

it("denúncia sem destino: não oferece enviar; com destino, só confirma o que foi recebido", async () => {
  const { t } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  await act(async () => mockPc.server.finish({ texto: "ruim" }));
  await run();
  await press(t, "Denunciar");
  expect(screen(t)).toContain("Nada será enviado");
  expect(find(t, "Enviar denúncia")).toBeUndefined();
  await press(t, "Cancelar");
  mockExtra = { iaReportUrl: "https://denuncia.example/x" };
  await press(t, "Denunciar");
  expect(button(t, "Enviar denúncia").props.disabled).toBe(true);
  await press(t, "Outro");
  mockPc.state.hook = () => ({ status: 500, body: "", headers: {} });
  await press(t, "Enviar denúncia");
  expect(screen(t)).toContain("não foi recebida");
  mockPc.state.hook = () => ({ status: 204, body: "", headers: {} });
  await press(t, "Enviar denúncia");
  expect(alert.mock.calls.at(-1)![0]).toBe("Denúncia enviada");
});

it("PC desligado: avisa, guarda o rascunho e não deixa enviar; quando volta, libera", async () => {
  mockPc.state.off = true;
  const { t } = await open();
  expect(screen(t)).toContain("Sem conexão com o PC");
  type(t, "rascunho");
  expect(button(t, "Enviar").props.disabled).toBe(true);
  mockPc.state.off = false;
  await run(10_000);
  await act(async () => void (await mockPc.clock.advance(10_000)));
  await run(10_000);
  expect(field(t).props.value).toBe("rascunho");
  expect(button(t, "Enviar").props.disabled).toBe(false);
  expect(mockPc.state.posts).toHaveLength(0);
});

it("o ditado desta conversa cai no campo; o de outra, não", async () => {
  const take = { createdAt: 1, seconds: 2, parts: [], status: "ready" as const, attempts: 0, nextAttemptAt: 0, lastError: null };
  mockVoice.takes = [{ ...take, id: "a", text: "outra", chat: "conversa-0002" }, { ...take, id: "b", text: "falado", chat: CONV }, { ...take, id: "c", text: "terminal", pane: 3 }];
  const { t } = await open();
  expect(field(t).props.value).toBe("falado");
  expect(mockDelivered.mock.calls).toEqual([["b"]]);
});

it("apagar: confirma, some do PC e volta", async () => {
  const { t, back } = await open();
  type(t, "oi");
  await press(t, "Enviar");
  await act(async () => mockPc.server.finish());
  await run();
  await press(t, "Mais opções");
  await press(t, "Apagar");
  expect(mockPc.state.deleted).toBe(false);
  await answer("Apagar");
  expect(mockPc.state.deleted).toBe(true);
  expect(back).toHaveBeenCalled();
});

describe("lista", () => {
  async function list() {
    const on = { back: jest.fn(), open: jest.fn(), create: jest.fn() };
    await act(async () => {
      tree = create(<IaListScreen host={HOST} onBack={on.back} onOpen={on.open} onNew={on.create} />);
    });
    await run();
    return { t: tree!, on };
  }

  it("mostra o gasto, abre uma conversa e cria outra", async () => {
    mockPc.server.accept({ id: "envio-9999", revisao: 0, texto: "assunto", provedor: "anthropic", modelo: "m1" });
    const { t, on } = await list();
    expect(screen(t)).toContain("Este mês: US$ 0,25 de US$ 5");
    expect(screen(t)).toContain("assunto");
    await act(async () => t.root.findAll((x) => typeof x.props.onLongPress === "function")[0]!.props.onPress!());
    expect(on.open).toHaveBeenCalledWith(CONV);
    await press(t, "Nova conversa");
    expect(on.create).toHaveBeenCalled();
  });

  it("sem chave de API e desligada no PC: explica o que fazer", async () => {
    mockPc.state.catalog = catalog({ provedores: [], indisponiveis: [{ id: "anthropic", nome: "Anthropic", motivo: "A conta de assinatura não serve para esta conversa: cadastre uma chave de API." }] });
    const { t } = await list();
    expect(screen(t)).toContain("cadastre no PC uma chave de API");
    expect(screen(t)).toContain("entre na sua conta no Claude Code ou no Codex");
    expect(screen(t)).toContain("A conta de assinatura não serve");
    expect(button(t, "Nova conversa").props.disabled).toBe(true);
    act(() => tree?.unmount());
    mockPc.state.catalog = catalog({ ligado: false, provedores: [] });
    expect(screen((await list()).t)).toContain("está desligada no PC");
  });
});

it("pedido de permissão: mostra a ferramenta e os dados inteiros, e Permitir responde ao PC", async () => {
  act(() => void (tree = create(<IaConversationScreen host={HOST} id={CONV} onBack={() => undefined} />)));
  await run();
  const t = tree!;
  await act(async () => field(t).props.onChangeText!("grave isto"));
  await run();
  await press(t, "Enviar");
  mockPc.server.emit({ tipo: "uso", uso: "Usando meu…" });
  mockPc.server.emit({ tipo: "pedido", pedido: { id: "p1", servidor: "meu", ferramenta: "gravar", detalhe: "texto: valor" } });
  await run();
  expect(find(t, "Permitir nesta conversa")).toBeUndefined(); // PC anterior, ou regra de perguntar sempre
  for (const want of ["Usando meu…", "Permitir usar meu?", "gravar", "texto: valor", "Negar"]) expect(screen(t)).toContain(want);
  await run(700);
  await press(t, "Permitir");
  expect(mockPc.state.answers).toEqual([{ pedido: "p1", permitir: true }]);
  expect(screen(t)).not.toContain("Permitir usar meu?");
});

it.each([["pt", "Permitir nesta conversa"], ["en", "Allow in this conversation"]])("terceiro botão (%s): vale para a conversa", async (lang, label) => {
  mockLang = lang;
  act(() => void (tree = create(<IaConversationScreen host={HOST} id={CONV} onBack={() => undefined} />)));
  await run();
  const t = tree!;
  await act(async () => field(t).props.onChangeText!("grave isto"));
  await run();
  await press(t, "Enviar");
  mockPc.server.emit({ tipo: "pedido", pedido: { id: "p1", servidor: "meu", ferramenta: "gravar", sessao: true } });
  await run(750);
  await press(t, label);
  expect(mockPc.state.answers).toEqual([{ pedido: "p1", permitir: true, sessao: true }]);
  mockLang = "pt";
});

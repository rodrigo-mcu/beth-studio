// A tela inteira desenhada com um PC falso: garante que ela monta, mostra a conversa, envia, trata a permissão e
// recebe o ditado. Não substitui o aparelho (teclado, rolagem e áudio de verdade só lá).
import { act, type ReactElement } from "react";
import { StyleSheet } from "react-native";
import { agent, permission, poll, setup, user } from "@/chat/__tests__/fakes";
import { fakeReader } from "@/chat/__tests__/readerFakes";
import type { Take } from "@/voice/queue";
import { NativeChat, OPEN_WAIT_MS } from "../NativeChat";

/* eslint-disable @typescript-eslint/no-require-imports */
type Node = { props: Record<string, (...a: unknown[]) => void> & { accessibilityLabel?: string; children?: unknown }; children: (Node | string)[] };
interface Tree {
  root: { findAll(f: (n: Node) => boolean): Node[] };
  unmount(): void;
}
const { create } = require("react-test-renderer") as { create(e: ReactElement): Tree };

let mockPc: ReturnType<typeof setup>;
const mockVoice = { takes: [] as Take[], recording: null, level: 0, notice: null };
const mockDelivered = jest.fn();
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));
jest.mock("expo-crypto", () => ({ randomUUID: () => `id-${Math.random().toString(36).slice(2)}xxxxxxxx` }));
jest.mock("expo-network", () => ({ addNetworkStateListener: () => ({ remove() {} }), getNetworkStateAsync: async () => ({ isConnected: true }) }));
jest.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 47, bottom: 34, left: 0, right: 0 }) }));
const mockClip = { text: "", image: "", copied: [] as string[], system: false };
jest.mock("expo-clipboard", () => ({
  setStringAsync: async (t: string) => void mockClip.copied.push(t),
  hasStringAsync: async () => !!mockClip.text,
  hasImageAsync: async () => !!mockClip.image,
  getStringAsync: async () => mockClip.text,
  getImageAsync: async () => (mockClip.image ? { data: mockClip.image } : null),
  addClipboardListener: () => ({ remove() {} }),
  get isPasteButtonAvailable() {
    return mockClip.system;
  },
  ClipboardPasteButton: "ClipboardPasteButton",
}));
jest.mock("expo-file-system", () => ({
  Paths: { cache: "file:///cache" },
  File: class {
    uri = "file:///cache/colado.jpg";
    create() {}
    write() {}
  },
}));
jest.mock("@/i18n/lang", () => ({ deviceLang: () => "pt" }));
let mockReader: ReturnType<typeof fakeReader>;
jest.mock("@/voice/readerNative", () => ({ nativeReader: async () => mockReader.reader }));
jest.mock("@expo/vector-icons/Ionicons", () => () => null);
jest.mock("expo-router", () => ({ useFocusEffect: (fn: () => () => void) => require("react").useEffect(fn, [fn]) }));
jest.mock("@/phone/nativeSession", () => ({ nativeSession: () => mockPc.session }));
jest.mock("@/phone/nativeSocket", () => ({ nativeSocket: () => mockPc.socket() }));
jest.mock("@/voice/http", () => ({ nativeHttp: { request: (r: never) => mockPc.http.request(r), uploadFile: (r: never) => mockPc.http.uploadFile(r) } }));
jest.mock("@/voice/service", () => ({ voice: { subscribe: () => () => undefined, getSnapshot: () => mockVoice, delivered: (id: string) => mockDelivered(id), notice() {}, dismissNotice() {} } }));
jest.mock("../../TakesPanel", () => ({ TakesPanel: () => null }));

const text = (n: Node | string): string => (typeof n === "string" ? n : n.children.map(text).join(""));
const screen = (t: Tree) => text(t.root.findAll(() => true)[0]!);
const button = (t: Tree, label: string) => {
  const n = t.root.findAll((x) => typeof x.props.onPress === "function" && (x.props.accessibilityLabel === label || text(x) === label))[0];
  if (!n) throw new Error(`sem o botão ${label}: ${screen(t)}`);
  return n;
};
const field = (t: Tree) => t.root.findAll((x) => typeof x.props.onChangeText === "function")[0]!;

// a primeira montagem carrega o React Native inteiro
jest.setTimeout(60_000);

let tree: Tree | undefined;
beforeEach(() => {
  jest.useFakeTimers();
  mockReader = fakeReader();
  Object.assign(mockClip, { text: "", image: "", copied: [], system: false });
});
afterEach(() => {
  act(() => tree?.unmount());
  tree = undefined;
  mockVoice.takes = [];
  mockDelivered.mockClear();
  jest.useRealTimers();
});

const run = (ms: number) => act(async () => void (await jest.advanceTimersByTimeAsync(ms)));
async function mount(pc: ReturnType<typeof setup>, host: string, menu: Parameters<typeof pc.open>[0] = null) {
  mockPc = pc;
  const on = { back: jest.fn(), page: jest.fn(), noChat: jest.fn() };
  await act(async () => {
    tree = create(<NativeChat host={host} pane={7} onBack={on.back} onTerminal={on.page} onNoChat={on.noChat} onChangeServer={() => undefined} />);
  });
  await run(50);
  await act(async () => void (await pc.open(menu)));
  await run(50);
  return { t: tree!, on };
}

it("mostra a conversa e envia: o texto sai do campo e aparece como enviado", async () => {
  const pc = setup();
  pc.pc.poll = poll([user(1, "oi"), agent(2, "# Título\n- **item** com `código`\n\n```ts\nlet a = 1\n```\n\n| a | b |\n|-|-|\n| 1 | 2 |\n\n> cita")]);
  const { t, on } = await mount(pc, "um.com");
  expect(screen(t)).toContain("Build");
  expect(screen(t)).toContain("item com código");
  expect(screen(t)).toContain("let a = 1");
  expect(screen(t)).toContain("Claude · ");
  act(() => field(t).props.onChangeText!("rode os testes"));
  await act(async () => button(t, "Enviar").props.onPress!());
  await run(100);
  expect(field(t).props.value).toBe("");
  expect([...pc.pc.typed.values()]).toEqual(["rode os testes"]);
  expect(screen(t)).toContain("Entregue ao PC");
  act(() => button(t, "Mais opções").props.onPress!());
  act(() => button(t, "Comandos “/” e arquivos").props.onPress!());
  expect(on.page).toHaveBeenCalled();
});

it("permissão: o comando inteiro, os botões travados no começo e uma resposta só; o envio é recusado", async () => {
  const pc = setup();
  const body = Array.from({ length: 80 }, (_, i) => `linha ${i}`);
  const { t } = await mount(pc, "dois.com", permission("p1", { perm: { safe: true, tool: "Bash command", body, allow: 0, deny: 2 } }));
  expect(screen(t)).toContain("linha 79");
  expect(button(t, "Permitir").props.disabled).toBe(true);
  act(() => field(t).props.onChangeText!("sim"));
  await act(async () => button(t, "Enviar").props.onPress!());
  expect(screen(t)).toContain("Responda primeiro");
  await run(700);
  await act(async () => button(t, "Permitir").props.onPress!());
  await act(async () => button(t, "Permitir").props.onPress!());
  expect(pc.ws().ops("menu_pick")).toEqual([{ op: "menu_pick", pane_id: 7, kind: "allow", id: "p1", data: "" }]);
  expect(pc.messages()).toHaveLength(0);
  expect(screen(t)).toContain("Respondendo…");
});

it("o ditado pronto cai no campo e só então o áudio sai da fila", async () => {
  mockVoice.takes = [{ id: "t1", createdAt: 1, seconds: 2, parts: [], status: "ready", attempts: 0, nextAttemptAt: 0, lastError: null, text: "texto ditado", pane: 7 }];
  const { t } = await mount(setup(), "tres.com");
  expect(field(t).props.value).toBe("texto ditado");
  expect(mockDelivered).toHaveBeenCalledTimes(1);
  expect(screen(t)).toContain("Revise o ditado");
});

it("terminal sem conversa passa para a página", async () => {
  const pc = setup();
  pc.pc.poll = poll([], { state: "sem_sessao" });
  const { on } = await mount(pc, "quatro.com");
  expect(on.noChat).toHaveBeenCalled();
});

const press = async (t: Tree, label: string) => {
  await act(async () => button(t, label).props.onPress!());
  await run(50);
};

it("colar: o texto entra no cursor sem apagar o digitado; sem nada copiado, diz o motivo", async () => {
  const { t } = await mount(setup(), "colar.com");
  await press(t, "Colar");
  expect(screen(t)).toContain("Não há nada copiado");
  act(() => field(t).props.onChangeText!("rode  agora"));
  expect(screen(t)).not.toContain("Não há nada copiado");
  act(() => field(t).props.onSelectionChange!({ nativeEvent: { selection: { start: 5, end: 5 } } }));
  mockClip.text = "os testes";
  await press(t, "Colar");
  expect(field(t).props.value).toBe("rode os testes agora");
});

it("colar imagem: sobe ao PC, vira anexo e vai junto da mensagem", async () => {
  const pc = setup();
  mockClip.image = "data:image/jpeg;base64,QUJD";
  const { t } = await mount(pc, "imagem.com");
  await press(t, "Colar");
  const up = pc.calls.find((c) => c.path === "/api/phone/image")!;
  expect(up.body).toEqual({ file: "file:///cache/colado.jpg", type: "image/jpeg", query: "?pane_id=7" });
  expect(button(t, "Remover imagem")).toBeTruthy();
  act(() => field(t).props.onChangeText!("o que é isto?"));
  await press(t, "Enviar");
  await run(200);
  expect([...pc.pc.typed.values()]).toEqual(["![image](C:/colado.jpg)\no que é isto?"]);
  expect(() => button(t, "Remover imagem")).toThrow();
});

it("colar imagem que o PC recusa mostra o erro e não vai na mensagem", async () => {
  const pc = setup();
  pc.pc.on["/api/phone/image"] = () => ({ status: 403, body: { error: "modo somente leitura" } });
  mockClip.image = "data:image/png;base64,QUJD";
  const { t } = await mount(pc, "recusa.com");
  await press(t, "Colar");
  expect(screen(t)).toContain("modo somente leitura");
  expect(button(t, "Enviar").props.disabled).toBe(true);
});

it("no iPhone, com algo copiado, o botão é o do sistema (sem alerta de permissão)", async () => {
  mockClip.system = true;
  mockClip.text = "x";
  const { t } = await mount(setup(), "sistema.com");
  const system = t.root.findAll((x) => x.props.accessibilityLabel === "Colar" && (x.props as Record<string, unknown>).acceptedContentTypes !== undefined)[0]!;
  act(() => system.props.onPress!({ type: "text", text: "colado pelo sistema" }));
  expect(field(t).props.value).toBe("colado pelo sistema");
});

it("copiar leva o texto original, não o desenhado: mensagem, resposta e bloco de código", async () => {
  const pc = setup();
  const reply = "# Título\n**negrito**\n\n```sh\nls  -la\n```";
  pc.pc.poll = poll([user(1, "minha *pergunta*"), agent(2, reply)]);
  const { t } = await mount(pc, "copiar.com");
  await press(t, "Copiar mensagem");
  await press(t, "Copiar resposta");
  await press(t, "Copiar o código");
  expect(mockClip.copied).toEqual(["minha *pergunta*", reply, "ls  -la"]);
  expect(screen(t)).toContain("Copiado");
});

// O react-test-renderer não calcula medidas; a altura errada foi reproduzida com o Yoga do React Native fora do jest
// (docs/ARQUITETURA.md, "Chat nativo"). Aqui ficam presas as duas regras de estilo que a evitam.
it("tabela, código e lista não esticam nem espremem o balão", async () => {
  const pc = setup();
  pc.pc.poll = poll([user(1, "oi"), agent(2, "| a | b |\n|---|---|\n| 1 | 2 |\n\n```sh\nls\n```\n\n- item da lista")]);
  const { t } = await mount(pc, "altura.com");
  const style = (n: Node) => StyleSheet.flatten(n.props.style as never) as { flex?: number; flexGrow?: number; flexShrink?: number; flexBasis?: unknown };
  const wide = t.root.findAll((n) => (n.props as { horizontal?: unknown }).horizontal === true && "contentContainerStyle" in n.props);
  expect(wide.length).toBeGreaterThanOrEqual(2);
  for (const n of wide) expect(style(n).flexGrow).toBe(0);
  const item = t.root.findAll((n) => "selectable" in n.props && text(n) === "item da lista")[0]!;
  expect(style(item)).toMatchObject({ flexGrow: 1, flexShrink: 1 });
  expect(style(item).flex).toBeUndefined();
  expect(style(item).flexBasis).toBeUndefined();
});

it("ouvir: lê uma resposta por vez e para ao sair da conversa", async () => {
  const pc = setup();
  pc.pc.poll = poll([user(1, "a"), agent(2, "Primeira."), user(3, "b"), agent(4, "Segunda.")]);
  pc.pc.on["/api/voice/tts/choice"] = () => ({ status: 200, body: { saved: false } });
  const { t } = await mount(pc, "ouvir.com");
  // a lista é invertida: o primeiro botão é o da resposta mais nova
  await press(t, "Ouvir a resposta");
  expect(mockReader.log).toContain("fala 1 Segunda.");
  expect(screen(t)).toContain("Lendo 1/1");
  await press(t, "Ouvir a resposta");
  expect(mockReader.log).toContain("fala 1 Primeira.");
  act(() => tree!.unmount());
  tree = undefined;
  await run(50);
  expect(mockReader.reader.getSnapshot().status).toBe("idle");
  expect(mockReader.log.at(-1)).toBe("sessão: devolve");
});

/** A leitura da conversa nunca volta. */
const hang = () => new Promise<undefined>(() => undefined);

it("conversa que não responde: depois do prazo diz o que houve e oferece o terminal e tentar de novo", async () => {
  const pc = setup();
  pc.pc.on["/api/phone/chat/poll"] = hang;
  const { t, on } = await mount(pc, "pendurado.com");
  expect(screen(t)).toContain("Carregando a conversa");
  expect(screen(t)).not.toContain("Abrir o terminal");
  await run(OPEN_WAIT_MS);
  expect(screen(t)).toContain("O PC não respondeu com a conversa.");
  act(() => button(t, "Abrir o terminal").props.onPress!());
  expect(on.page).toHaveBeenCalled();
  delete pc.pc.on["/api/phone/chat/poll"];
  await act(async () => button(t, "Tentar de novo").props.onPress!());
  await run(100);
  expect(screen(t)).toContain("olá");
});

it("o PC recusa a leitura: a tela mostra o motivo em vez de girar para sempre", async () => {
  const pc = setup();
  pc.pc.on["/api/phone/chat/poll"] = () => ({ status: 409, body: { error: "esta janela não supervisiona o host" } });
  const { t } = await mount(pc, "recusa.com");
  await run(OPEN_WAIT_MS);
  expect(screen(t)).toContain("O PC não mandou a conversa: esta janela não supervisiona o host.");
  expect(screen(t)).toContain("Abrir o terminal");
});

it("sem socket: a tela diz que não conectou e não prende a pessoa", async () => {
  mockPc = setup();
  mockPc.pc.on["/api/phone/chat/poll"] = hang;
  await act(async () => {
    tree = create(<NativeChat host="mudo.com" pane={7} onBack={() => undefined} onTerminal={() => undefined} onNoChat={() => undefined} onChangeServer={() => undefined} />);
  });
  await run(OPEN_WAIT_MS + 100);
  expect(screen(tree!)).toContain("Não consegui conectar ao PC.");
  expect(screen(tree!)).toContain("Abrir o terminal");
});

it("erro de leitura no PC: a frase e as duas saídas, sem esperar o prazo", async () => {
  const pc = setup();
  pc.pc.poll = poll([], { state: "erro", agent: "" });
  const { t } = await mount(pc, "erro.com");
  expect(screen(t)).toContain("Não consegui ler a conversa agora");
  expect(screen(t)).toContain("Abrir o terminal");
});

it("escondida atrás do Terminal: sem socket e sem leitura; de volta, retoma", async () => {
  const pc = setup();
  mockPc = pc;
  const view = (active: boolean) => <NativeChat host="dormir.com" pane={7} active={active} under={90} onBack={() => undefined} onTerminal={() => undefined} onNoChat={() => undefined} onChangeServer={() => undefined} />;
  await act(async () => void (tree = create(view(true))));
  await run(50);
  await act(async () => void (await pc.open()));
  const first = pc.ws();
  const polls = () => pc.calls.filter((c) => c.path === "/api/phone/chat/poll").length;
  await act(async () => (tree as unknown as { update(e: ReactElement): void }).update(view(false)));
  await run(100);
  const before = polls();
  await run(60_000);
  expect(first.closed).toBe(true);
  expect(polls()).toBe(before);
  expect(pc.calls.some((c) => c.path === "/api/phone/chat/close")).toBe(true);
  await act(async () => (tree as unknown as { update(e: ReactElement): void }).update(view(true)));
  await run(100);
  expect(polls()).toBeGreaterThan(before);
  expect(pc.ws()).not.toBe(first);
  expect(screen(tree!)).toContain("olá");
});

const claudeInput = (pc: ReturnType<typeof setup>, kind: string, value: string, pane = 7) => act(async () => void pc.ws().receive({ ev: "claude_input", pane_id: pane, kind, text: value }));

it("sugestão do Claude: aparece acima do campo e só vai quando a pessoa toca em Enviar", async () => {
  const pc = setup();
  const { t } = await mount(pc, "sugestao.com");
  await claudeInput(pc, "suggestion", "de outro terminal", 8);
  expect(screen(t)).not.toContain("Sugestão:");
  await claudeInput(pc, "suggestion", "rode os testes");
  expect(screen(t)).toContain("Sugestão: rode os testes");
  expect(field(t).props.value).toBe("");
  await run(200);
  expect(pc.messages()).toHaveLength(0);
  // com algo no campo a sugestão sai da frente, sem mexer no texto
  act(() => field(t).props.onChangeText!("meu texto"));
  expect(screen(t)).not.toContain("Sugestão:");
  expect(field(t).props.value).toBe("meu texto");
  act(() => field(t).props.onChangeText!(""));
  await press(t, "Enviar a sugestão");
  await run(200);
  expect([...pc.pc.typed.values()]).toEqual(["rode os testes"]);
  expect(screen(t)).not.toContain("Sugestão:");
  await claudeInput(pc, "empty", "");
  await claudeInput(pc, "suggestion", "faça o commit");
  expect(screen(t)).toContain("Sugestão: faça o commit");
  await claudeInput(pc, "empty", "");
  expect(screen(t)).not.toContain("Sugestão:");
});

it("sugestão: Editar leva o texto ao campo sem enviar; some com o agente trabalhando", async () => {
  const pc = setup();
  const { t } = await mount(pc, "editar.com");
  await claudeInput(pc, "suggestion", "rode os testes");
  await press(t, "Editar a sugestão");
  expect(field(t).props.value).toBe("rode os testes");
  expect(pc.messages()).toHaveLength(0);

  const busy = setup();
  busy.pc.poll = poll([user(1, "oi")], { phase: "busy" });
  act(() => tree!.unmount());
  const other = await mount(busy, "trabalhando.com");
  await claudeInput(busy, "suggestion", "rode os testes");
  expect(screen(other.t)).not.toContain("Sugestão:");
});

it("rascunho na caixa do PC: Enviar manda só o Enter", async () => {
  const pc = setup();
  const { t } = await mount(pc, "rascunho.com");
  await claudeInput(pc, "draft", "texto no PC");
  expect(screen(t)).toContain("Na caixa do PC: texto no PC");
  await press(t, "Enviar o que está na caixa do PC");
  await run(200);
  expect(pc.messages().map((m) => [m.body.kind, m.body.text])).toEqual([["enter", ""]]);
  expect(screen(t)).toContain("Enviado.");
});

it("rascunho do PC editado: a caixa de lá é limpa antes; sem confirmação, nada vai", async () => {
  const pc = setup();
  const { t } = await mount(pc, "limpar.com");
  await claudeInput(pc, "draft", "texto no PC");
  await press(t, "Editar o que está na caixa do PC");
  expect(field(t).props.value).toBe("texto no PC");
  await press(t, "Enviar");
  expect(pc.ws().ops("send")).toHaveLength(1);
  await run(3000);
  expect(pc.messages()).toHaveLength(0);
  expect(screen(t)).toContain("Não consegui limpar a caixa do PC");
  expect(field(t).props.value).toBe("texto no PC");
  await press(t, "Enviar");
  await claudeInput(pc, "empty", "");
  await run(200);
  expect([...pc.pc.typed.values()]).toEqual(["texto no PC"]);
  expect(field(t).props.value).toBe("");
});

it("a sugestão pode ser escondida no menu", async () => {
  const pc = setup();
  const { t } = await mount(pc, "esconder.com");
  await claudeInput(pc, "suggestion", "rode os testes");
  await press(t, "Mais opções");
  const row = () => t.root.findAll((x) => typeof x.props.onPress === "function" && text(x) === "Sugestão do Claude acima do campo")[0]!;
  act(() => row().props.onPress!());
  expect(screen(t)).not.toContain("Sugestão:");
  act(() => row().props.onPress!());
  expect(screen(t)).toContain("Sugestão: rode os testes");
});

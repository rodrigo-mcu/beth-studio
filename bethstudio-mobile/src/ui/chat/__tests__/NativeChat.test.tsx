// A tela inteira desenhada com um PC falso: garante que ela monta, mostra a conversa, envia, trata a permissão e
// recebe o ditado. Não substitui o aparelho (teclado, rolagem e áudio de verdade só lá).
import { act, type ReactElement } from "react";
import { agent, permission, poll, setup, user } from "@/chat/__tests__/fakes";
import type { Take } from "@/voice/queue";
import { NativeChat } from "../NativeChat";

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
jest.mock("expo-clipboard", () => ({ setStringAsync: async () => true }));
jest.mock("@expo/vector-icons/Ionicons", () => () => null);
jest.mock("expo-router", () => ({ useFocusEffect: (fn: () => () => void) => require("react").useEffect(fn, [fn]) }));
jest.mock("@/phone/nativeSession", () => ({ nativeSession: () => mockPc.session }));
jest.mock("@/phone/nativeSocket", () => ({ nativeSocket: () => mockPc.socket() }));
jest.mock("@/voice/http", () => ({ nativeHttp: { request: (r: never) => mockPc.http.request(r) } }));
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
beforeEach(() => jest.useFakeTimers());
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
    tree = create(<NativeChat host={host} pane={7} onBack={on.back} onOpenPage={on.page} onNoChat={on.noChat} onChangeServer={() => undefined} />);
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
  act(() => button(t, "Abrir na página, com o terminal").props.onPress!());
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

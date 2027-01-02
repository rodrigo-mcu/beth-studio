// A tela de um terminal: o seletor Chat | Terminal, o que fica montado e o que é lembrado. Os dois lados são
// de mentira (cada um tem os próprios testes).
import { act, type ReactElement } from "react";
import Terminal from "../../../app/terminal/[id]";

/* eslint-disable @typescript-eslint/no-require-imports */
type Props = Record<string, never> & Record<string, unknown>;
type Node = { type: unknown; props: Props & { onPress?: () => void; accessibilityLabel?: string; accessibilityState?: { selected?: boolean } } };
interface Tree {
  root: { findAll(f: (n: Node) => boolean): Node[] };
  unmount(): void;
}
const { create } = require("react-test-renderer") as { create(e: ReactElement): Tree };

const mockParams = { id: "7", pagina: undefined as string | undefined };
const mockRouter = { back: jest.fn(), replace: jest.fn(), canGoBack: () => true, canDismiss: () => false };
const mockSides: { chat?: Props; term?: Props } = {};
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));
jest.mock("expo-router", () => ({ router: mockRouter, useLocalSearchParams: () => mockParams }));
jest.mock("expo-status-bar", () => ({ StatusBar: () => null }));
jest.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 47, bottom: 34, left: 0, right: 0 }) }));
jest.mock("@expo/vector-icons/Ionicons", () => () => null);
jest.mock("@/storage/secrets", () => ({ loadHost: async () => "h.com", clearCredentials: async () => undefined }));
jest.mock("@/chat/store", () => ({ chatStore: async () => ({ drafts: {} }) }));
jest.mock("@/billing/access", () => ({ connectAllowed: () => true }));
jest.mock("@/billing/store", () => {
  const snap = { checked: true };
  return { billing: { subscribe: () => () => undefined, getSnapshot: () => snap } };
});
jest.mock("@/ia/local", () => ({ wipeIa: async () => undefined }));
jest.mock("@/ssh/pcServers", () => ({ wipeSsh: async () => undefined }));
jest.mock("@/ui/chat/NativeChat", () => ({
  NativeChat: (p: Props) => {
    mockSides.chat = p;
    return null;
  },
}));
jest.mock("@/ui/Shell", () => ({
  Shell: (p: Props) => {
    mockSides.term = p;
    return null;
  },
}));

let tree: Tree | undefined;
afterEach(() => {
  act(() => tree?.unmount());
  tree = undefined;
  mockSides.chat = mockSides.term = undefined;
  mockParams.pagina = undefined;
  mockRouter.back.mockClear();
});

async function open(id: string) {
  mockParams.id = id;
  await act(async () => void (tree = create(<Terminal />)));
  await act(async () => undefined);
  return tree!;
}
const tab = (t: Tree, label: string) => t.root.findAll((n) => typeof n.props.onPress === "function" && n.props.accessibilityLabel === label)[0]!;
const tap = (t: Tree, label: string) => act(async () => tab(t, label).props.onPress!());
const selected = (t: Tree) => ["Chat", "Terminal"].filter((l) => tab(t, l).props.accessibilityState?.selected);
const call = (p: Props | undefined, name: string, ...a: unknown[]) => act(async () => void (p![name] as unknown as (...x: unknown[]) => void)(...a));
const sw = () => mockSides.term!.sw as unknown as { active: boolean; pane: number; onSleeps(b: boolean): void };

it("abre no chat, troca em um toque sem sair da conversa e lembra a escolha do terminal", async () => {
  let t = await open("7");
  expect(selected(t)).toEqual(["Chat"]);
  expect(mockSides.term).toBeUndefined(); // o outro lado só no primeiro uso
  expect(mockSides.chat!.active).toBe(true);
  await tap(t, "Terminal");
  expect(selected(t)).toEqual(["Terminal"]);
  expect(sw()).toMatchObject({ active: true, pane: 7 });
  expect(mockSides.chat!.active).toBe(false);
  expect(mockRouter.back).not.toHaveBeenCalled();
  act(() => t.unmount());
  mockSides.chat = mockSides.term = undefined;
  t = await open("7");
  expect(selected(t)).toEqual(["Terminal"]);
  expect(mockSides.chat).toBeUndefined();
});

it("a página só fica montada escondida se disse que sabe dormir", async () => {
  const t = await open("8");
  await tap(t, "Terminal");
  await tap(t, "Chat");
  expect(t.root.findAll((n) => (n.type as { name?: string }).name === "Shell")).toHaveLength(0);
  await tap(t, "Terminal");
  await act(async () => sw().onSleeps(true));
  await tap(t, "Chat");
  expect(t.root.findAll((n) => (n.type as { name?: string }).name === "Shell")).toHaveLength(1);
  expect(sw().active).toBe(false);
});

it("sem conversa, vai direto ao terminal sem contar como escolha; quem pede o chat fica nele", async () => {
  let t = await open("9");
  await call(mockSides.chat, "onNoChat");
  expect(selected(t)).toEqual(["Terminal"]);
  await tap(t, "Chat");
  await call(mockSides.chat, "onNoChat");
  expect(selected(t)).toEqual(["Chat"]);
  act(() => t.unmount());
  t = await open("10");
  await call(mockSides.chat, "onNoChat");
  act(() => t.unmount());
  t = await open("10");
  expect(selected(t)).toEqual(["Chat"]); // o automático não foi guardado
});

it("?pagina=1 abre o terminal; Abrir agente não tem seletor", async () => {
  mockParams.pagina = "1";
  let t = await open("11");
  expect(selected(t)).toEqual(["Terminal"]);
  act(() => t.unmount());
  mockParams.pagina = undefined;
  t = await open("novo");
  expect(tab(t, "Chat")).toBeUndefined();
  expect(mockSides.term!.sw).toBeUndefined();
});

// A ponte da página quando ela é o lado "Terminal" do seletor: rascunho nos dois sentidos e dormir escondida.
import { act, type ReactElement } from "react";
import { memKv } from "@/chat/__tests__/fakes";
import { DraftStore } from "@/chat/drafts";
import { KvWriter } from "@/chat/kv";
import { Shell } from "../Shell";

/* eslint-disable @typescript-eslint/no-require-imports */
const { create } = require("react-test-renderer") as { create(e: ReactElement): { update(e: ReactElement): void; unmount(): void } };

const mockWeb = { injected: [] as string[], props: {} as Record<string, (...a: unknown[]) => void> };
jest.mock("react-native-webview", () => {
  const react = require("react");
  return {
    WebView: react.forwardRef((p: never, ref: unknown) => {
      mockWeb.props = p;
      react.useImperativeHandle(ref, () => ({ injectJavaScript: (s: string) => void mockWeb.injected.push(s), reload() {} }));
      return null;
    }),
  };
});
jest.mock("expo-network", () => ({ addNetworkStateListener: () => ({ remove() {} }), getNetworkStateAsync: async () => ({ isConnected: true }) }));
jest.mock("expo-status-bar", () => ({ StatusBar: () => null }));
jest.mock("react-native-safe-area-context", () => ({ useSafeAreaInsets: () => ({ top: 47, bottom: 34, left: 0, right: 0 }) }));
jest.mock("@expo/vector-icons/Ionicons", () => () => null);
jest.mock("@/storage/secrets", () => ({ loadPassword: async () => null, loadSession: async () => null }));
const mockSnap = { takes: [], recording: null, level: 0, notice: null };
jest.mock("@/voice/service", () => ({ voice: { subscribe: () => () => undefined, getSnapshot: () => mockSnap, wake() {} } }));
jest.mock("../askPrivacy", () => ({ askPrivacy: async () => true }));
jest.mock("../TakesPanel", () => ({ TakesPanel: () => null }));

jest.setTimeout(60_000);

const send = (o: unknown) => act(async () => mockWeb.props.onMessage!({ nativeEvent: { data: JSON.stringify(o) } }));
const has = (part: string) => mockWeb.injected.some((s) => s.includes(part));

it("leva o rascunho do chat, guarda o que a página escreve e adormece quando escondida", async () => {
  const drafts = new DraftStore("d", new KvWriter(memKv()), null);
  drafts.set(7, { text: "escrito no chat", voice: false, raw: null });
  const sleeps = jest.fn();
  const view = (active: boolean) => <Shell host="h.com" start="pane=7" ownsVoice={false} onChangeServer={() => undefined} sw={{ pane: 7, active, drafts, onSleeps: sleeps }} />;
  let tree!: ReturnType<typeof create>;
  await act(async () => void (tree = create(view(true))));
  await send({ beth: "side-ok" });
  expect(sleeps).toHaveBeenLastCalledWith(true);
  expect(has('text: "escrito no chat"')).toBe(true);

  await send({ beth: "draft", pane: 7, text: "escrito no terminal", voice: false });
  expect(drafts.get(7).text).toBe("escrito no terminal");
  await send({ beth: "draft", pane: 8, text: "de outro", voice: false });
  expect(drafts.get(8).text).toBe("");

  mockWeb.injected = [];
  await act(async () => tree.update(view(false)));
  expect(has("__bethAppHidden = true")).toBe(true);
  expect(has("__bethAppDraft")).toBe(false);

  drafts.set(7, { text: "", voice: false, raw: null }); // enviado pelo chat
  mockWeb.injected = [];
  await act(async () => tree.update(view(true)));
  expect(has("__bethAppHidden = false")).toBe(true);
  expect(has('text: ""')).toBe(true);
  act(() => tree.unmount());
});

// A lista do PC na tela de desenvolvimento do SSH, com um PC falso.
import { act, type ReactElement } from "react";
import { SshPcList } from "../SshPcList";

/* eslint-disable @typescript-eslint/no-require-imports */
type Node = { props: { onPress?: () => void; disabled?: boolean }; children: (Node | string)[] };
const { create } = require("react-test-renderer") as { create(e: ReactElement): { root: { findAll(f: (n: Node) => boolean): Node[] }; unmount(): void } };

jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));
jest.mock("@/storage/secrets", () => ({ loadHost: async () => "beth.exemplo.com.br" }));
jest.mock("@/phone/nativeSession", () => ({ nativeSession: () => ({ headers: () => ({}), check: async () => ({ state: "in" }) }) }));
jest.mock("@/voice/http", () => ({
  nativeHttp: {
    request: async () => ({
      status: 200,
      headers: {},
      body: JSON.stringify({
        versao: 1,
        servidores: [
          { nome: "web", endereco: "web.exemplo.com", porta: 2222, usuario: "deploy", grupo: "Testes" },
          { nome: "banco", endereco: "10.0.0.5", porta: 22, usuario: "", nao_suportado: true },
        ],
      }),
    }),
  },
}));

const text = (n: Node | string): string => (typeof n === "string" ? n : n.children.map(text).join(""));

it("mostra os servidores, preenche ao tocar e não abre o que não é suportado", async () => {
  const pick = jest.fn();
  let tree!: ReturnType<typeof create>;
  await act(async () => {
    tree = create(<SshPcList onPick={pick} />);
  });
  const row = (label: string) => tree.root.findAll((n) => typeof n.props.onPress === "function" && text(n).startsWith(label))[0]!;
  expect(text(row("Testes · web"))).toContain("deploy@web.exemplo.com : 2222");
  act(() => row("Testes · web").props.onPress!());
  expect(pick).toHaveBeenCalledWith(expect.objectContaining({ endereco: "web.exemplo.com", porta: 2222, usuario: "deploy", origem: "pc" }));
  expect(row("banco").props.disabled).toBe(true);
  expect(text(row("banco"))).toContain("ainda não abre pelo app");
  act(() => tree.unmount());
});

import { firstSide, loadSide, saveSide } from "../side";
import { memKv } from "./fakes";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

it("lembra o lado de cada terminal, por servidor; lixo no disco vira sem escolha", async () => {
  const kv = memKv({ "bethapp.side:ruim": "{x" });
  expect(await loadSide("a", 7, kv)).toBeNull();
  await saveSide("a", 7, "term", kv);
  await saveSide("a", 8, "chat", kv);
  await saveSide("a", 7, "chat", kv);
  expect(await loadSide("a", 7, kv)).toBe("chat");
  expect(await loadSide("a", 8, kv)).toBe("chat");
  expect(await loadSide("b", 7, kv)).toBeNull();
  expect(await loadSide("ruim", 7, kv)).toBeNull();
});

it("o pedido de quem abre vale mais que a memória, e a memória mais que o padrão", () => {
  expect(firstSide({ wantsTerm: true, remembered: "chat", chatDefault: true })).toBe("term");
  expect(firstSide({ wantsTerm: false, remembered: "term", chatDefault: true })).toBe("term");
  expect(firstSide({ wantsTerm: false, remembered: "chat", chatDefault: false })).toBe("chat");
  expect(firstSide({ wantsTerm: false, remembered: null, chatDefault: true })).toBe("chat");
  expect(firstSide({ wantsTerm: false, remembered: null, chatDefault: false })).toBe("term");
});

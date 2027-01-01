// O app normal não leva o SSH: nem código nativo, nem tela, nem declaração.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { Redirect } from "expo-router";
import SshDevRoute from "../../../app/ssh-dev";
import { SshTerminal, bethSsh } from "../src";

// a tela guarda a lista de servidores do PC
// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

const json = (f: string) => JSON.parse(readFileSync(join(__dirname, "../../..", f), "utf8"));

test("sem o módulo nativo não há terminal e a rota volta à tela inicial", () => {
  expect(bethSsh).toBeNull();
  expect(SshTerminal).toBeNull();
  const el = SshDevRoute();
  expect(el.type).toBe(Redirect);
  expect(el.props).toEqual({ href: "/" });
});

test("o módulo fica fora do autolinking e o app.json não muda", () => {
  expect(json("package.json").expo.autolinking.exclude).toContain("beth-ssh");
  const plist = json("app.json").expo.ios.infoPlist;
  expect(plist.ITSAppUsesNonExemptEncryption).toBe(false);
  expect(plist.BethSshDevScreen).toBeUndefined();
  expect(plist.NSLocalNetworkUsageDescription).toBeUndefined();
});

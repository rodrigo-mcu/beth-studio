import { DARK, LIGHT, paletteFor } from "@/ui/phoneColors";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { clampScale, DEFAULT_PREFS, parseRecent, prefs, validTheme } from "../prefs";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

describe("preferências e cores da lista nativa", () => {
  it("tema: só os da página", () => {
    expect(validTheme("auto")).toBe("auto");
    expect(validTheme("dracula")).toBe("dracula");
    expect(validTheme("roxo")).toBeNull();
    expect(validTheme(3)).toBeNull();
  });

  it("tamanho do texto entre 80% e 160%, de 10 em 10", () => {
    expect(clampScale(50)).toBe(80);
    expect(clampScale(200)).toBe(160);
    expect(clampScale(114)).toBe(110);
    expect(clampScale(NaN)).toBe(100);
  });

  it("chat nativo: desligado por padrão, e a escolha fica no aparelho", async () => {
    expect(DEFAULT_PREFS.nativeChat).toBe(false);
    expect((await prefs.load()).nativeChat).toBe(false);
    prefs.setNativeChat(true);
    expect(prefs.get().nativeChat).toBe(true);
    expect(await AsyncStorage.getItem("bethapp.nativeChat")).toBe("1");
  });

  it("conversa com IA: desligada por padrão, e a escolha fica no aparelho", async () => {
    expect(DEFAULT_PREFS.iaChat).toBe(false);
    prefs.setIaChat(true);
    expect(prefs.get().iaChat).toBe(true);
    expect(await AsyncStorage.getItem("bethapp.iaChat")).toBe("1");
  });

  it("ordem 'aberto por último' guardada: ignora lixo", () => {
    expect(parseRecent('{"3":100,"x":1,"4":"a"}')).toEqual({ 3: 100 });
    expect(parseRecent("lixo")).toEqual({});
    expect(parseRecent(null)).toEqual({});
  });

  it("cores iguais às da página: Automático segue o sistema; extras vêm de phoneThemes", () => {
    expect(paletteFor("auto", "dark").bg).toBe(DARK.bg);
    expect(paletteFor("auto", "light").bg).toBe(LIGHT.bg);
    expect(paletteFor("auto", null).bg).toBe(DARK.bg);
    expect(paletteFor("light", "dark").bg).toBe("#eef2f9");
    expect(paletteFor("dark", "light").bg).toBe("#14203a");
    expect(paletteFor("nord", "light").bg).toBe("#2e3440");
    expect(paletteFor("dark", null).waitSoft).toBe("rgba(242, 181, 68, 0.14)");
  });
});

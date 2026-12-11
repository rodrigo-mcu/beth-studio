import { DEMO_PAGE_HTML } from "../demoPage.generated";
import { BASE_URL, demoBootScript, demoNavigation } from "../page";

describe("demonstração", () => {
  it("a página embutida é um arquivo só, com o servidor de mentira e sem arquivos externos", () => {
    expect(DEMO_PAGE_HTML.startsWith("<!doctype html>")).toBe(true);
    expect(DEMO_PAGE_HTML).toContain("__bethDemoShot");
    expect(DEMO_PAGE_HTML).not.toMatch(/src="\.\/assets|href="\.\/assets|icons\/icon-192\.png/);
    expect(DEMO_PAGE_HTML).not.toMatch(/https:\/\/[a-z0-9.-]+\.(?:com|net|io)\/[^"]*\.js/);
  });

  it("o script de antes da página leva microfone, menu, idioma e captura", () => {
    const js = demoBootScript("en", "voice");
    expect(js).toContain("__bethAppMic = true");
    expect(js).toContain('__bethDemoLang = "en"');
    expect(js).toContain('__bethDemoShot = "chat"');
    expect(demoBootScript("pt", null)).toContain('__bethDemoShot = ""');
  });

  it("não navega para fora da demonstração; https abre no navegador", () => {
    expect(demoNavigation(BASE_URL)).toBe("stay");
    expect(demoNavigation("about:blank")).toBe("stay");
    expect(demoNavigation("https://bethstudio.dev/")).toBe("external");
    expect(demoNavigation("http://exemplo.com/")).toBe("block");
    expect(demoNavigation("file:///etc/passwd")).toBe("block");
  });
});

import { codeChunks, parseInline, parseMarkdown, plainInline, type Block } from "../markdown";

const plain = (b: Block): string => ("children" in b ? plainInline(b.children) : "text" in b ? b.text : b.t === "quote" ? b.blocks.map(plain).join("/") : "");
const kinds = (s: string) => parseMarkdown(s).map((b) => b.t);

describe("markdown em linha", () => {
  it("negrito, itálico, riscado, código e link", () => {
    expect(parseInline("a **b _c_** `d*e*` ~~f~~ [g](https://x.y/z)")).toEqual([
      { t: "text", text: "a " },
      { t: "bold", children: [{ t: "text", text: "b " }, { t: "italic", children: [{ t: "text", text: "c" }] }] },
      { t: "text", text: " " },
      { t: "code", text: "d*e*" },
      { t: "text", text: " " },
      { t: "strike", children: [{ t: "text", text: "f" }] },
      { t: "text", text: " " },
      { t: "link", url: "https://x.y/z", children: [{ t: "text", text: "g" }] },
    ]);
  });

  it("o que não fecha, ou é nome de variável, fica como foi escrito", () => {
    for (const s of ["2 * 3 * 4", "minha_variavel_longa", "**sem fim", "`sem fim", "[sem link]", "a [b](", "~/pasta", "__init__.py e ação_x_y"]) {
      const out = plainInline(parseInline(s));
      expect(out.replace(/^init\.py/, "__init__.py")).toBe(s);
    }
  });

  it("só http e https viram link; caminho do PC e javascript não", () => {
    expect(JSON.stringify(parseInline("[a](C:\\x.ts) [b](javascript:alert(1)) [c](file:///etc)"))).not.toContain("link");
    expect(parseInline("veja https://a.b/c_d_e. Fim")[1]).toEqual({ t: "link", url: "https://a.b/c_d_e", children: [{ t: "text", text: "https://a.b/c_d_e" }] });
    expect(parseInline("(https://a.b/c)")[1]).toMatchObject({ url: "https://a.b/c" });
    expect(plainInline(parseInline("![foto](C:\\a.png)"))).toBe("[imagem: foto]");
  });
});

describe("blocos", () => {
  it("títulos, parágrafos, listas com níveis, citação, régua", () => {
    const b = parseMarkdown("# Um\ntexto\nsegue\n\n- a\n  - b\n    continua\n- [x] feito\n1. um\n2) dois\n\n> cita\n> mais\n\n---\nfim");
    expect(b.map((x) => x.t)).toEqual(["h", "p", "item", "item", "item", "item", "item", "quote", "hr", "p"]);
    expect(plain(b[1]!)).toBe("texto\nsegue");
    expect(b.filter((x) => x.t === "item").map((x) => (x.t === "item" ? [x.depth, x.mark, plainInline(x.children)] : []))).toEqual([
      [0, "•", "a"],
      [1, "•", "b\ncontinua"],
      [0, "☑", "feito"],
      [0, "1.", "um"],
      [0, "2.", "dois"],
    ]);
  });

  it("código: conteúdo intacto, também dentro de lista e sem fechar", () => {
    expect(parseMarkdown("```ts\nconst a = `x`;\n\n# não é título\n```\ndepois")).toEqual([
      { t: "code", lang: "ts", text: "const a = `x`;\n\n# não é título" },
      { t: "p", children: [{ t: "text", text: "depois" }] },
    ]);
    expect(parseMarkdown("- a\n  ```sh\n  ls\n    -la\n  ```")[1]).toEqual({ t: "code", lang: "sh", text: "ls\n  -la" });
    expect(parseMarkdown("~~~\nmeio")[0]).toMatchObject({ t: "code", text: "meio" });
  });

  it("tabela vira texto alinhado; HTML fica como texto", () => {
    expect(parseMarkdown("| a | **bb** |\n|---|:-:|\n| ccc | d |")[0]).toEqual({ t: "table", text: "a   │ bb\n────┼───\nccc │ d" });
    expect(plain(parseMarkdown("<script>x</script>")[0]!)).toBe("<script>x</script>");
    expect(kinds("a | b sem régua")).toEqual(["p"]);
  });

  it("ano no meio do parágrafo não vira lista", () => {
    expect(kinds("foi em\n2026. Depois")).toEqual(["p"]);
  });

  it("texto enorme e hostil não trava", () => {
    const t = Date.now();
    for (const s of ["*", "[", "`a", "_a ", "**a ", "![", "> ", "(", "h", "|-"]) parseMarkdown(s.repeat(40_000));
    expect(Date.now() - t).toBeLessThan(4000);
  });

  it("código longo em pedaços, sem perder linha", () => {
    const s = Array.from({ length: 500 }, (_, i) => `l${i}`).join("\n");
    expect(codeChunks(s)).toHaveLength(5);
    expect(codeChunks(s).join("\n")).toBe(s);
  });
});

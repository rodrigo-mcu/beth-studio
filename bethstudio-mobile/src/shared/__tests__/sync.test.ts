// A cópia em src/shared tem que ser igual à fonte da página do celular
// (bethstudio-web/frontend/src/shared). Falhou? Rode `npm run sync:shared`.
// Fora do repositório completo (só a pasta do app), a fonte não existe e o teste só confere a cópia.

/* eslint-disable @typescript-eslint/no-require-imports */
const fs = require("node:fs") as typeof import("node:fs");
const path = require("node:path") as typeof import("node:path");
const { SOURCE_DIR, TARGET_DIR, transformShared, sharedFiles } = require("../../../scripts/sharedCopy");

describe("código compartilhado com a página do celular", () => {
  const source: string[] = sharedFiles();
  const copied: string[] = fs.readdirSync(TARGET_DIR).filter((f: string) => f.endsWith(".ts"));

  it("a cópia existe", () => {
    expect(copied.length).toBeGreaterThan(0);
  });

  (source.length ? it : it.skip)("é igual à fonte (rode npm run sync:shared)", () => {
    expect(copied.sort()).toEqual(source);
    for (const f of source) {
      const want = transformShared(fs.readFileSync(path.join(SOURCE_DIR, f), "utf8"), f);
      const got = fs.readFileSync(path.join(TARGET_DIR, f), "utf8").replace(/\r\n/g, "\n");
      expect({ f, text: got }).toEqual({ f, text: want });
    }
  });

  it("tira o .ts só dos imports relativos", () => {
    const out = transformShared('import { a } from "./x.ts";\nimport type { B } from "../y.ts";\nconst s = "z.ts";\n', "t.ts");
    expect(out).toContain('from "./x";');
    expect(out).toContain('from "../y";');
    expect(out).toContain('"z.ts"');
  });
});

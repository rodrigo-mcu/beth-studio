import { test } from "node:test";
import assert from "node:assert/strict";
import { firstExisting, upPaths } from "../src/lib/upPaths.ts";
import { routeTermLink } from "../src/lib/termLinks.ts";

const wsl = { paneWsl: true, paneDistro: "Debian", paneCwd: "file://pc/mnt/disco/repo/lab/neuro" };
const U = "\\\\wsl.localhost\\Debian\\mnt\\disco\\repo";
const up = (raw: string, ctx: object = wsl) => {
  const r = routeTermLink(raw, ctx);
  return r && r.kind !== "http" ? upPaths(raw, r.path, ctx) : null;
};

test("caminho de outro repositório: acha na pasta de cima, da mais perto para a mais longe", async () => {
  const raw = "acesso/plugin/src/x.c";
  const all = [`${U}\\lab\\neuro\\acesso\\plugin\\src\\x.c`, ...up(raw)!];
  assert.deepEqual(all.slice(1, 3), [`${U}\\lab\\acesso\\plugin\\src\\x.c`, `${U}\\acesso\\plugin\\src\\x.c`]);
  assert.equal(all.at(-1), "\\\\wsl.localhost\\Debian\\acesso\\plugin\\src\\x.c");
  const seen: string[] = [];
  const list = async (d: string) => {
    seen.push(d);
    if (d !== `${U}\\acesso\\plugin\\src`) throw new Error("não existe");
    return ["x.c"];
  };
  assert.equal(await firstExisting(all, list), `${U}\\acesso\\plugin\\src\\x.c`);
  assert.equal(seen.length, 3);
  assert.equal(await firstExisting(all, async () => []), null);
});
test("o da pasta do terminal ganha quando existe", async () => {
  const p = routeTermLink("src/a.ts", wsl) as { path: string };
  assert.equal(await firstExisting([p.path, ...up("src/a.ts")!], async () => ["a.ts"]), p.path);
});
test("não procura em cima: nome solto, absoluto, ~ e ..", () => {
  for (const raw of ["README.md", "./README.md", "/mnt/disco/repo/lab/neuro/src/a.ts", "~/x/a.ts", "../x/a.ts", "src/../../a.ts"]) assert.deepEqual(up(raw), [], raw);
});
test("Windows: até a raiz da unidade, sem diferenciar maiúsculas; no WSL diferencia", async () => {
  const ctx = { paneKind: "powershell", paneCwd: "file:///C:/repo/lab" };
  assert.deepEqual(up("app/A.md", ctx), ["C:\\repo\\app\\A.md", "C:\\app\\A.md"]);
  assert.equal(await firstExisting(["C:\\app\\A.md"], async () => ["a.md"]), "C:\\app\\A.md");
  assert.equal(await firstExisting([`${U}\\A.md`], async () => ["a.md"]), null);
});

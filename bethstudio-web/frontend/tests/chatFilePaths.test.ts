// Caminhos de arquivo e pasta no chat do PC: o que vira clique, o que não é caminho e o que se copia.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { fileTries, pathFinder, splitPaths } from "../src/lib/chatFilePaths.ts";
import { chatMediaPath, mediaKind } from "../src/lib/chatImagePaths.ts";
import { decorateCode } from "../src/lib/chatView.ts";
import { renderMarkdownSafe } from "../src/lib/markdownSafe.ts";
import type { PaneLinkCtx } from "../src/lib/localFile.ts";

const WIN: PaneLinkCtx = { paneKind: "powershell", paneCwd: "file://PC/C:/repo/app" };
const WSL: PaneLinkCtx = { paneKind: "other", paneWsl: true, paneDistro: "Debian", paneCwd: "file://PC/home/ana/proj" };
const render = (md: string, ctx = WIN) => {
  const root = new Window().document.createElement("div");
  root.innerHTML = decorateCode(renderMarkdownSafe(md, { media: (raw) => (chatMediaPath(raw, ctx) ? mediaKind(raw) : null), files: pathFinder(ctx) }));
  return root as unknown as Element;
};
const attr = (root: Element, name: string) => [...root.querySelectorAll(`[${name}]`)].map((e) => decodeURIComponent(e.getAttribute(name)!));
const go = (md: string, ctx = WIN) => attr(render(md, ctx), "data-bc-go");

test("entre crases: Windows, WSL, relativo, com linha, pasta", () => {
  assert.deepEqual(go("`C:\\Minha pasta\\sub pasta\\a.ts:12:3`, `C:\\repo\\app`, `src/lib/a.ts#L10-L20`, `package.json`, `./scripts/`, `../outro/x.md`, `src/components/`"), [
    "C:\\Minha pasta\\sub pasta\\a.ts", "C:\\repo\\app", "src/lib/a.ts", "package.json", "./scripts/", "../outro/x.md", "src/components/",
  ]);
  assert.deepEqual(go("`/home/ana/proj/main.rs:7` `/mnt/kingston/mcu/repo` `~/notas.txt` `/tmp/saída final/x.log`", WSL), ["/home/ana/proj/main.rs", "/mnt/kingston/mcu/repo", "~/notas.txt", "/tmp/saída final/x.log"]);
  assert.deepEqual(go("`/c/mcu/repo/x.go` `/mnt/c/x/y.go` `/home/ana/x.go`"), ["/c/mcu/repo/x.go", "/mnt/c/x/y.go"]); // Git Bash; o Linux não se acha num terminal do Windows
});

test("solto no texto", () => {
  assert.deepEqual(go("Mudei src/lib/a_b_c.ts:12, bethstudio-web\\x.go e C:\\a\\_b\\c.rs. Veja também C:\\repo\\app."), ["src/lib/a_b_c.ts", "bethstudio-web\\x.go", "C:\\a\\_b\\c.rs", "C:\\repo\\app"]);
  assert.deepEqual(go("**src/a.ts**, (docs/b.md) e \"C:\\Minha pasta\\sub pasta\""), ["src/a.ts", "docs/b.md", "C:\\Minha pasta\\sub pasta"]);
  assert.deepEqual(go("Em C:\\Program Files\\App\\conf.ini e C:\\Program Files (x86)\\Y\\z.txt."), ["C:\\Program Files\\App\\conf.ini", "C:\\Program Files (x86)\\Y\\z.txt"]);
  assert.deepEqual(go("Está em C:\\Minha pasta\\nota 1.txt, confira"), ["C:\\Minha pasta\\nota 1.txt"]);
  assert.deepEqual(go("Copiei C:\\repo\\app para D:\\bkp e C:\\repo\\app e src\\x.ts"), ["C:\\repo\\app", "D:\\bkp", "C:\\repo\\app", "src\\x.ts"]);
  assert.deepEqual(go("Olha C:\\Minha pasta\\sub pasta\\x e C:\\Minha pasta\\fotos e C:\\a\\x.go novo\\y e C:\\repo\\app mudou hoje"), ["C:\\Minha pasta\\sub pasta\\x", "C:\\Minha pasta\\fotos", "C:\\a\\x.go", "C:\\repo\\app"]);
  assert.deepEqual(go("Rodou em /home/ana/proj/x.py:3 e /tmp/saida/ (ok)", WSL), ["/home/ana/proj/x.py", "/tmp/saida/"]);
  assert.equal(render("veja src/a.ts:12.").textContent, "veja src/a.ts:12.\n");
});

test("não é caminho", () => {
  for (const md of [
    "e/ou, km/h, TCP/IP, 24/7, 1/2, 10/15/2026, 3/4.5, sim/não.", "https://site.com/a/b.html e http://localhost:5173/src/x.ts", "site.com/a/b.html e www.x.org/y.md", "`/api/chat/poll`, `/compact` e /api/chat/files",
    "`npm run build`, `cd src/lib`, `node scripts/x.mjs`, `bash scripts/x.sh`, `go test ./...`, `git add src/a.ts`", "`origin/main` `feature/x` `owner/repo` `application/json` `@scope/pkg`",
    "`console.log` `process.env` `res.json` `Node.js` `e.key` `fmt.Println` `v1.2.3` `foo()` `.ts` `*.md`", "Node.js/Express.js, a.ts/b.ts", "src/*.ts e app/[id]/page.tsx e ${dir}/a.ts",
    "`\\\\servidor\\p\\x.txt` e \\\\servidor\\p\\x.txt e `//servidor/p/x.txt`", "`C:\\a\\..\\x.txt` `C:\\x.txt:fluxo` `javascript:x/a.ts` `vscode://file/a.ts`", "`HKLM\\Software\\x.reg`",
    "[x](https://site.com/a.ts) [y](#sec) [z](mailto:a@b.com)", "```ts\nimport x from './src/a.ts'\n```",
  ])
    assert.deepEqual(go(md), [], md);
  assert.deepEqual(go("`/api/chat/poll` `/compact` `/usr/bin/node app.js` `/api/x`", WSL), []);
});

test("link de markdown, tabela, bloco de saída e um link dentro do outro", () => {
  assert.deepEqual(go("[o código](src/a.ts:12) e [a pasta](<C:/minha pasta/x>) e [readme](README.md)"), ["src/a.ts", "C:/minha pasta/x", "README.md"]);
  assert.deepEqual(go("| a | b |\n| - | - |\n| src/x.go | `docs/y.md` |"), ["src/x.go", "docs/y.md"]);
  assert.deepEqual(go("```\nsrc/a.ts:3: erro\nC:\\x\\b.go\n```"), ["src/a.ts", "C:\\x\\b.go"]);
  assert.equal(render("```\nsrc/a.ts:3: erro\n```").querySelector("pre")!.textContent, "src/a.ts:3: erro\n"); // o Copiar do bloco não muda
  assert.deepEqual(go("[veja `src/a.ts`](https://site.com)"), []);
});

test("copiar: um botão por caminho, sem a linha; PDF e imagem também", () => {
  const root = render("`src/a.ts:12`, `docs/x.pdf` e `docs/y.png`");
  assert.deepEqual(attr(root, "data-bc-cp"), ["src/a.ts", "docs/x.pdf", "docs/y.png"]);
  assert.deepEqual(attr(root, "data-bc-go"), ["src/a.ts", "docs/x.pdf"]); // a imagem abre no visualizador do chat
  assert.deepEqual(attr(root, "data-bc-file"), ["docs/x.pdf", "docs/y.png"]);
  assert.equal(root.querySelector('[data-bc-file]')!.previousElementSibling!.getAttribute("role"), "link");
  assert.equal(root.querySelector('[data-kind="image"]')!.previousElementSibling!.hasAttribute("data-bc-img"), true);
});

test("nome hostil não vira atributo nem tag", () => {
  const root = render("`C:\\a\\x onerror=alert(1) b=.txt` e `C:\\a' onclick=x.ts` e `C:\\a&quot; onload=1.md` e C:\\a\\<img src=x>.ts");
  assert.equal(root.querySelectorAll("img, script").length, 0);
  for (const el of root.querySelectorAll("*")) for (const a of el.getAttributeNames()) assert.ok(["class", "title", "role", "tabindex", "type", "aria-label", "data-bc-go", "data-bc-cp"].includes(a), a);
  assert.doesNotThrow(() => render("`C:\\a\\\ud83d.ts` e src/\ud83d.ts"));
});

test("onde o clique procura", () => {
  assert.deepEqual(fileTries("src/a.ts", WIN), ["C:\\repo\\app\\src\\a.ts", "C:\\repo\\src\\a.ts", "C:\\src\\a.ts"]);
  assert.deepEqual(fileTries("../outro/x.md", WIN), ["C:\\repo\\outro\\x.md"]);
  assert.deepEqual(fileTries("../../../x.md", WIN), []);
  assert.deepEqual(fileTries("/c/mcu/x.go", WIN), ["C:\\mcu\\x.go"]);
  assert.deepEqual(fileTries("C:/repo/app/", WIN), ["C:\\repo\\app"]);
  assert.deepEqual(fileTries("C:\\", WIN), ["C:\\"]);
  assert.deepEqual(fileTries("../x.md", WSL), ["\\\\wsl.localhost\\Debian\\home\\ana\\x.md"]);
  assert.deepEqual(fileTries("~/n.txt", WSL), ["\\\\wsl.localhost\\Debian\\home\\ana\\n.txt"]);
  assert.deepEqual(fileTries("\\\\servidor\\p\\x.txt", WIN), []);
  assert.deepEqual(fileTries("src/a.ts", {}), []);
});

test("texto puro da pessoa: junta de volta igual, e log enorme fica sem links", () => {
  const f = pathFinder(WIN);
  const text = "olha `C:\\Minha pasta\\a b.txt` e src/x.ts:3, e/ou https://a.com/b.ts\nC:\\repo";
  const parts = splitPaths(text, f);
  assert.equal(parts.map((p) => (typeof p === "string" ? p : p.raw)).join(""), text);
  assert.deepEqual(parts.flatMap((p) => (typeof p === "string" ? [] : [p.path])), ["C:\\Minha pasta\\a b.txt", "src/x.ts", "C:\\repo"]);
  assert.equal(splitPaths("src/a.ts ".repeat(3000), f).length, 1);
});

test("mensagem grande não trava", () => {
  const time = (md: string) => {
    const t = performance.now();
    render(md);
    return performance.now() - t;
  };
  time("src/a.ts");
  const big = [`${"palavra e/ou outra src/lib/arquivo.ts:12 fim. ".repeat(30)}\n\n`.repeat(70), "a/".repeat(20_000), `C:\\${"a b ".repeat(8000)}`, "x".repeat(60_000), `${"abc/def+gh ".repeat(5000)}`];
  for (const md of big) {
    const ms = time(md);
    assert.ok(ms < 3000, `${md.slice(0, 20)}: ${Math.round(ms)} ms`);
  }
});

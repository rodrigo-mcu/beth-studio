// Caminho de imagem na resposta do agente: o que vira clicável no chat do PC, e para onde aponta.
import { test } from "node:test";
import assert from "node:assert/strict";
import { chatImagePath, chatImageTries, viewerList } from "../src/lib/chatImagePaths.ts";
import { imageName } from "../src/lib/chatImages.ts";
import { decorateCode } from "../src/lib/chatView.ts";
import { renderMarkdownSafe } from "../src/lib/markdownSafe.ts";
import type { PaneLinkCtx } from "../src/lib/localFile.ts";

const WIN: PaneLinkCtx = { paneKind: "powershell", paneCwd: "file://PC/C:/repo/app" };
const WSL: PaneLinkCtx = { paneKind: "wsl", paneWsl: true, paneDistro: "Debian", paneCwd: "file://PC/home/ana/proj" };
const html = (md: string, ctx = WIN) => decorateCode(renderMarkdownSafe(md, { imagePath: (raw) => chatImagePath(raw, ctx) !== null }));
/** os caminhos clicáveis do HTML, como o clique os lê */
const links = (md: string, ctx = WIN) => [...html(md, ctx).matchAll(/data-bc-img="([^"]*)"/g)].map((m) => decodeURIComponent(m[1]));

test("Windows: absoluto, relativo e ~", () => {
  assert.equal(chatImagePath("R:\\Temp\\s\\margem\\1-claro.png", WIN), "R:\\Temp\\s\\margem\\1-claro.png");
  assert.equal(chatImagePath("C:/a/b.JPG", WIN), "C:\\a\\b.JPG");
  assert.equal(chatImagePath("docs/tela.png", WIN), "C:\\repo\\app\\docs\\tela.png");
  assert.equal(chatImagePath("./tela.png", WIN), "C:\\repo\\app\\tela.png");
  assert.equal(chatImagePath("~/tela.png", WIN), "~\\tela.png"); // o Go troca pela pasta do usuário
});

test("WSL: /mnt/c, /mnt/kingston, /home, ~ e relativo", () => {
  assert.equal(chatImagePath("/mnt/c/a/b.png", WSL), "C:\\a\\b.png");
  assert.equal(chatImagePath("/mnt/kingston/tmp/b.png", WSL), "\\\\wsl.localhost\\Debian\\mnt\\kingston\\tmp\\b.png");
  assert.equal(chatImagePath("/home/ana/b.png", WSL), "\\\\wsl.localhost\\Debian\\home\\ana\\b.png");
  assert.equal(chatImagePath("out/b.png", WSL), "\\\\wsl.localhost\\Debian\\home\\ana\\proj\\out\\b.png");
  assert.equal(chatImagePath("~/b.png", WSL), "\\\\wsl.localhost\\Debian\\home\\ana\\b.png"); // a pasta do Linux, não a do Windows
  assert.equal(chatImagePath("~/b.png", { ...WSL, paneCwd: "file://PC/mnt/kingston/x" }), null); // sem saber o usuário, não adivinha
  assert.equal(chatImagePath("/home/ana/b.png", { ...WSL, paneDistro: undefined }), null);
  assert.equal(chatImagePath("/home/ana/b.png", WIN), null);
});

test("espaço no caminho", () => {
  assert.equal(chatImagePath("C:\\Minha pasta\\foto 1.png", WIN), "C:\\Minha pasta\\foto 1.png");
  assert.equal(chatImagePath("/home/ana/minha pasta/foto 1.png", WSL), "\\\\wsl.localhost\\Debian\\home\\ana\\minha pasta\\foto 1.png");
  assert.equal(chatImagePath("Captura de tela.png", WIN), "C:\\repo\\app\\Captura de tela.png");
  for (const cmd of ["cp a.png b.png", "open docs/x.png", "magick x -resize 50% y.png", "C:\\x\\conv.exe C:\\y.png"]) assert.equal(chatImagePath(cmd, WIN), null, cmd);
});

test("rede: só o WSL", () => {
  for (const p of [
    "\\\\servidor\\pasta\\x.png", "//servidor/pasta/x.png", "\\\\10.0.0.9\\c$\\x.png", "\\\\.\\C:\\x.png", "\\\\?\\UNC\\servidor\\p\\x.png",
    "\\\\wsl.localhost@80\\p\\x.png", "\\\\wsl.localhost.mal.com\\p\\x.png", "\\\\wsl$.mal.com\\p\\x.png", "\\/servidor/p/x.png", "/\\servidor\\p\\x.png",
    "file:////servidor/pasta/x.png", "file://%5C%5Cservidor/x.png", "http://site.com/x.png",
  ])
    for (const ctx of [WIN, WSL]) {
      const r = chatImagePath(p, ctx);
      assert.ok(r === null || /^(?:[A-Z]:\\|\\\\wsl\.localhost\\Debian\\)/.test(r), `${p} -> ${r}`);
    }
  for (const p of ["\\\\servidor\\pasta\\x.png", "//servidor/pasta/x.png", "\\\\wsl.localhost@80\\p\\x.png", "file:////servidor/pasta/x.png"]) assert.equal(chatImagePath(p, WIN), null, p);
  // pasta do terminal na rede: o relativo também não abre
  assert.equal(chatImagePath("x.png", { paneCwd: "\\\\servidor\\pasta" }), null);
  assert.equal(chatImagePath("\\\\wsl$\\Debian\\home\\x.png", WIN), "\\\\wsl$\\Debian\\home\\x.png");
});

test("recusa .. e o que não é imagem", () => {
  for (const p of ["../x.png", "C:\\a\\..\\x.png", "/home/ana/../x.png", "file:///C:/a/%2e%2e/x.png", "a.md", "C:\\x.exe", "*.png", ".png", "C:\\a\nb.png", ""]) assert.equal(chatImagePath(p, WSL), null, p);
});

test("relativo que não está na pasta: tenta as de cima, nunca a rede", () => {
  assert.deepEqual(chatImageTries("app/img/x.png", WIN), ["C:\\repo\\app\\app\\img\\x.png", "C:\\repo\\app\\img\\x.png", "C:\\app\\img\\x.png"]);
  assert.deepEqual(chatImageTries("C:\\x.png", WIN), ["C:\\x.png"]);
  assert.deepEqual(chatImageTries("\\\\servidor\\p\\x.png", WIN), []);
});

test("markdown: crase, solto e link", () => {
  assert.deepEqual(links("Veja `R:\\Temp\\s\\margem\\1-claro.png`."), ["R:\\Temp\\s\\margem\\1-claro.png"]);
  assert.deepEqual(links("- `C:\\Minha pasta\\a 1.png`"), ["C:\\Minha pasta\\a 1.png"]);
  assert.deepEqual(links("salvei em C:\\a\\_b_\\1.png, e em (docs/x.webp)."), ["C:\\a\\_b_\\1.png", "docs/x.webp"]);
  assert.deepEqual(links("**C:\\a\\1.png** e /mnt/kingston/a_b_c.png", WSL), ["C:\\a\\1.png", "/mnt/kingston/a_b_c.png"]);
  assert.deepEqual(links("[a tela](C:\\a\\_b\\1.png) e [outra](<C:/minha pasta/2.png>) e [três](docs/minha%20tela.png)"), ["C:\\a\\_b\\1.png", "C:/minha pasta/2.png", "docs/minha tela.png"]);
  assert.deepEqual(links("![a tela](C:\\a\\1.png)"), ["C:\\a\\1.png"]);
});

test("markdown: o texto continua o mesmo, e nada carrega antes do clique", () => {
  const h = html("Veja `C:\\a\\1.png`, C:\\a\\2.png e ![a tela](C:\\a\\3.png)");
  assert.equal(h.replace(/<[^>]+>/g, "").trim(), "Veja C:\\a\\1.png, C:\\a\\2.png e a tela");
  assert.ok(!/<img|local-file|src=/.test(h));
  assert.match(h, /title="Ver imagem"/);
  assert.match(h, /tabindex="0"/);
});

test("markdown: o que não vira clique", () => {
  for (const md of ["```\nC:\\a\\1.png\n```", "    C:\\a\\1.png", "https://site.com/a/x.png", "https://site.com/?u=C:/x.png", "`\\\\servidor\\p\\x.png`", "\\\\servidor\\p\\x.png", "[x](\\\\servidor\\p\\x.png)", "[x](//servidor/p/x.png)", "`C:\\a\\..\\x.png`", "`a.md`"])
    assert.deepEqual(links(md), [], md);
  // dentro de um link de site, quem manda é o site
  assert.deepEqual(links("[`C:\\a\\1.png` e C:\\a\\2.png](https://site.com)"), []);
});

test("markdown: sem imagePath (celular e prévia de arquivo) nada muda", () => {
  assert.equal(renderMarkdownSafe("`C:\\a\\1.png` e docs/x.png"), "<p><code>C:\\a\\1.png</code> e docs/x.png</p>\n");
});

test("markdown: nome de arquivo hostil não sai do atributo", () => {
  const h = html("`C:\\a onclick=x' y.png` e `C:\\a&quot;b.png`");
  assert.equal([...h.matchAll(/data-bc-img="[^"\s<>]*" role="link" tabindex="0" title="Ver imagem"/g)].length, 2);
});

test("lista do visualizador: na ordem da conversa, sem repetir o mesmo caminho", () => {
  const a = { src: "blob:1", path: "C:\\a.png", name: "a.png" };
  const b = { path: "C:\\b.png", name: "b.png" };
  const c = { path: "C:\\c.png", name: "c.png" };
  assert.deepEqual(viewerList([a, b, { ...b }, c], 3), { images: [a, b, c], start: 2 });
  assert.deepEqual(viewerList([a, b, { ...b }, c], 2), { images: [a, b, c], start: 1 });
  // o mesmo arquivo já aberto como miniatura: vale a que já carregou
  assert.deepEqual(viewerList([b, { ...b, src: "blob:2" }], 0), { images: [{ ...b, src: "blob:2" }], start: 0 });
});

test("nome da imagem na barra do visualizador", () => {
  assert.equal(imageName("C:\\a\\1.png"), "1.png");
  assert.equal(imageName("/home/ana/1.png"), "1.png");
});

// PDF, imagem, áudio e vídeo citados no chat do PC: o que ganha botão Abrir e onde ele entra.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { chatImagePath, chatMediaPath, chatMediaTries, mediaKind, mediaUrlKind } from "../src/lib/chatImagePaths.ts";
import { mediaBook, mediaSlots, userMedia } from "../src/lib/chatMediaSlots.ts";
import { decorateCode } from "../src/lib/chatView.ts";
import { renderMarkdownSafe } from "../src/lib/markdownSafe.ts";
import type { PaneLinkCtx } from "../src/lib/localFile.ts";

const WIN: PaneLinkCtx = { paneKind: "powershell", paneCwd: "file://PC/C:/repo/app" };
const WSL: PaneLinkCtx = { paneKind: "other", paneWsl: true, paneDistro: "Ubuntu-24.04", paneCwd: "file://PC/home/ana/proj" };
const html = (md: string, ctx = WIN) => decorateCode(renderMarkdownSafe(md, { media: (raw) => (chatMediaPath(raw, ctx) ? mediaKind(raw) : null) }));
const dom = (md: string, ctx = WIN) => {
  const root = new Window().document.createElement("div");
  root.innerHTML = html(md, ctx);
  return root as unknown as Element;
};
const cited = (md: string, ctx = WIN) => mediaSlots(dom(md, ctx)).map((s) => (s.url ? `url ${s.raw}` : `${s.kind}${s.guess ? "?" : ""} ${s.raw}`));

test("o caso real: PNG e PDF do WSL entre crases, pela distro do terminal", () => {
  const dir = "/mnt/kingston/tmp/claude-1000/s/285849432652/scratchpad/p20388";
  assert.deepEqual(cited(`- **QR do Pix:** \`${dir}/PIX-ETIQUETA-18-86.png\`\n- **DANFE:** \`${dir}/DANFE-NFE-3-PED-20388.pdf\``, WSL), [`image ${dir}/PIX-ETIQUETA-18-86.png`, `pdf ${dir}/DANFE-NFE-3-PED-20388.pdf`]);
  assert.equal(chatMediaPath(`${dir}/a.pdf`, WSL), "\\\\wsl.localhost\\Ubuntu-24.04\\mnt\\kingston\\tmp\\claude-1000\\s\\285849432652\\scratchpad\\p20388\\a.pdf");
});

test("tipos", () => {
  assert.deepEqual(["a.PDF", "a.jpeg", "a.svg", "a.mp3", "a.opus", "a.mp4", "a.mkv"].map(mediaKind), ["pdf", "image", "image", "audio", "audio", "video", "video"]);
  for (const p of ["a.exe", "a.lnk", "a.html", "a.pdf.exe", "a.ps1", "a.pdf ", "pdf", "a.docx", "a.md"]) assert.equal(mediaKind(p), null, p);
  assert.equal(chatImagePath("C:\\a.pdf", WIN), null); // o visualizador continua só com imagem
});

test("Windows com espaço, relativo, link e imagem em markdown", () => {
  assert.deepEqual(cited("`C:\\Minha pasta\\nota 1.pdf` e `docs/v.mp4`"), ["pdf C:\\Minha pasta\\nota 1.pdf", "video docs/v.mp4"]);
  assert.deepEqual(cited("[a nota](C:\\a\\_b\\1.pdf) e [o áudio](<C:/minha pasta/2.mp3>) e ![tela](docs/minha%20tela.png)"), ["pdf C:\\a\\_b\\1.pdf", "audio C:/minha pasta/2.mp3", "image docs/minha tela.png"]);
  assert.deepEqual(chatMediaTries("app/x.pdf", WIN), ["C:\\repo\\app\\app\\x.pdf", "C:\\repo\\app\\x.pdf", "C:\\app\\x.pdf"]);
});

test("solto no texto: sem espaço é certo, com espaço é palpite", () => {
  assert.deepEqual(cited("Salvei em C:\\a\\nota_3.pdf, veja."), ["pdf C:\\a\\nota_3.pdf"]);
  assert.deepEqual(cited("Salvei em C:\\Minha pasta\\nota 1.pdf."), ["pdf? C:\\Minha pasta\\nota 1.pdf"]);
  assert.deepEqual(cited("Mudei C:\\a\\x.go e gerei docs\\y.pdf"), ["pdf docs\\y.pdf"]);
  assert.deepEqual(cited("de C:\\temp para docs/y.pdf"), ["pdf docs/y.pdf"]);
  assert.deepEqual(cited("C:\\a\\1.pdf e C:\\b\\2.mp4"), ["pdf C:\\a\\1.pdf", "video C:\\b\\2.mp4"]);
});

test("endereço da internet: só o botão, nada carrega", () => {
  const md = "Veja https://site.com/a/manual.pdf?v=2, [vídeo](https://site.com/v.mp4), ![foto](https://site.com/f.png), `https://site.com/b.pdf` e https://site.com/pagina";
  assert.deepEqual(cited(md), ["url https://site.com/a/manual.pdf?v=2", "url https://site.com/v.mp4", "url https://site.com/f.png", "url https://site.com/b.pdf"]);
  assert.ok(!/<(img|video|audio|iframe|embed|object)|\ssrc=/.test(html(md)));
  for (const u of ["javascript:alert(1)//a.pdf", "file:///C:/a.pdf", "ftp://x/a.pdf", "https://site.com/a.exe", "https://site.com/?f=a.pdf"]) assert.equal(mediaUrlKind(u), null, u);
});

test("não ganha botão: rede, .., programa, comando e bloco de código", () => {
  for (const md of ["`\\\\servidor\\p\\x.pdf`", "\\\\servidor\\p\\x.pdf", "[x](//servidor/p/x.pdf)", "`C:\\a\\..\\x.pdf`", "`C:\\x.exe`", "`C:\\x.pdf.lnk`", "`C:\\x.html`", "`cp a.pdf b.pdf`", "`ffmpeg -i a.mp4 b.mp3`", "```\nC:\\a\\1.pdf\n```", "[`C:\\a\\1.pdf`](https://site.com)", "`file:////servidor/p/x.pdf`"])
    assert.deepEqual(cited(md), [], md);
});

test("o caminho continua no texto, e nome hostil não vira atributo", () => {
  const root = dom("DANFE: `C:\\a\\n.pdf` e `C:\\a\" onclick=alert(1) b=.pdf` e `C:\\x onerror=y.pdf`");
  assert.ok(root.textContent!.startsWith("DANFE: C:\\a\\n.pdf e "));
  for (const el of root.querySelectorAll("*")) for (const a of el.getAttributeNames()) assert.ok(["class", "title", "data-bc-file", "data-kind"].includes(a), a);
});

test("miniatura: no fim do item, antes da sublista, uma por imagem", () => {
  const root = dom("- QR: `C:\\a.png` e texto\n  - filho\n\nDe novo `C:\\a.png` e `C:\\b.png`.");
  const slots = mediaSlots(root);
  assert.deepEqual(slots.map((s) => !!s.shot), [true, false, true]);
  assert.equal(slots[0].shot!.nextElementSibling?.tagName, "UL");
  assert.equal(slots[2].shot!.parentElement?.tagName, "P");
  assert.equal(slots[0].el.previousElementSibling?.getAttribute("data-bc-img"), encodeURIComponent("C:\\a.png")); // o Abrir da imagem acha o caminho
});

test("mensagem da pessoa: arquivos além das miniaturas que já existem", () => {
  assert.deepEqual(userMedia("veja ![image](C:/tmp/x.png) e C:/tmp/file-1-nota.pdf", WIN), ["C:/tmp/file-1-nota.pdf"]);
  assert.deepEqual(userMedia("![image](/mnt/c/tmp/x.png) /home/ana/foto.png /mnt/c/tmp/v.mp4", WSL), ["/home/ana/foto.png", "/mnt/c/tmp/v.mp4"]);
  assert.deepEqual(userMedia("roda C:\\x.exe e \\\\servidor\\p\\a.pdf", WIN), []);
});

test("respostas guardadas por terminal; manda os candidatos resolvidos", async () => {
  const owner = {};
  const asked: unknown[] = [];
  const ask = async (files: { raw: string; tries: string[] }[]) => {
    asked.push(files);
    return files.map((f) => ({ raw: f.raw, state: "ok" as const, path: f.tries[0] }));
  };
  const book = mediaBook(owner, WSL, ask);
  assert.equal(mediaBook(owner, { ...WSL }, ask), book);
  assert.notEqual(mediaBook(owner, WIN, ask), book);
  book.want(["/tmp/a.pdf"]);
  await new Promise((r) => setTimeout(r, 5));
  book.want(["/tmp/a.pdf"]);
  assert.deepEqual(asked, [[{ raw: "/tmp/a.pdf", tries: ["\\\\wsl.localhost\\Ubuntu-24.04\\tmp\\a.pdf"] }]]);
  assert.equal((book.get("/tmp/a.pdf") as { path?: string }).path, "\\\\wsl.localhost\\Ubuntu-24.04\\tmp\\a.pdf");
});

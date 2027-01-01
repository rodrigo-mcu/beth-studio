// "O que abrir nesta aba" com o componente de verdade: no estilo original a caixa do ícone fica
// escondida (index.css), então um nome dentro dela some da tela.
import { after, before, test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { Window } from "happy-dom";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer, type ViteDevServer } from "vite";

const LONG = "PowerShell 7+ (perfil do cliente com um nome bem comprido)";
let vite: ViteDevServer;
let doc: Window["document"];

before(async () => {
  vite = await createServer({ configFile: false, logLevel: "error", appType: "custom", esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, hmr: false, watch: null }, css: { postcss: {} }, resolve: { alias: { "@": new URL("../src", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1") } } });
  const { EmptyTabBoard } = await vite.ssrLoadModule("/src/components/EmptyTabBoard.tsx");
  const noop = () => undefined;
  const win = new Window();
  doc = win.document;
  doc.body.innerHTML = renderToStaticMarkup(
    createElement(EmptyTabBoard, {
      conn: { requestShells: noop },
      shells: [{ id: "cmd", label: "cmd.exe" }, { id: "wsl.default", label: "WSL" }, { id: "pwsh", label: LONG }],
      panes: [{ pane_id: 3, title: "site da loja", kind: "cmd", kind_label: "cmd" }],
      readOnly: false, dragging: false, onDrop: noop, onOpen: noop, onSpawn: noop, onOpenTools: noop,
    }),
  );
});
after(() => vite.close());

test("aba vazia: o nome de cada cartão fica fora da caixa do ícone", () => {
  const cards = [...doc.querySelectorAll(".bt-settings-choice")];
  for (const card of cards) for (const icon of [...card.querySelectorAll(".bt-settings-choice__icon")]) icon.remove(); // o que o estilo original faz
  const names = cards.map((c) => c.querySelector(".bt-settings-choice__title")?.textContent);
  for (const n of ["cmd.exe", "WSL", LONG, "SSH…", "Serial…", "site da loja"]) assert.ok(names.includes(n), `falta "${n}" em ${JSON.stringify(names)}`);
});

test("aba vazia: cartão é botão, sem a bolinha de opção do estilo original", () => {
  assert.equal(doc.querySelectorAll(".bt-settings-choice:not(.bt-settings-choice--action)").length, 0);
  const css = readFileSync(new URL("../src/index.css", import.meta.url), "utf8");
  assert.match(css, /html\.bt-style-original \.bt-settings-choice--action::before \{\s*display: none;/);
  assert.match(css, /html\.bt-style-original \.bt-settings-choice::before \{\s*content: "";/); // as opções continuam com ela
});

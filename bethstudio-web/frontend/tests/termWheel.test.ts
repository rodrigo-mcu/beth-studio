import { test } from "node:test";
import assert from "node:assert/strict";
import { wheelGoesToApp } from "../src/lib/termWheel.ts";

test("TUI em tela cheia com mouse ligado e sem histórico: a roda vai para o programa", () => {
  assert.equal(wheelGoesToApp({ tracking: true, scrollback: 0 }), true);
});

test("com histórico no host a roda continua rolando o histórico", () => {
  assert.equal(wheelGoesToApp({ tracking: true, scrollback: 500 }), false);
});

test("sem rastreamento de mouse a roda rola o histórico, como sempre", () => {
  assert.equal(wheelGoesToApp({ tracking: false, scrollback: 0 }), false);
  assert.equal(wheelGoesToApp({ tracking: false, scrollback: 500 }), false);
});

import { readFileSync } from "node:fs";
import { ownsWheel } from "../src/lib/termWheel.ts";

test("ownsWheel: alvo dentro de [data-own-wheel] não vai ao terminal", () => {
  assert.equal(ownsWheel({ closest: (s) => (s === "[data-own-wheel]" ? {} : null) }), true);
  assert.equal(ownsWheel({ closest: () => null }), false);
  assert.equal(ownsWheel(null), false);
});
test("a raiz do chat marca data-own-wheel e o terminal usa ownsWheel (a roda rola a conversa)", () => {
  const chat = readFileSync(new URL("../src/components/ChatView.tsx", import.meta.url), "utf8");
  assert.match(chat, /className=\{cn\("bc-root", className\)\}[^>]*data-own-wheel/);
  const term = readFileSync(new URL("../src/components/TerminalView.tsx", import.meta.url), "utf8");
  assert.match(term, /ownsWheel\(e\.target as Element \| null\)/);
});

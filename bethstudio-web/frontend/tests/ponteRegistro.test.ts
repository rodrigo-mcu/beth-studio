import { test } from "node:test";
import assert from "node:assert/strict";
import { isPonteRegView, ponteRegKey, ponteRegText, ponteSideLabel } from "../src/lib/ponteRegistro.ts";

test("reconhece a resposta de /api/ponte/registro", () => {
  assert.equal(isPonteRegView({ enabled: true, problems: [] }), true);
  assert.equal(isPonteRegView({ enabled: true }), false);
  assert.equal(isPonteRegView(null), false);
});

test("diz o lado e o problema", () => {
  assert.equal(ponteSideLabel({ target: "windows" }), "Claude no Windows");
  assert.equal(ponteSideLabel({ target: "wsl", distro: "Debian" }), "Claude no WSL (Debian)");
  const p = { target: "wsl" as const, distro: "Debian", problem: 'o lançador foi gravado com as variáveis vazias (exec "")' };
  assert.match(ponteRegText(p), /Claude no WSL \(Debian\)/);
  assert.ok(ponteRegText(p).includes('exec ""'));
});

test("Agora não vale só para o mesmo problema", () => {
  const a = { target: "wsl" as const, distro: "Debian", problem: "x" };
  assert.notEqual(ponteRegKey(a), ponteRegKey({ ...a, problem: "y" }));
  assert.notEqual(ponteRegKey(a), ponteRegKey({ ...a, distro: "Ubuntu" }));
});

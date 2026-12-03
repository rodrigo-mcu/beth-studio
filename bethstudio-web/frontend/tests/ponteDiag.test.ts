import { test } from "node:test";
import assert from "node:assert/strict";
import {
  isPonteDiagView,
  ponteDiagFixAll,
  ponteDiagFixLabel,
  ponteDiagFixRequest,
  ponteDiagFolder,
  ponteDiagProblems,
  ponteDiagTone,
  ponteDiagWho,
  type PonteDiagItem,
  type PonteDiagView,
} from "../src/lib/ponteDiag.ts";

const item = (o: Partial<PonteDiagItem>): PonteDiagItem => ({ pane: 1, side: "windows", tool: "claude", ok: false, code: "mcp_not_connected", reason: "x", ...o });

test("reconhece a resposta de /api/ponte/diagnostico", () => {
  assert.equal(isPonteDiagView({ enabled: true, total: 0, connected: 0, summary: "Ponte: x", items: [] }), true);
  assert.equal(isPonteDiagView({ enabled: true, items: [] }), false);
  assert.equal(isPonteDiagView(null), false);
});

test("quem e a pasta", () => {
  assert.equal(ponteDiagWho({ tool: "grok", side: "wsl", distro: "Debian" }), "Grok no WSL (Debian)");
  assert.equal(ponteDiagWho({ tool: "claude", side: "windows" }), "Claude no Windows");
  assert.equal(ponteDiagFolder("C:\\repo\\beth\\"), "beth");
  assert.equal(ponteDiagFolder("/home/u/x"), "x");
  assert.equal(ponteDiagFolder(undefined), "");
});

test("botão de cada problema", () => {
  assert.equal(ponteDiagFixLabel({ fix: "setup", code: "reg_broken" }), "Registrar de novo");
  assert.equal(ponteDiagFixLabel({ fix: "setup", code: "reg_missing" }), "Registrar");
  assert.equal(ponteDiagFixLabel({ fix: "firewall", code: "hub_unreachable" }), "Liberar no firewall");
  assert.equal(ponteDiagFixLabel({ fix: "", code: "mcp_not_connected" }), "");
  // Claude: sem "tool" (o cartão do Claude); outras ferramentas: com
  assert.deepEqual(ponteDiagFixRequest(item({ fix: "setup", side: "wsl", distro: "Debian" })), {
    path: "/api/ponte/setup",
    body: { target: "wsl", distro: "Debian", action: "add" },
  });
  assert.deepEqual(ponteDiagFixRequest(item({ fix: "setup", tool: "grok", side: "wsl", distro: "Debian" }))?.body.tool, "grok");
  assert.deepEqual(ponteDiagFixRequest(item({ fix: "firewall", side: "wsl", distro: "Debian" })), {
    path: "/api/ponte/wsl-linux",
    body: { action: "firewall", distro: "Debian" },
  });
  assert.equal(ponteDiagFixRequest(item({ fix: "" })), null);
});

test("tom do resumo e o que aparece", () => {
  const v: PonteDiagView = {
    enabled: true,
    total: 3,
    connected: 2,
    summary: "Ponte: 2 de 3 agentes conectados",
    items: [item({ pane: 1 }), item({ pane: 2, ok: true, code: "ok" }), item({ pane: 3, ok: true, code: "old_version" })],
  };
  assert.equal(ponteDiagTone(v), "warn");
  assert.deepEqual(
    ponteDiagProblems(v).map((i) => i.pane),
    [1, 3],
  );
  assert.equal(ponteDiagTone({ ...v, connected: 3 }), "ok");
  assert.equal(ponteDiagTone({ ...v, total: 0, connected: 0 }), "muted");
  assert.equal(ponteDiagTone({ ...v, connected: 3, notes: ["porta fechada"] }), "warn");
});

test("Registrar tudo: um passo por ferramenta e lado, hook junto do Claude, sem firewall", () => {
  const v: PonteDiagView = {
    enabled: true,
    total: 6,
    connected: 1,
    summary: "Ponte: 1 de 6",
    items: [
      item({ pane: 1, side: "wsl", distro: "Debian", tool: "claude", code: "reg_old", fix: "setup" }),
      item({ pane: 2, side: "wsl", distro: "Debian", tool: "claude", code: "reg_old", fix: "setup" }),
      item({ pane: 3, side: "wsl", distro: "Debian", tool: "grok", code: "reg_missing", fix: "setup" }),
      item({ pane: 4, side: "wsl", distro: "Debian", tool: "claude", code: "wsl_port", fix: "firewall" }),
      item({ pane: 5, side: "windows", tool: "claude", code: "old_client", fix: "" }),
      item({ pane: 6, side: "windows", tool: "claude", ok: true, code: "ok" }),
    ],
  };
  const steps = ponteDiagFixAll(v);
  assert.deepEqual(
    steps.map((s) => [s.body.tool ?? "claude", s.body.target, s.body.action, !!s.hookIfOn]),
    [
      ["claude", "wsl", "add", false],
      ["claude", "wsl", "hook-add", true],
      ["grok", "wsl", "add", false],
    ],
  );
  assert.equal(steps[0].body.distro, "Debian");
});

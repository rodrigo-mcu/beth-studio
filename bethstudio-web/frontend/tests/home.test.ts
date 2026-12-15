import { test } from "node:test";
import assert from "node:assert/strict";
import {
  agentRows,
  agoText,
  commitLevel,
  homeOnStart,
  procLevel,
  setHomeOnStart,
  statusCounts,
  terminalBreakdown,
  toolName,
  HOME_ON_START_KEY,
  type HomeView,
} from "../src/lib/home.ts";
import { shortcutCatalog } from "../src/lib/shortcut.ts";
import type { PaneInfo } from "../src/lib/types.ts";

const LIM: HomeView["limits"] = {
  procs_warn: 550,
  consoles_warn: 100,
  procs_urgent: 650,
  consoles_urgent: 120,
  crash_procs: 676,
  crash_consoles: 122,
  commit_warn_pct: 85,
};

function pane(id: number, extra: Partial<PaneInfo> = {}): PaneInfo {
  return {
    window_id: 0,
    tab_id: 0,
    pane_id: id,
    workspace: "",
    size: { rows: 24, cols: 80, pixel_width: 0, pixel_height: 0, dpi: 96 },
    title: `t${id}`,
    cwd: "",
    cursor_x: 0,
    cursor_y: 0,
    tab_title: "",
    window_title: "",
    is_active: false,
    is_zoomed: false,
    ...extra,
  } as PaneInfo;
}

test("início: processos e consoles nas faixas dos avisos do Studio", () => {
  assert.equal(procLevel(500, 80, LIM), "ok");
  assert.equal(procLevel(560, 80, LIM), "warn");
  assert.equal(procLevel(500, 101, LIM), "warn");
  assert.equal(procLevel(651, 80, LIM), "err");
  assert.equal(procLevel(603, 135, LIM), "err"); // 15/12: consoles acima do travamento de 29/11
});

test("início: memória comprometida", () => {
  assert.equal(commitLevel(40, 80, 85), "ok");
  assert.equal(commitLevel(70, 80, 85), "warn");
  assert.equal(commitLevel(79, 80, 85), "err");
  assert.equal(commitLevel(10, 0, 85), "ok");
});

test("início: terminais por lugar e por ferramenta, shell por último", () => {
  const ps = [
    pane(1, { kind: "wsl", agent_name: "claude" }),
    pane(2, { kind: "wsl", agent_name: "claude" }),
    pane(3, { kind: "powershell", agent_name: "codex" }),
    pane(4, { kind: "cmd" }),
    pane(5, { kind: "other", wsl: true }),
  ];
  const b = terminalBreakdown(ps);
  assert.equal(b.windows, 2);
  assert.equal(b.wsl, 3);
  assert.deepEqual(b.byTool, [
    { tool: "claude", n: 2 },
    { tool: "codex", n: 1 },
    { tool: "shell", n: 2 },
  ]);
  assert.equal(toolName("claude"), "Claude");
  assert.equal(toolName(""), "Shell");
});

test("início: agentes esperando primeiro, depois trabalhando, parados e hibernados", () => {
  const ps = [
    pane(1, { agent_name: "claude", title: "Claude Code" }),
    pane(2, { agent_name: "claude", title: "⠂ Claude Code" }),
    pane(3, { agent_name: "codex", title: "codex" }),
    pane(4, { agent_name: "claude", title: "x" }),
    pane(5, { title: "bash" }), // shell sem agente: fora da lista
  ];
  const rows = agentRows(ps, { 3: { reason: "permission" } }, { "4": { state: "hibernado" } });
  assert.deepEqual(
    rows.map((r) => [r.pane, r.status]),
    [
      [3, "esperando"],
      [2, "trabalhando"],
      [1, "parado"],
      [4, "hibernado"],
    ],
  );
  assert.deepEqual(statusCounts(rows), { esperando: 1, trabalhando: 1, parado: 1, hibernado: 1 });
});

test("início: tempo relativo", () => {
  const now = Date.parse("2026-12-15T12:00:00Z");
  assert.equal(agoText("2026-12-15T11:59:30Z", now), "agora");
  assert.equal(agoText("2026-12-15T11:55:00Z", now), "há 5 min");
  assert.equal(agoText("2026-12-15T09:00:00Z", now), "há 3 h");
  assert.equal(agoText(undefined, now), "");
  assert.equal(agoText("lixo", now), "");
});

test("início: abrir com o Studio é opção desligada por padrão", () => {
  const m = new Map<string, string>();
  const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
  assert.equal(homeOnStart(st), false);
  setHomeOnStart(true, st);
  assert.equal(m.get(HOME_ON_START_KEY), "1");
  assert.equal(homeOnStart(st), true);
  setHomeOnStart(false, st);
  assert.equal(homeOnStart(st), false);
});

test("início: o atalho está no catálogo e não repete outro", () => {
  const cat = shortcutCatalog();
  const home = cat.find((s) => s.id === "home");
  assert.ok(home);
  assert.equal(home.def(), "ctrl+shift+h");
  const defs = cat.map((s) => s.def());
  assert.equal(new Set(defs).size, defs.length);
});

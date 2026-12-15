import { test } from "node:test";
import assert from "node:assert/strict";
import * as L from "../src/lib/layout.ts";
import type { PaneInfo } from "../src/lib/types.ts";
import {
  agentCounts,
  defaultLayout,
  defaultList,
  fmtUptime,
  folderOf,
  gridTree,
  keepAlive,
  layoutIsEmpty,
  loosePanes,
  openLoose,
  restoreSummary,
  restoreTabs,
  addRestoredTabs,
  applyStartTabsRequest,
  inTabs,
  uniqueTabName,
  startTabName,
  terminalCounts,
  type StartLayout,
  type StartView,
} from "../src/lib/startPage.ts";

const pane = (id: number, p: Partial<PaneInfo> = {}): PaneInfo =>
  ({
    window_id: id,
    tab_id: id,
    pane_id: id,
    workspace: "default",
    size: { rows: 24, cols: 80, pixel_width: 0, pixel_height: 0, dpi: 0 },
    title: `t${id}`,
    cwd: "",
    cursor_x: 0,
    cursor_y: 0,
    tab_title: "",
    window_title: "",
    is_active: false,
    is_zoomed: false,
    ...p,
  }) as PaneInfo;

const leafAt = (pane: number, title = ""): L.LeafNode => ({ type: "leaf", pane, title });

// O caso de 2026-12-04: 7 abas de um terminal cada, todas achadas pelo mapa era→agora.
const seven: StartLayout = {
  id: "backup:x",
  source: "copia",
  saved_at: "2026-12-04T13:46:04Z",
  host_id: "77300@1",
  terminals: 8,
  found: 7,
  tabs: [
    { id: "a", name: "COORDENADOR", root: leafAt(7, "✳ COORDENADOR"), leaves: [{ old: 1, pane: 7, title: "✳ COORDENADOR", how: "restaurado" }] },
    { id: "b", name: "", root: leafAt(8, "✳ VIDEO-IA"), leaves: [{ old: 2, pane: 8, title: "✳ VIDEO-IA", how: "restaurado" }] },
    {
      id: "c",
      name: "",
      root: { type: "split", dir: "row", sizes: [0.5, 0.5], children: [leafAt(6, "✳ ERP"), { type: "leaf", pane: 99, gone: true }] },
      leaves: [
        { old: 16, pane: 6, title: "✳ ERP" },
        { old: 99, pane: -1, title: "✳ SUMIU" },
      ],
    },
  ],
};

test("layoutIsEmpty: só aba vazia ou terminal encerrado conta como vazio", () => {
  assert.equal(layoutIsEmpty(L.emptyLayout()), true);
  const gone: L.Layout = { tabs: [{ id: "x", name: "", root: { type: "leaf", pane: 3, gone: true } }], active: "x" };
  assert.equal(layoutIsEmpty(gone), true);
  assert.equal(layoutIsEmpty(L.addTab(L.emptyLayout(), "", 1)), false);
});

test("keepAlive tira o que falta e colapsa o split", () => {
  const r = keepAlive(seven.tabs[2].root, new Set([6]));
  assert.deepEqual(r, { type: "leaf", pane: 6, title: "✳ ERP", cwd: undefined, tool: undefined });
  assert.equal(keepAlive(seven.tabs[2].root, new Set()), null);
});

test("restoreTabs troca a aba vazia pelas abas escolhidas e tira o terminal da aba onde estava", () => {
  let cur = L.emptyLayout();
  cur = L.addTab(cur, "solto", 8); // o 8 já está numa aba
  const r = restoreTabs(cur, seven, new Set(["a", "b", "c"]), new Set([6, 7, 8]));
  assert.equal(r.tabs, 3);
  assert.equal(r.panes, 3);
  const names = r.layout.tabs.map((t) => t.name);
  assert.deepEqual(names, ["COORDENADOR", "", ""], "a aba vazia e a que ficou sem o 8 somem");
  assert.equal(r.layout.active, r.layout.tabs[0].id);
  assert.deepEqual([...L.livePanes(r.layout)].sort(), [6, 7, 8]);
});

test("restoreTabs só com as abas marcadas e nada quando nenhum terminal está vivo", () => {
  const cur = L.emptyLayout();
  const r = restoreTabs(cur, seven, new Set(["b"]), new Set([6, 7, 8]));
  assert.equal(r.layout.tabs.length, 1);
  assert.equal(r.tabs, 1);
  const none = restoreTabs(cur, seven, new Set(["a"]), new Set());
  assert.equal(none.layout, cur);
  assert.equal(none.tabs, 0);
});

test("defaultLayout escolhe a que acha mais terminais; defaultList prefere o mesmo host", () => {
  const v: StartView = {
    layouts: [{ ...seven, id: "novo", found: 3 }, seven],
    lists: [
      { id: "x", label: "", saved_at: "", host_id: "outro", total: 9, missing: [{ pane_id: 1, kind: "cmd" }, { pane_id: 2, kind: "cmd" }] },
      { id: "y", label: "", saved_at: "", host_id: "77300@1", total: 3, missing: [{ pane_id: 99, kind: "wsl" }] },
      { id: "z", label: "", saved_at: "", host_id: "77300@1", total: 3, missing: [] },
    ],
    stats: { host_id: "h", restoring: false, restore_log: [] },
  };
  assert.equal(defaultLayout(v)?.id, "backup:x");
  assert.equal(defaultList(v, seven)?.id, "y");
  assert.equal(defaultList(v, null)?.id, "x");
  assert.equal(defaultLayout({ ...v, layouts: [] }), null);
});

test("loosePanes e openLoose numa aba (em grade, até 12 por aba)", () => {
  const cur = L.addTab(L.emptyLayout(), "", 1);
  const panes = Array.from({ length: 15 }, (_, i) => pane(i + 1));
  const loose = loosePanes(cur, panes);
  assert.equal(loose.length, 14);
  const r = openLoose(cur, loose, "one");
  assert.equal(r.placed, 14);
  assert.equal(r.left, 0);
  assert.equal(r.tabs, 2);
  const counts = r.layout.tabs.map((t) => L.countLeaves(t.root));
  assert.deepEqual(counts, [1, 12, 2]);
  assert.deepEqual(r.layout.tabs.slice(1).map((t) => t.name), ["Terminais 1", "Terminais 2"]);
});

test("openLoose por pasta: uma aba por pasta, a maior primeiro, com o nome da pasta", () => {
  const panes = [
    pane(1, { cwd: "file://pc/mnt/kingston/mcu/repo/mobi-server/" }),
    pane(2, { cwd: "file://pc/mnt/kingston/mcu/repo/mobi-server/" }),
    pane(3, { cwd: "file:///C:/mcu/repo/agents-skills/" }),
    pane(4, { cwd: "" }),
  ];
  const r = openLoose(L.emptyLayout(), panes, "folder");
  assert.equal(r.placed, 4);
  assert.deepEqual(
    r.layout.tabs.map((t) => t.name),
    ["mobi-server", "agents-skills", "Sem pasta"],
  );
  assert.equal(folderOf(panes[2]).name, "agents-skills");
});

test("openLoose respeita o limite de 30 abas", () => {
  const panes = Array.from({ length: 40 }, (_, i) => pane(i, { cwd: `file:///C:/p${i}/` }));
  const r = openLoose(L.emptyLayout(), panes, "folder");
  assert.equal(r.layout.tabs.length, 30);
  assert.equal(r.left, 10);
});

test("gridTree monta linhas quase quadradas", () => {
  assert.equal(gridTree([]), null);
  assert.deepEqual(gridTree([5]), { type: "leaf", pane: 5 });
  const g = gridTree([1, 2, 3, 4, 5]) as L.SplitNode;
  assert.equal(g.dir, "col");
  assert.equal(g.children.length, 2);
  assert.equal(L.countLeaves(g), 5);
});

test("resumo: terminais por tipo, agentes e tempos", () => {
  const panes = [pane(1, { kind: "wsl", agent_name: "claude" }), pane(2, { kind: "powershell" }), pane(3, { kind: "ssh" }), pane(4, { kind: "wsl" })];
  assert.deepEqual(terminalCounts(panes), { total: 4, windows: 1, wsl: 2, other: 1 });
  assert.deepEqual(agentCounts(panes, { 1: {}, 77: {} }), { running: 1, waiting: 1 });
  assert.equal(fmtUptime(45 * 60), "45 min");
  assert.equal(fmtUptime(3 * 3600 + 5 * 60), "3 h 05 min");
  assert.equal(fmtUptime(2 * 86400 + 4 * 3600), "2 dias 4 h");
  assert.equal(fmtUptime(undefined), "—");
  assert.equal(restoreSummary(7, 7, 0), "7 abas, 7 terminais");
  assert.equal(restoreSummary(1, 1, 2), "1 aba, 1 terminal (2 serão recriados antes)");
  assert.equal(startTabName(seven.tabs[1], 1), "VIDEO-IA");
  assert.equal(startTabName(seven.tabs[0], 0), "COORDENADOR");
});

test("addRestoredTabs soma as abas sem tirar nem renomear as de agora", () => {
  let cur = L.addTab(L.emptyLayout(), "ATUAL", 50);
  cur = L.addTab(cur, "COORDENADOR", 51);
  const before = cur.tabs.map((t) => ({ id: t.id, name: t.name }));
  const r = addRestoredTabs(cur, seven, new Set(["a", "b", "c"]), new Set([6, 7, 8, 50, 51]));
  assert.equal(r.tabs, 3);
  assert.equal(r.panes, 3);
  assert.deepEqual(r.layout.tabs.slice(0, before.length).map((t) => ({ id: t.id, name: t.name })), before);
  assert.deepEqual(r.layout.tabs.slice(before.length).map((t) => t.name), ["COORDENADOR (2)", "", ""]);
  assert.equal(r.layout.active, r.layout.tabs[before.length].id);
});

test("addRestoredTabs não duplica terminal que já está numa aba e pula a aba que ficaria vazia", () => {
  const cur = L.addTab(L.emptyLayout(), "x", 8); // o 8 (VIDEO-IA) já está numa aba
  const r = addRestoredTabs(cur, seven, new Set(["a", "b", "c"]), new Set([6, 7, 8]));
  assert.equal(r.tabs, 2);
  assert.equal(r.skipped, 1);
  assert.deepEqual([...L.livePanes(r.layout)].sort(), [6, 7, 8]);
  assert.equal(L.findPane(r.layout, 8)?.tabId, L.findPane(cur, 8)?.tabId, "o 8 continua onde estava");
  const none = addRestoredTabs(cur, seven, new Set(["b"]), new Set([8]));
  assert.equal(none.layout, cur);
  assert.equal(none.tabs, 0);
  assert.equal(none.skipped, 1);
});

test("addRestoredTabs: aba parcialmente em uso entra só com o que sobra; marcar já-em-aba", () => {
  const two: StartLayout = {
    ...seven,
    tabs: [{ id: "s", name: "DUPLA", root: { type: "split", dir: "row", sizes: [0.5, 0.5], children: [leafAt(6), leafAt(7)] }, leaves: [] }],
  };
  const cur = L.addTab(L.emptyLayout(), "x", 6);
  const r = addRestoredTabs(cur, two, new Set(["s"]), new Set([6, 7]));
  assert.equal(r.panes, 1);
  assert.equal(r.skipped, 1);
  assert.equal(L.countLeaves(r.layout.tabs[1].root), 1);
  assert.deepEqual([...inTabs(cur, two.tabs[0])], [6]);
});

test("uniqueTabName põe sufixo sem diferenciar maiúscula", () => {
  assert.equal(uniqueTabName("erp", ["ERP"]), "erp (2)");
  assert.equal(uniqueTabName("ERP", ["ERP", "ERP (2)"]), "ERP (3)");
  assert.equal(uniqueTabName("", ["ERP"]), "");
  assert.equal(uniqueTabName("A", ["B"]), "A");
});

test("applyStartTabsRequest (comando restaurar abas): todas as abas sem lista, só as pedidas com lista, erros claros", () => {
  const v: StartView = { layouts: [seven], lists: [], stats: { host_id: "h", restoring: false, restore_log: [] } };
  const cur = L.addTab(L.emptyLayout(), "ATUAL", 50);
  const all = applyStartTabsRequest(cur, v, seven.id, [], new Set([6, 7, 8, 50]));
  assert.equal(all.tabs, 3);
  assert.ok(all.layout);
  const one = applyStartTabsRequest(cur, v, seven.id, ["a"], new Set([6, 7, 8, 50]));
  assert.equal(one.tabs, 1);
  assert.match(applyStartTabsRequest(cur, v, "nao-existe", [], new Set()).error ?? "", /não está mais na lista/);
  assert.match(applyStartTabsRequest(cur, v, seven.id, [], new Set()).error ?? "", /nenhum terminal/);
  const busy = all.layout!;
  assert.match(applyStartTabsRequest(busy, v, seven.id, [], new Set([6, 7, 8, 50])).error ?? "", /já estão em abas/);
});

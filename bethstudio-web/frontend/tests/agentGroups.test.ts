import { test } from "node:test";
import assert from "node:assert/strict";
import { bridgeMark, canOpen, coordinatorChoices, fetchGroups, groupAction, groupCounts, groupSummary, groupTree, guestChoices, pollEvery, type AgentGroup, type AgentState, type GroupMember } from "../src/lib/agentGroups.ts";

const m = (id: string, state: AgentState, coordinator?: string): GroupMember => ({ id, name: id.toUpperCase(), side: "windows", cwd: "C:\\x", state, coordinator, pane: -1 });
const g = (...members: GroupMember[]): AgentGroup => ({ id: "g1", name: "G", members });

test("contagens: só as situações que existem, no singular e no plural", () => {
  assert.deepEqual(
    groupCounts(g(m("a", "fechado"), m("b", "fechado"), m("c", "trabalhando"), m("d", "parado"))).map((c) => c.text),
    ["1 trabalhando", "1 parado", "2 fechados"],
  );
});

test("resumo: o que Abrir grupo vai fazer", () => {
  const all = groupSummary(g(m("a", "fechado"), m("b", "fechado")));
  assert.equal(all.callout, "“Abrir grupo” retoma as 2 conversas de onde pararam.");
  assert.deepEqual([all.closed, all.allClosed], [2, true]);
  assert.equal(groupSummary(g(m("a", "fechado"))).callout, "“Abrir grupo” retoma a conversa de onde parou.");
  const some = groupSummary(g(m("a", "fechado"), m("b", "parado")));
  assert.deepEqual([some.closed, some.allClosed, some.callout], [1, false, ""]);
  assert.equal(groupSummary(g(m("a", "esperando"), m("b", "parado"))).callout, "A espera sua resposta.");
  assert.equal(groupSummary(g(m("a", "abrindo"), m("b", "falhou"))).opening, true);
  assert.match(groupSummary(g(m("a", "falhou"), m("b", "parado"))).callout, /^1 agente não abriu/);
  assert.deepEqual([groupSummary(g()).allClosed, groupSummary(g()).callout], [false, ""]);
});

test("só abre quem está fechado ou falhou", () => {
  assert.deepEqual((["fechado", "falhou", "abrindo", "hibernado", "aberto", "parado"] as AgentState[]).map((s) => canOpen(m("a", s))), [true, true, false, false, false, false]);
});

test("coordenador: nem ele mesmo, nem quem está abaixo dele", () => {
  const grp = g(m("a", "parado"), m("b", "parado", "a"), m("c", "parado", "b"), m("d", "parado"));
  assert.deepEqual(coordinatorChoices(grp, "a").map((x) => x.id), ["d"]);
  assert.deepEqual(coordinatorChoices(grp, "c").map((x) => x.id), ["a", "b", "d"]);
});

test("desenho: nada sem coordenador; senão, um nível por degrau", () => {
  assert.deepEqual(groupTree(g(m("a", "parado"), m("b", "parado"))), []);
  const t = groupTree(g(m("b", "parado", "a"), m("a", "parado"), m("c", "parado", "b")));
  assert.deepEqual(t.map((n) => [n.id, n.y]), [["b", 0.5], ["a", 0], ["c", 1]]);
  assert.deepEqual(t[0].parent, { x: t[1].x, y: 0 });
});

test("atualiza mais rápido só enquanto abre", () => {
  assert.equal(pollEvery(null), 5000);
  assert.equal(pollEvery([g(m("a", "parado"))]), 5000);
  assert.equal(pollEvery([g(m("a", "abrindo"))]), 1500);
});

test("pedidos: caminho, corpo e erro do Studio", async () => {
  const calls: unknown[] = [];
  const conn = (answer: unknown) => ({
    api: async <T>(path: string, body?: unknown) => {
      calls.push([path, body]);
      return answer as T;
    },
  });
  assert.deepEqual(await fetchGroups(conn({ groups: [] })), []);
  await groupAction(conn({ ok: true }), "abrir", { group: "g1" });
  assert.deepEqual(calls, [["/api/agent-groups", undefined], ["/api/agent-groups/abrir", { group: "g1" }]]);
  await assert.rejects(groupAction(conn({ ok: false, error: "já há um grupo com esse nome" }), "criar", { name: "x" }), /já há um grupo/);
});

test("ponte só no grupo: marca e quem dá para liberar", () => {
  const grp = { ...g(m("a", "parado")), guests: [{ id: "l1", name: "K", side: "wsl", cwd: "/k", pane: 4 }] };
  assert.equal(bridgeMark(grp), "");
  assert.equal(bridgeMark({ ...grp, bridge_only: true }), "Ponte só no grupo, mais 1 de fora");
  assert.equal(bridgeMark({ ...g(), bridge_only: true }), "Ponte só no grupo");
  const open = [2, 4, 5].map((pane) => ({ pane, name: "x", side: "wsl", cwd: "/", group: pane === 2 ? "g1" : pane === 5 ? "g2" : undefined }));
  assert.deepEqual(guestChoices(grp, open).map((a) => a.pane), [5]);
});

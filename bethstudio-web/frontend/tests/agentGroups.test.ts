import { test } from "node:test";
import assert from "node:assert/strict";
import { bridgeMark, canOpen, coordinatorChoices, fetchGroups, escStack, findAgents, folderName, groupAction, groupCounts, groupDrawing, groupSummary, groupTree, guestChoices, nameInGroup, openNewAgent, pickedFolder, pollEvery, shortPath, stateHelp, stateTone, trapTab, type AgentGroup, type AgentState, type GroupMember, type NewPlace } from "../src/lib/agentGroups.ts";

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
  assert.match(groupSummary(g(m("a", "falhou"), m("b", "parado"))).callout, /^1 agente não abriu.*abaixo/);
  assert.equal(groupSummary(g(m("a", "falhou"))).failed, true);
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
  assert.equal(groupDrawing(g(m("a", "parado"), m("b", "parado"))), null);
  const t = groupTree(g(m("b", "parado", "a"), m("a", "parado"), m("c", "parado", "b")));
  assert.deepEqual(t.nodes.map((n) => [n.id, n.y, n.parent]), [["c", 2, "b"], ["b", 1, "a"], ["a", 0, undefined]]);
  assert.deepEqual([t.columns, t.levels], [1, 3]);
});

test("desenho: cada um sob quem o coordena, sem linhas cruzadas", () => {
  // coordenados fora de ordem no cadastro: antes, as linhas se cruzavam
  const grp = g(m("r", "parado"), m("a", "parado", "r"), m("b", "parado", "r"), m("b1", "parado", "b"), m("a1", "parado", "a"), m("b2", "parado", "b"), m("a2", "parado", "a"));
  const x = new Map(groupTree(grp).nodes.map((n) => [n.id, n.x]));
  assert.deepEqual(["a1", "a2", "b1", "b2"].map((id) => x.get(id)), [0.5, 1.5, 2.5, 3.5]);
  assert.deepEqual([x.get("a"), x.get("b"), x.get("r")], [1, 3, 2]);
  for (const l of groupDrawing(grp)!.lines) assert.match(l.d, /^M[\d.]+ [\d.]+V[\d.]+H[\d.]+V[\d.]+$/);
});

test("desenho: 12 agentes, muitos lado a lado e cadeia funda cabem no cartão", () => {
  const flat = g(m("r", "parado"), ...Array.from({ length: 11 }, (_, i) => m(`f${i}`, "fechado", "r")));
  const deep = g(...Array.from({ length: 20 }, (_, i) => m(`d${i}`, "parado", i ? `d${i - 1}` : undefined)));
  const many = g(m("r", "parado"), ...Array.from({ length: 59 }, (_, i) => m(`f${i}`, "parado", "r")));
  for (const grp of [flat, deep, many]) {
    const d = groupDrawing(grp)!;
    assert.equal(d.boxes.length, grp.members.length);
    assert.ok(d.height <= 220);
    for (const b of d.boxes) {
      assert.ok(b.x - d.boxW / 2 >= 0 && b.x + d.boxW / 2 <= d.width);
      assert.ok(b.y - d.boxH / 2 >= 0 && b.y + d.boxH / 2 <= d.height);
    }
    // retângulos vizinhos não se encostam
    for (const a of d.boxes) for (const b of d.boxes) if (a !== b) assert.ok(Math.abs(a.x - b.x) > d.boxW || Math.abs(a.y - b.y) > d.boxH);
  }
});

test("Esc fecha primeiro o que abriu por último, depois a janela", () => {
  const esc = escStack();
  const log: string[] = [];
  esc.push(() => log.push("editar"));
  const off = esc.push(() => log.push("escolha"));
  esc.push(() => log.push("confirmação"));
  off();
  assert.equal(esc.pop(), true);
  assert.equal(esc.pop(), true);
  assert.equal(esc.pop(), false);
  assert.deepEqual(log, ["confirmação", "editar"]);
});

test("Tab preso na janela", () => {
  assert.equal(trapTab(3, -1, false), 0);
  assert.equal(trapTab(3, -1, true), 2);
  assert.equal(trapTab(3, 2, false), 0);
  assert.equal(trapTab(3, 0, true), 2);
  assert.equal(trapTab(3, 1, false), null);
  assert.equal(trapTab(0, -1, false), null);
});

test("pasta curta", () => {
  assert.equal(shortPath("C:\\mcu\\repo\\mobi-lab\\beth-studio"), "…\\mobi-lab\\beth-studio");
  assert.equal(shortPath("/home/ana/proj/api"), "…/proj/api");
  assert.equal(shortPath("C:\\proj\\api"), "C:\\proj\\api");
});

test("aberto e parado se distinguem, e toda situação tem explicação", () => {
  assert.notEqual(stateTone("aberto"), stateTone("parado"));
  for (const s of ["fechado", "abrindo", "falhou", "hibernado", "trabalhando", "esperando", "parado", "aberto"] as AgentState[]) assert.ok(stateHelp(s));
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

test("busca de agentes: nome ou pasta, sem acento, todas as palavras", () => {
  const list = ["ADM-FISCAL|/repo/empresa", "ERP|/front/react", "Revisão|C:\\lab\\adm"].map((x) => ({ name: x.split("|")[0], cwd: x.split("|")[1], side: "wsl", distro: "Debian" }));
  const names = (q: string) => findAgents(list, q).map((a) => a.name);
  assert.deepEqual(names("adm"), ["ADM-FISCAL", "Revisão"]);
  assert.deepEqual(names("adm empresa"), ["ADM-FISCAL"]);
  assert.deepEqual(names("REVISAO"), ["Revisão"]);
  assert.equal(names("  ").length, 3);
  assert.deepEqual(names("nada"), []);
});

const place = (id: string, side: NewPlace["side"], distro?: string): NewPlace => ({ id, label: id, side, distro, folder: "", folders: [], claudes: [{ id: "", label: "claude" }], claude: "" });

test("agente novo: o nome vem da pasta, e o repetido é avisado", () => {
  assert.deepEqual(["C:\\mcu\\Meu Projeto\\", "/home/u/ção", "/", ""].map(folderName), ["Meu Projeto", "ção", "", ""]);
  const grp = { ...g(m("ana", "parado")), pending: [{ ...m("n1", "abrindo"), name: "Beto  Silva" }] };
  assert.deepEqual([" ana ", "beto silva", "Caio", ""].map((n) => nameInGroup(grp, n)), [true, true, false, false]);
  assert.equal(pollEvery([grp]), 1500); // ainda abrindo: pergunta logo
});

test("agente novo: a pasta escolhida no Windows vira a do lado certo", () => {
  const win = place("windows", "windows");
  const deb = place("wsl:Debian", "wsl", "Debian");
  assert.equal(pickedFolder(win, "C:\\a b\\c"), "C:\\a b\\c");
  assert.equal(pickedFolder(deb, "C:\\a b\\c"), "/mnt/c/a b/c");
  assert.equal(pickedFolder(deb, "\\\\wsl.localhost\\Debian\\home\\u"), "/home/u");
  assert.throws(() => pickedFolder(deb, "\\\\wsl.localhost\\Ubuntu\\home\\u"), /Ubuntu/);
  assert.throws(() => pickedFolder(win, "\\\\wsl$\\Debian\\home"), /WSL/);
});

test("agente novo: o pedido e a recusa", async () => {
  const sent: unknown[] = [];
  const conn = (r: object) => ({ api: async (path: string, body?: unknown) => (sent.push([path, body]), r) }) as never;
  const ask = { place: "windows", cwd: "C:\\x", name: "", claude: "" };
  assert.equal((await openNewAgent(conn({ ok: true, pane: 0, id: "n1", name: "x" }), "g1", ask)).pane, 0);
  assert.deepEqual(sent, [["/api/agent-groups/novo", { group: "g1", ...ask }]]);
  await assert.rejects(openNewAgent(conn({ ok: false, error: "a pasta não existe: C:\\x" }), "g1", ask), /^Error: A pasta não existe/);
});

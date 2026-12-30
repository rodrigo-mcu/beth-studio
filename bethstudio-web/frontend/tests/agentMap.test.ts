import { test } from "node:test";
import assert from "node:assert/strict";
import * as m from "../src/lib/agentMap.ts";
import type { AgentState } from "../src/lib/agentGroups.ts";

const use = (u: Partial<m.MapUse> = {}): m.MapUse => ({ state: "ok", ...u });
const ag = (id: string, coordinator?: string, state: AgentState = "parado", u: Partial<m.MapUse> = {}): m.MapAgent => ({ id, name: id, side: "windows", cwd: "C:\\x", state, coordinator, pane: -1, use: use(u) });
const usage = (requests: number, input = 0, cache_read = 0): m.MapUsage => ({ requests, input, output: 1, cache_read, cache_write: 2 });
const many = (n: number, boss?: string) => Array.from({ length: n }, (_, i) => ag(`k${i}`, boss));

const overlaps = (pos: m.Positions) => {
  const l = Object.values(pos);
  return l.some((a, i) => l.some((b, j) => i < j && Math.abs(a.x - b.x) < m.NODE_W && Math.abs(a.y - b.y) < m.NODE_H));
};
/** o trecho passa por dentro de um cartão que não é ponta dele? */
const through = (pts: [number, number][], pos: m.Positions, ends: string[]) =>
  pts.slice(1).some(([bx, by], k) => {
    const [ax, ay] = pts[k];
    return Object.entries(pos).some(([id, p]) => !ends.includes(id) && Math.max(ax, bx) > p.x && Math.min(ax, bx) < p.x + m.NODE_W && Math.max(ay, by) > p.y && Math.min(ay, by) < p.y + m.NODE_H);
  });

test("números: sem dados nunca vira zero; o relido do cache não entra nos tokens", () => {
  assert.equal(m.usageText(use()), "Contando o uso de hoje…");
  assert.equal(m.usageText(use({ state: "sem_arquivo" })), "Uso: sem dados");
  assert.equal(m.usageText(use({ today: { requests: 0, input: 0, output: 0, cache_read: 0, cache_write: 0 } })), "Sem uso hoje");
  assert.equal(m.usageText(use({ today: usage(1, 7, 9e6) })), "1 requisição, 10 tokens hoje");
  assert.equal(m.usageText(use({ today: usage(1240, 1_899_997) })), "1.240 requisições, 1,9 mi tokens hoje");
  assert.deepEqual([999, 1000, 999_499, 999_500, 24_600_000, 2.5e9].map(m.compact), ["999", "1 mil", "999 mil", "1 mi", "24,6 mi", "2,5 bi"]);
  assert.match(m.noDataReason(use({ state: "wsl_parada" })), /não o liga/);
  assert.equal(m.noDataReason(use()), "");
});

test("o que está fazendo, pela situação e pela última ação", () => {
  const act = (kind: m.MapAct["kind"], text: string) => [{ at: 1, kind, text }];
  const say = (s: AgentState, u: Partial<m.MapUse>) => m.doingText(ag("a", undefined, s, u));
  assert.equal(say("trabalhando", { acts: act("ferramenta", "Editando mapa.go") }), "Editando mapa.go");
  assert.equal(say("trabalhando", { acts: act("fim", "Terminou a resposta") }), "Preparando a resposta");
  assert.equal(say("esperando", { acts: act("ferramenta", "Rodando um comando"), pending: true }), "Espera você: rodando um comando");
  assert.equal(say("esperando", { acts: act("ferramenta", "Rodando um comando") }), "Espera sua resposta no terminal");
  assert.equal(say("parado", { acts: act("fim", "Terminou a resposta") }), "Terminou a resposta");
  assert.equal(say("fechado", { acts: act("ferramenta", "Lendo a.txt") }), "Última: lendo a.txt");
  assert.equal(say("fechado", { state: "sem_arquivo" }), "Última ação: sem dados");
});

test("disposição: 1, 4, 12 e 40 agentes sem um em cima do outro", () => {
  for (const n of [1, 4, 12, 40]) {
    for (const agents of [many(n), [ag("r"), ...many(n - 1, "r")], many(n).map((a, i) => ({ ...a, coordinator: i ? `k${(i - 1) >> 1}` : undefined }))]) {
      const pos = m.autoLayout(agents);
      assert.equal(Object.keys(pos).length, agents.length);
      assert.equal(overlaps(pos), false);
    }
  }
  // 40 numa fila só não caberiam em tela nenhuma
  const w = (p: m.Positions) => Math.max(...Object.values(p).map((q) => q.x));
  assert.ok(w(m.autoLayout(many(40))) < 3500);
  assert.ok(w(m.autoLayout([ag("r"), ...many(39, "r")])) < 3500);
});

test("disposição: quem coordena fica acima e no meio; sem coordenador fica embaixo", () => {
  const pos = m.autoLayout([ag("solto"), ag("r"), ag("a", "r"), ag("b", "r")]);
  assert.ok(pos.r.y < pos.a.y && pos.a.y === pos.b.y && pos.r.x === (pos.a.x + pos.b.x) / 2);
  assert.ok(pos.solto.y > pos.a.y);
  // cadastro em círculo: ninguém some
  assert.equal(Object.keys(m.autoLayout([ag("a", "b"), ag("b", "a")])).length, 2);
});

test("linhas: quem coordena quem aparece para todos e não passa por cima de cartão", () => {
  for (const agents of [[ag("r"), ...many(39, "r")], [ag("r"), ag("a", "r"), ag("b", "a"), ag("c", "r"), ag("d", "c"), ag("e", "c")]]) {
    const pos = m.autoLayout(agents);
    const g = m.route(agents, pos, []);
    assert.equal(g.tree.length, agents.length - 1);
    for (const t of g.tree) assert.equal(through(t.pts, pos, [t.from, t.to]), false, t.to);
  }
});

test("linhas de mensagens: desviam dos cartões, em ângulo reto, com número fora deles", () => {
  const agents = [ag("c"), ag("s", "c"), ag("i", "c"), ag("r", "c"), ag("t", "s"), ag("d", "i"), ag("p", "r")];
  const links = [["c", "s"], ["c", "i"], ["c", "r"], ["s", "i"], ["s", "t"], ["r", "s"], ["d", "i"], ["p", "r"]].map(([a, b], i): m.MapLink => ({ a, b, count: 3 * i + 1, open: i % 3 ? 0 : 1 }));
  const pos = m.autoLayout(agents);
  const g = m.route(agents, pos, links);
  assert.equal(g.links.length, links.length);
  for (const l of g.links) {
    assert.equal(through(l.pts, pos, [l.link.a, l.link.b]), false, m.linkKey(l.link));
    for (let k = 1; k < l.pts.length; k++) assert.ok(Math.abs(l.pts[k][0] - l.pts[k - 1][0]) < 1 || Math.abs(l.pts[k][1] - l.pts[k - 1][1]) < 1);
  }
  for (const scale of [1, m.labelScale(0.34)]) {
    const labels = m.placeLabels(pos, g.links as { link: m.MapLink; pts: [number, number][] }[], [], scale);
    labels.forEach((r, i) => {
      for (const p of Object.values(pos)) assert.ok(r.x >= p.x + m.NODE_W || r.x + r.w <= p.x || r.y >= p.y + m.NODE_H || r.y + r.h <= p.y);
      labels.forEach((o, j) => assert.ok(i === j || r.x >= o.x + o.w || r.x + r.w <= o.x || r.y >= o.y + o.h || r.y + r.h <= o.y));
    });
  }
});

test("40 agentes e 120 linhas: desenha em tempo de tela", () => {
  const agents = [ag("r"), ...many(39, "r")];
  const pos = m.autoLayout(agents);
  const links: m.MapLink[] = Array.from({ length: 120 }, (_, i) => ({ a: `k${i % 39}`, b: `k${(i * 7 + 3) % 39}`, count: i, open: 0 })).filter((l) => l.a !== l.b);
  const t = performance.now();
  const g = m.route(agents, pos, links);
  m.placeLabels(pos, g.links as { link: m.MapLink; pts: [number, number][] }[]);
  const ms = performance.now() - t;
  console.log(`desenho de 40 agentes: ${Math.round(ms)} ms`);
  assert.equal(g.links.length, links.length);
  assert.ok(ms < 4000, `${ms}`);
});

test("posição guardada: vale a arrastada, quem é novo acha lugar livre, lixo é ignorado", () => {
  const mem = new Map<string, string>();
  const st = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) };
  assert.equal(m.savedPositions(st, "g"), undefined);
  m.savePositions(st, "g", { a: { x: 0, y: 0 } });
  m.savePositions(st, "h", { z: { x: 5, y: 5 } });
  const pos = m.placeAll([ag("a"), ag("b")], m.savedPositions(st, "g"));
  assert.deepEqual(pos.a, { x: 0, y: 0 });
  assert.equal(overlaps(pos), false);
  m.savePositions(st, "g", undefined);
  assert.equal(m.savedPositions(st, "g"), undefined);
  assert.deepEqual(m.savedPositions(st, "h"), { z: { x: 5, y: 5 } });
  mem.set("bethstudio.agentMap", '{"g":{"a":{"x":"q"}},"h":7');
  assert.equal(m.savedPositions(st, "g"), undefined);
});

test("soltar em cima de outro empurra para o lado", () => {
  const pos = { a: { x: 0, y: 0 }, b: { x: 500, y: 0 } };
  const p = m.settle(pos, "b", { x: 20, y: 10 });
  assert.equal(overlaps({ ...pos, b: p }), false);
});

test("enquadrar e zoom", () => {
  const agents = many(40);
  const pos = m.autoLayout(agents);
  const v = m.fitView(pos, m.route(agents, pos, []), 1024, 600);
  for (const p of Object.values(pos)) assert.ok(p.x * v.k + v.x >= 0 && (p.x + m.NODE_W) * v.k + v.x <= 1024 && (p.y + m.NODE_H) * v.k + v.y <= 600);
  const z = m.zoomAt({ x: 10, y: 20, k: 1 }, 1.5, 100, 100);
  assert.ok(Math.abs((100 - z.x) / z.k - 90) < 1e-9);
  assert.equal(m.zoomAt(z, 99, 0, 0).k, m.MAX_ZOOM);
});

test("ordem da lista, estado da mensagem e quando perguntar de novo", () => {
  assert.deepEqual(m.byUrgency([ag("f", "", "fechado"), ag("t", "", "trabalhando"), ag("e", "", "esperando")]).map((a) => a.id), ["e", "t", "f"]);
  const msg = (state: string, open = false): m.MapMessage => ({ id: 1, from: "a", to: "b", at: 1, state, open });
  assert.deepEqual([msg("lida"), msg("lida", true), msg("guardada"), msg("venceu")].map(m.messageState), ["lida", "sem resposta", "ainda não entregue", "venceu sem ser lida"]);
  const d = (...agents: m.MapAgent[]): m.AgentMapData => ({ id: "g", name: "G", agents, links: [], now: 1, no_data: 0, history: { off: false, full: false } });
  const done = ag("a", "", "parado", { today: usage(1) });
  assert.deepEqual([m.counting(d(done), ""), m.counting(d(done), "a"), m.counting(d(ag("b")), ""), m.counting(d(ag("b", "", "parado", { state: "sem_arquivo" })), "b")], [false, true, true, false]);
});

test("aberto pela ponte e ainda entrando: sem números, sob quem o abriu e sem contar", () => {
  const novo = { id: "n1", name: "Agente novo", side: "windows", cwd: "", coordinator: "a", state: "entrando", pane: 7, use: { state: "entrando" } } as unknown as m.MapAgent;
  assert.equal(m.doingText(novo), "Entrando no grupo…");
  assert.equal(m.usageText(novo.use), "Uso: só depois de entrar");
  assert.equal(m.nodeLook("entrando"), "busy");
  assert.equal(m.counting({ agents: [novo] } as unknown as m.AgentMapData, "n1"), false);
  assert.equal(m.parents([{ id: "a" }, novo]).get("n1"), "a");
  assert.equal(m.parents([novo]).size, 0); // quem o abriu saiu do grupo
});

test("ações do agente escolhido, pela situação", () => {
  const at = (state: AgentState, pane: number, chat: boolean) => m.cardActions({ state, pane }, chat);
  assert.deepEqual(at("parado", 3, true), ["chat", "terminal"]);
  assert.deepEqual(at("esperando", 3, false), ["terminal"]);
  assert.deepEqual(at("entrando", 3, true), ["terminal"]);
  assert.deepEqual(at("entrando", -1, false), []);
  assert.deepEqual(at("fechado", -1, false), ["resume"]);
  assert.deepEqual(at("falhou", -1, false), ["resume"]);
  assert.deepEqual(at("abrindo", -1, false), ["resume"]);
});

test("barrinha de ações: abaixo do cartão, acima se não couber, dentro da vista livre", () => {
  const bar = { w: 200, h: 40 };
  const area = { w: 800, h: 600 };
  const at = (x: number, y: number, w = 248, h = 132) => m.actionBarAt({ x, y, w, h }, bar, area);
  assert.deepEqual(at(100, 100), { x: 124, y: 240 });
  assert.deepEqual(at(100, 420), { x: 124, y: 372 }); // embaixo ficam os controles
  assert.equal(at(700, 100)!.x, 800 - 200 - 8); // não passa para baixo do painel
  assert.equal(at(-200, 100)!.x, 8);
  assert.deepEqual(at(100, 0, 496, 590), { x: 248, y: 498 }); // cartão maior que a vista
  for (const [x, y] of [[900, 100], [100, 700], [-300, 100], [100, -200]]) assert.equal(at(x, y), null);
});

test("adicionar ao mapa: o novo fica perto, num lugar livre, e ninguém arrumado se mexe", () => {
  // tudo arrastado para longe do lugar automático
  const saved: m.Positions = { a: { x: -5000, y: -3000 }, b: { x: -4700, y: -3000 }, c: { x: -5000, y: -2800 } };
  const pos = m.placeAll([ag("a"), ag("b"), ag("c"), ag("d"), ag("e")], saved);
  for (const id of ["a", "b", "c"]) assert.deepEqual(pos[id], saved[id]);
  assert.ok(!overlaps(pos));
  for (const id of ["d", "e"]) assert.ok(Math.hypot(pos[id].x + 4850, pos[id].y + 2900) < 900, `${id} ficou longe: ${JSON.stringify(pos[id])}`);
});

test("adicionar ao mapa: a vista só muda se o novo estiver fora dela", () => {
  const v = { x: 0, y: 0, k: 1 };
  assert.equal(m.reveal(v, [{ x: 100, y: 100 }], 1000, 600), v);
  assert.equal(m.reveal(v, [], 1000, 600), v);
  const out = m.reveal(v, [{ x: 2000, y: 100 }], 1000, 600);
  assert.equal(out.k, 1);
  assert.equal(out.x + (2000 + m.NODE_W / 2) * out.k, 500);
  // vários que não cabem juntos neste zoom: afasta até caberem
  const far = m.reveal(v, [{ x: 0, y: 0 }, { x: 2000, y: 0 }], 1000, 600);
  assert.ok(far.k < 1 && far.x >= 0 && far.x + (2000 + m.NODE_W) * far.k <= 1000);
});

test("agente novo: entra num lugar livre, fica nele ao virar membro e não mexe nos outros", () => {
  const saved = { a: { x: 0, y: 0 }, b: { x: -300, y: 260 } };
  const novo = ag("n1", undefined, "abrindo", { state: "entrando" });
  const during = m.placeAll([ag("a"), ag("b", "a"), novo], saved);
  assert.deepEqual([during.a, during.b], [saved.a, saved.b]);
  assert.ok(!overlaps(during));
  assert.deepEqual(m.placeAll([ag("a"), ag("b", "a"), ag("n1")], saved), during);
  assert.equal(m.doingText({ ...novo, note: "Esperando o Claude abrir…" }), "Esperando o Claude abrir…");
  assert.equal(m.usageText(novo.use), "Uso: só depois de entrar");
  assert.equal(m.counting({ agents: [novo] } as unknown as m.AgentMapData, "n1"), false);
});

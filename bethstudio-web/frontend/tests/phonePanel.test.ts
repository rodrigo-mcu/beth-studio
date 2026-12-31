import { test } from "node:test";
import assert from "node:assert/strict";
import {
  agentRows,
  agentSections,
  balanceText,
  leavingFor,
  panelError,
  panelEvery,
  panelIsBase,
  paneWasPushed,
  placeOf,
  readText,
  sharePct,
  sizeText,
  type PanelAccountsView,
} from "../src/lib/phonePanel.ts";
import { appStart } from "../src/lib/phoneNative.ts";
import { groupCounts } from "../src/lib/agentGroups.ts";

const pane = (pane_id: number, title = "x", more: object = {}) => ({ pane_id, title, agent_name: "claude", ...more });

test("agentes: a espera da lista vence; o que o PC sabe vence o título", () => {
  const rows = agentRows(
    [pane(1), pane(2, "⠂ loja"), pane(3, "⠂ site"), pane(4, "✳ parado?"), pane(5, "cmd", { agent_name: undefined }), pane(6), pane(7, "zsh", { agent_name: undefined })],
    { 1: { pane: 1, reason: "toast", detail: "", since: 50 } },
    { now: 1, panes: { "1": { state: "trabalhando" }, "2": { state: "parado", since: 9 }, "3": { state: "aberto" }, "4": { state: "aberto" }, "6": { state: "trabalhando" }, "7": { state: "hibernado" } } },
  );
  assert.deepEqual(rows.map((r) => [r.pane.pane_id, r.state, r.since]), [
    [1, "esperando", 50],
    [2, "parado", 9],
    [3, "trabalhando", 0],
    [4, "aberto", 0],
    [6, "trabalhando", 0],
    [7, "hibernado", 0],
  ]);
  assert.deepEqual(agentSections(rows).map((s) => `${s.title} ${s.rows.length}`), ["Esperando você 1", "Trabalhando 2", "Parados 1", "Hibernados 1", "Abertos, sem informação 1"]);
});

test("agentes: quem espera há mais tempo vem primeiro; sem hora vai para o fim", () => {
  const r = (id: number, since: number) => ({ pane: pane(id), state: "esperando" as const, since });
  assert.deepEqual(agentSections([r(1, 0), r(2, 90), r(3, 20)])[0].rows.map((x) => x.pane.pane_id), [3, 2, 1]);
});

test("grupos: a contagem serve ao grupo do celular", () => {
  assert.deepEqual(groupCounts({ members: [{ state: "parado" as const }, { state: "parado" as const }, { state: "esperando" as const }] }).map((c) => c.text), ["1 esperando você", "2 parados"]);
});

test("PC antigo sem a rota pede para atualizar; os outros erros dizem o motivo", () => {
  assert.match(panelError(Object.assign(new Error("HTTP 404"), { status: 404 })), /Atualize o Beth Studio no PC/);
  assert.match(panelError(Object.assign(new Error("HTTP 401"), { status: 401 })), /entre de novo/);
  assert.equal(panelError(Object.assign(new Error("x"), { status: 503, data: { error: "Sem grupos aqui." } })), "Sem grupos aqui.");
  assert.match(panelError(new TypeError("Failed to fetch")), /Não consegui falar com o PC/);
});

test("intervalos: contas de minuto em minuto, e logo de novo enquanto o PC lê", () => {
  assert.equal(panelEvery("agentes", undefined), 5000);
  assert.equal(panelEvery("contas", { reading: true } as PanelAccountsView), 3000);
  assert.equal(panelEvery("contas", { reading: false } as PanelAccountsView), 60_000);
});

test("saldo: o que o provedor disse, ou sem saldo informado (nunca zero)", () => {
  assert.equal(balanceText({ name: "a", text: "saldo US$ 12,50" }), "Saldo US$ 12,50");
  assert.equal(balanceText({ name: "a" }), "Sem saldo informado");
  assert.equal(balanceText({ name: "a", text: " " }), "Sem saldo informado");
});

test("medidas: tamanho, porcentagem e hora da leitura", () => {
  assert.equal(sizeText(18.24 * 1024 ** 3), "18,2 GB");
  assert.equal(sizeText(1.8 * 1024 ** 4), "1,8 TB");
  assert.equal(sharePct(1, 4), 25);
  assert.equal(sharePct(undefined, 4), null);
  assert.equal(sharePct(0, 0), null);
  const at = Math.floor(new Date(2026, 11, 31, 18, 20).getTime() / 1000);
  assert.equal(readText(at, at + 300.4), "Lido há 5 min, às 18:20");
  assert.match(readText(at, at + 90_000), /às 18:20 de 31\/12$/);
  assert.equal(readText(undefined, at), "");
});

test("#painel abre no app e no navegador; os outros # seguem só no app", () => {
  const app = { ReactNativeWebView: { postMessage: () => undefined } };
  assert.equal(appStart("#painel", app).panel, true);
  assert.equal(appStart("#painel", {}).panel, true);
  assert.equal(appStart("#pane=3", {}).pane, null);
  assert.deepEqual(appStart("#grid", app), { pane: null, launch: false, grid: true, panel: false });
});

/** Um histórico como o do navegador, com as regras do Studio.tsx. */
function walk(first: unknown) {
  const stack = [first];
  return {
    get top() {
      return stack[stack.length - 1];
    },
    openPanel(pane: number | null) {
      stack[stack.length - 1] = leavingFor(this.top, pane);
      stack.push({ panel: true });
    },
    openPane: (pane: number) => void stack.push({ pane }),
    back() {
      stack.pop();
      return placeOf(this.top);
    },
  };
}

test("voltar: lista > terminal > Painel > terminal, e tudo de volta", () => {
  const h = walk(null);
  h.openPane(7);
  h.openPanel(7);
  h.openPane(9);
  assert.equal(paneWasPushed(h.top), true);
  assert.deepEqual(h.back(), { pane: null, panel: true });
  assert.equal(panelIsBase(h.top), false);
  assert.deepEqual(h.back(), { pane: 7, panel: false });
  assert.deepEqual(h.back(), { pane: null, panel: false });
});

test("voltar no app: o Painel aberto por cima do terminal da lista nativa volta a ele, e dali à lista nativa", () => {
  const h = walk({ file: false }); // já abriu e fechou um arquivo da conversa
  h.openPanel(5);
  h.openPane(5); // o mesmo terminal, agora pelo Painel: o voltar é do Painel
  assert.equal(paneWasPushed(h.top), true);
  assert.deepEqual(h.back(), { pane: null, panel: true });
  assert.deepEqual(h.back(), { pane: 5, panel: false });
  assert.equal(paneWasPushed(h.top), false, "primeira entrada: quem volta é o app");
});

test("voltar no app: o Painel aberto pela lista nativa é a primeira tela", () => {
  const h = walk({ panel: true, base: true });
  assert.equal(panelIsBase(h.top), true);
  h.openPane(3);
  assert.deepEqual(h.back(), { pane: null, panel: true });
  assert.equal(panelIsBase(h.top), true);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import {
  INBOX_MAX,
  emptyInbox,
  inboxStep,
  inboxList,
  unreadCount,
  markRead,
  markAllRead,
  setPreview,
  pruneInbox,
  parseInbox,
  serializeInbox,
  textPreview,
  screenPreview,
  type InboxObs,
} from "../src/lib/inbox.ts";

const obs = (pane: number, phase: InboxObs["phase"], onScreen = false, agent = "claude"): InboxObs => ({ pane, phase, onScreen, agent });

test("primeira leitura não cria item (estado parado antigo)", () => {
  const s = inboxStep(emptyInbox(), [obs(1, "ready"), obs(2, "waiting")], 100);
  assert.equal(inboxList(s).length, 0);
});

test("rodando → pronto fora da tela entra como não lido", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running")], 100);
  s = inboxStep(s, [obs(1, "ready")], 200);
  const l = inboxList(s);
  assert.equal(l.length, 1);
  assert.deepEqual([l[0].pane, l[0].kind, l[0].read, l[0].at], [1, "ready", false, 200]);
  assert.equal(unreadCount(s), 1);
});

test("nenhum → pronto não entra (agente acabou de abrir)", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "none")], 100);
  s = inboxStep(s, [obs(1, "ready")], 200);
  assert.equal(inboxList(s).length, 0);
});

test("aguardando entra vindo de qualquer fase", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "ready"), obs(2, "running")], 100);
  s = inboxStep(s, [obs(1, "waiting"), obs(2, "waiting")], 200);
  assert.equal(unreadCount(s), 2);
});

test("transição com o terminal na tela não entra", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running", true)], 100);
  s = inboxStep(s, [obs(1, "ready", true)], 200);
  assert.equal(inboxList(s).length, 0);
});

test("ficar na tela marca como lido; voltar a rodar tira da lista", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running")], 100);
  s = inboxStep(s, [obs(1, "ready")], 200);
  s = inboxStep(s, [obs(1, "ready", true)], 300);
  assert.equal(inboxList(s)[0].read, true);
  assert.equal(unreadCount(s), 0);
  s = inboxStep(s, [obs(1, "running", true)], 400);
  assert.equal(inboxList(s).length, 0);
});

test("pane que sumiu sai da lista", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running"), obs(2, "running")], 100);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "ready")], 200);
  s = inboxStep(s, [obs(2, "ready")], 300);
  assert.deepEqual(inboxList(s).map((i) => i.pane), [2]);
});

test("ordem: não lidos, aguardando antes de pronto, mais recente primeiro", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running"), obs(2, "running"), obs(3, "running"), obs(4, "running")], 100);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "running"), obs(3, "running"), obs(4, "running")], 200);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "waiting"), obs(3, "running"), obs(4, "running")], 300);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "waiting"), obs(3, "ready"), obs(4, "ready")], 400);
  s = markRead(s, 4);
  assert.deepEqual(inboxList(s).map((i) => i.pane), [2, 3, 1, 4]);
});

test("marcar todos como lidos", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running"), obs(2, "ready")], 100);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "waiting")], 200);
  s = markAllRead(s);
  assert.equal(unreadCount(s), 0);
  assert.equal(inboxList(s).length, 2);
});

test("nova transição volta a ficar não lida e apaga a prévia antiga", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running")], 100);
  s = inboxStep(s, [obs(1, "ready")], 200);
  s = setPreview(s, 1, "resposta velha", "sess-a");
  s = markRead(s, 1);
  s = inboxStep(s, [obs(1, "waiting")], 300);
  const it = inboxList(s)[0];
  assert.deepEqual([it.kind, it.read, it.preview], ["waiting", false, undefined]);
});

test("setPreview guarda a sessão; sessão diferente no mesmo pane troca o item", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running")], 100);
  s = inboxStep(s, [obs(1, "ready")], 200);
  s = setPreview(s, 1, "oi", "sess-a");
  assert.equal(inboxList(s)[0].session, "sess-a");
  assert.equal(inboxList(s)[0].preview, "oi");
});

test("teto de itens", () => {
  const n = INBOX_MAX + 20;
  let s = inboxStep(emptyInbox(), Array.from({ length: n }, (_, i) => obs(i + 1, "running")), 100);
  s = inboxStep(s, Array.from({ length: n }, (_, i) => obs(i + 1, "ready")), 200);
  assert.equal(inboxList(s).length, INBOX_MAX);
});

test("persistência: ida e volta, e descarte do que não confere depois do F5", () => {
  let s = inboxStep(emptyInbox(), [obs(1, "running"), obs(2, "running", false, "codex")], 100);
  s = inboxStep(s, [obs(1, "ready"), obs(2, "waiting", false, "codex")], 200);
  s = setPreview(s, 1, "feito", "sess-a");
  const back = parseInbox(serializeInbox(s));
  assert.equal(inboxList(back).length, 2);
  assert.equal(inboxList(back).find((i) => i.pane === 1)?.preview, "feito");
  // depois do F5: a primeira leitura não cria nada nem apaga o que confere
  let r = inboxStep(back, [obs(1, "ready"), obs(2, "waiting", false, "codex")], 300);
  assert.equal(inboxList(r).length, 2);
  // pane 2 agora roda outro agente, pane 1 sumiu
  r = pruneInbox(back, new Map([[2, "claude"]]));
  assert.equal(inboxList(r).length, 0);
  assert.equal(inboxList(parseInbox("lixo{")).length, 0);
  assert.equal(inboxList(parseInbox(null)).length, 0);
});

test("textPreview: sem markdown, no máximo 2 linhas curtas, do fim da resposta", () => {
  const md = "# Título\n\nFiz **três** mudanças em `app.ts`.\n\n```ts\nconst x = 1;\n```\n\n- item [link](http://x)\n\nQuer que eu publique?";
  const p = textPreview(md);
  assert.ok(p.split("\n").length <= 2);
  assert.match(p, /Quer que eu publique\?/);
  assert.doesNotMatch(p, /```|\*\*|`|\[link\]/);
  assert.ok(textPreview("x".repeat(1000)).length <= 2 * 161);
  assert.equal(textPreview(""), "");
});

test("screenPreview: tira a moldura e o rodapé do TUI", () => {
  const screen = [
    "● Terminei a revisão do módulo.",
    "  Encontrei 2 problemas no parser.",
    "",
    "╭──────────────────────────────╮",
    "│ >                            │",
    "╰──────────────────────────────╯",
    "  ? for shortcuts",
  ].join("\n");
  assert.equal(screenPreview(screen), "Terminei a revisão do módulo.\nEncontrei 2 problemas no parser.");
  assert.equal(screenPreview(undefined), "");
  const perm = "│ Do you want to proceed?                │\n│ ❯ 1. Yes                               │\n│   2. No                                │\n╰────────╯";
  assert.equal(screenPreview(perm), "❯ 1. Yes\n2. No");
});

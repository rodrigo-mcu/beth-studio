import assert from "node:assert/strict";
import test from "node:test";
import type { ChatPoll } from "../src/lib/chat.ts";
import { PcListen, VOICE_PLACE, type PcListenDeps } from "../src/lib/pcListen.ts";
import { Speaker } from "../src/lib/speaker.ts";

const answer = (text: string): ChatPoll => ({
  state: "ok",
  session: "s",
  epoch: 1,
  rev: 1,
  reset: true,
  items: [{ id: "a", seq: 1, kind: "assistant", rev: 1, blocks: [{ kind: "text", text }] }],
  has_older: false,
  stats: { lines: 1, skipped: 0, read_kb: 0 },
});
const state = (s: string): ChatPoll => ({ ...answer(""), state: s, items: [] });

function setup(over: Partial<PcListenDeps> = {}) {
  const said: string[] = [];
  const calls: string[] = [];
  const speaker = new Speaker({ speak: (t) => void said.push(t), cancel: () => undefined });
  const l = new PcListen({
    speaker,
    poll: async () => answer("Pronto."),
    menu: async () => null,
    release: (p) => void calls.push(`release ${p}`),
    syncVoice: async () => undefined,
    voiceReady: async () => true,
    read: (k, c) => speaker.play(k, c),
    announce: async () => void calls.push("announce"),
    ...over,
  });
  return { l, speaker, said, calls };
}

test("lê a resposta e depois a pergunta na tela; o segundo clique para", async () => {
  const { l, speaker, said, calls } = setup({
    menu: async () => ({ kind: "menu", title: "", question: "Seguir?", options: [{ label: "Sim", num: 1 }], selected: 0 }),
  });
  await l.togglePane(4, false);
  assert.deepEqual(said, ["Pronto."]);
  assert.equal(speaker.getSnapshot().total, 3);
  assert.ok(l.active(4) && !l.active(5));
  assert.deepEqual(calls, ["release 4", "announce"]);
  await l.togglePane(4, false);
  assert.equal(speaker.getSnapshot().status, "idle");
  assert.ok(!l.active(4));
});

test("com o chat à vista, o leitor da conversa não é fechado", async () => {
  const { l, calls } = setup();
  await l.togglePane(4, true);
  assert.deepEqual(calls, ["announce"]);
});

test("uma leitura por vez: outro terminal substitui; parar durante a busca não deixa começar", async () => {
  const waits: ((p: ChatPoll) => void)[] = [];
  const { l, said } = setup({ poll: () => new Promise((r) => waits.push(r)) });
  const a = l.togglePane(1, false);
  const b = l.togglePane(2, false);
  waits[1](answer("Dois."));
  await b;
  waits[0](answer("Um."));
  await a;
  assert.deepEqual(said, ["Dois."]);
  assert.ok(l.active(2) && !l.active(1));
  const c = l.togglePane(3, false);
  assert.ok(l.getSnapshot().loading);
  await l.togglePane(3, false);
  waits[2](answer("Três."));
  await c;
  assert.deepEqual(said, ["Dois."]);
  assert.ok(!l.getSnapshot().loading);
});

test("sem voz em português, sem resposta, conversa ausente ou erro: sempre há um aviso", async () => {
  const noVoice = setup({ voiceReady: async () => false });
  await noVoice.l.togglePane(1, false);
  assert.ok(noVoice.l.getSnapshot().note?.includes(VOICE_PLACE));
  assert.ok(noVoice.l.getSnapshot().voiceNote);
  assert.deepEqual(noVoice.said, []);

  const empty = setup({ poll: async () => ({ ...answer(""), items: [] }) });
  await empty.l.togglePane(1, false);
  assert.equal(empty.l.getSnapshot().note, "Ainda não há resposta para ler.");

  for (const st of ["sem_sessao", "sem_arquivo", "sem_terminal", "sessao_trocada", "wsl_parada", "limite", "erro", "outro"]) {
    const x = setup({ poll: async () => state(st) });
    await x.l.togglePane(1, false);
    assert.ok(x.l.getSnapshot().note, st);
  }

  const down = setup({ poll: async () => Promise.reject(new Error("x")) });
  await down.l.togglePane(1, false);
  assert.ok(down.l.getSnapshot().note);
  assert.ok(!down.l.getSnapshot().loading);
});

test("o programa antigo não sabe dizer a pergunta na tela: lê só a resposta", async () => {
  const { l, said } = setup({ menu: async () => Promise.reject(new Error("404")) });
  await l.togglePane(1, false);
  assert.deepEqual(said, ["Pronto."]);
});

test("gravando, não começa e avisa", async () => {
  const { l, speaker, said } = setup();
  speaker.setMuted(true);
  await l.togglePane(1, false);
  assert.deepEqual(said, []);
  assert.ok(l.getSnapshot().note);
});

test("resposta do chat: o botão dela para a leitura; fechar o terminal também", async () => {
  const { l, speaker, said } = setup();
  await l.toggleText(7, "t1", "Olá **mundo**.");
  assert.deepEqual(said, ["Olá mundo."]);
  assert.ok(l.active(7, "t1") && !l.active(7, "t2"));
  l.keepOnly(new Set([7, 8]));
  assert.equal(speaker.getSnapshot().status, "playing");
  l.keepOnly(new Set([8]));
  assert.equal(speaker.getSnapshot().status, "idle");
  assert.equal(l.getSnapshot().pane, null);
});

test("o terminal à vista mostra o controle; fora da tela, a janela mostra", () => {
  const { l } = setup();
  const off = l.show(3);
  assert.ok(l.getSnapshot().shown.has(3));
  const off2 = l.show(3);
  off();
  assert.ok(l.getSnapshot().shown.has(3));
  off2();
  assert.ok(!l.getSnapshot().shown.has(3));
});

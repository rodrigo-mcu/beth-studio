import { test } from "node:test";
import assert from "node:assert/strict";
import { actOnPending, answerRestoreInit, RESTORE_STEPS, restoreBanner, wslDownPhoneText, type RestoreEvent } from "../src/lib/restoreBanner.ts";

const ev = (p: Partial<RestoreEvent>): RestoreEvent => ({ ev: "restore", stage: "spawn", total: 22, done: 0, ...p });

test("sem evento não mostra nada", () => {
  assert.equal(restoreBanner(null), null);
});

test("progresso: conta os terminais", () => {
  assert.deepEqual(restoreBanner(ev({ done: 3 })), {
    text: "Recriando os terminais (3 de 22)…",
    busy: true,
    details: [],
    steps: { labels: RESTORE_STEPS, current: 3 },
  });
  // o contador nunca passa do total
  assert.equal(restoreBanner(ev({ done: 30 }))?.text, "Recriando os terminais (22 de 22)…");
  assert.equal(restoreBanner(ev({ total: 0, stage: "start" }))?.text, "Restaurando terminais…");
});

test("espera do WSL cita a distro", () => {
  const b = restoreBanner(ev({ stage: "wsl", distro: "Debian", message: "Aguardando o WSL (Debian)…" }));
  assert.deepEqual(b, { text: "Aguardando o WSL (Debian)…", busy: true, details: [], steps: { labels: RESTORE_STEPS, current: 0 } });
  assert.equal(restoreBanner(ev({ stage: "wsl", distro: "Ubuntu" }))?.text, "Aguardando o WSL (Ubuntu)…");
});

test("pergunta do init: uma pasta ausente", () => {
  const b = restoreBanner(ev({ stage: "ask_init", distro: "Debian", missing: ["/mnt/kingston/mcu/repo"] }));
  assert.equal(b?.text, "A pasta /mnt/kingston/mcu/repo não existe no WSL Debian. Executar o script de inicialização?");
  assert.equal(b?.busy, false);
  assert.deepEqual(b?.ask, { distro: "Debian", missing: ["/mnt/kingston/mcu/repo"] });
});

test("pergunta do init: várias pastas ausentes citam a primeira e quantas mais", () => {
  const b = restoreBanner(ev({ stage: "ask_init", distro: "Ubuntu", missing: ["/mnt/a", "/mnt/b", "/mnt/c"] }));
  assert.equal(b?.text, "A pasta /mnt/a (e mais 2) não existe no WSL Ubuntu. Executar o script de inicialização?");
  assert.equal(b?.ask?.missing.length, 3);
});

test("pergunta do init sem lista de pastas ainda faz sentido", () => {
  const b = restoreBanner(ev({ stage: "ask_init", distro: "Debian" }));
  assert.equal(b?.text, "Há pastas que não existem no WSL Debian. Executar o script de inicialização?");
  assert.deepEqual(b?.ask, { distro: "Debian", missing: [] });
});

test("init em andamento: espera com o tempo corrido", () => {
  const b = restoreBanner(ev({ stage: "init", distro: "Debian", message: "Aguardando o init do WSL (Debian)… 42 s" }));
  assert.deepEqual(b, {
    text: "Aguardando o init do WSL (Debian)… 42 s",
    busy: true,
    details: [],
    init: { distro: "Debian" },
    steps: { labels: RESTORE_STEPS, current: 2 },
  });
  assert.equal(restoreBanner(ev({ stage: "init", distro: "Ubuntu" }))?.text, "Executando o init do WSL (Ubuntu)…");
});

test("tudo certo: aviso curto que some em 8 s", () => {
  const done = ev({ stage: "finished", done: 22 });
  assert.equal(restoreBanner(done, 1000, 1000)?.text, "22 terminais restaurados.");
  assert.equal(restoreBanner(done, 20000, 1000), null);
  assert.equal(restoreBanner(ev({ stage: "finished", total: 1, done: 1 }), 1000, 1000)?.text, "1 terminal restaurado.");
});

test("resumo com falhas e avisos", () => {
  const b = restoreBanner(
    ev({
      stage: "finished",
      total: 5,
      done: 3,
      failed: [{ pane_id: 2, title: "build", reason: "a distro Debian não respondeu em 60 s" }],
      warnings: ["O init do WSL (Debian) falhou: o comando saiu com código 2"],
    }),
  );
  assert.equal(b?.text, "3 de 5 restaurados, 1 não voltou.");
  assert.equal(b?.busy, false);
  assert.deepEqual(b?.details, ["build: a distro Debian não respondeu em 60 s", "O init do WSL (Debian) falhou: o comando saiu com código 2"]);
});

test("resumo com terminais aguardando a pasta traz a lista e não some sozinho", () => {
  const pending = [
    { pane_id: 3, title: "arte-maior", distro: "Debian", cwd: "/mnt/kingston/mcu/repo/a" },
    { pane_id: 4, distro: "Debian", cwd: "/mnt/kingston/mcu/repo/b", keep: true },
  ];
  const b = restoreBanner(ev({ stage: "finished", total: 5, done: 3, pending }), 999999, 1000);
  assert.equal(b?.text, "3 de 5 restaurados, 2 aguardando a pasta.");
  assert.deepEqual(b?.pending, pending);
  assert.equal(restoreBanner(ev({ stage: "finished", total: 2, done: 1, pending: [pending[0]] }), 1000, 1000)?.text, "1 de 2 restaurados, 1 aguardando a pasta.");
});

test("falhas no plural e terminal sem título", () => {
  const b = restoreBanner(
    ev({ stage: "finished", total: 4, done: 2, failed: [{ pane_id: 1, reason: "x" }, { pane_id: 2, reason: "y" }] }),
  );
  assert.equal(b?.text, "2 de 4 restaurados, 2 não voltaram.");
  assert.deepEqual(b?.details, ["Terminal 1: x", "Terminal 2: y"]);
});

test("pendentes resolvidos: lista vazia volta ao aviso de tudo certo", () => {
  const b = restoreBanner(ev({ stage: "finished", total: 3, done: 3, pending: [] }), 1000, 1000);
  assert.equal(b?.text, "3 terminais restaurados.");
  assert.equal(b?.pending, undefined);
});

test("ações do banner chamam a API certa", async () => {
  const calls: { path: string; body: unknown }[] = [];
  const conn = {
    api: async (path: string, body?: unknown) => {
      calls.push({ path, body });
      return { ok: true, opened: true };
    },
  } as never;
  await answerRestoreInit(conn, "Debian", "run");
  const r = await actOnPending(conn, 3, "retry");
  assert.deepEqual(calls, [
    { path: "/api/restore/answer", body: { distro: "Debian", action: "run" } },
    { path: "/api/restore/pending", body: { pane_id: 3, action: "retry" } },
  ]);
  assert.equal(r.opened, true);
});

test("WSL caiu: pergunta se reabre", () => {
  const b = restoreBanner({ ev: "restore", stage: "ask_reopen", total: 15, done: 0, distro: "Debian" });
  assert.ok(b && b.reopen && b.reopen.count === 15 && b.reopen.distro === "Debian");
  assert.match(b!.text, /15 terminais WSL fecharam/);
});

test("lista de antes guardada: pergunta se restaura", () => {
  const b = restoreBanner({ ev: "restore", stage: "ask_saved", total: 37, done: 0, message: "54580@1796055381" });
  assert.ok(b && b.saved && b.saved.count === 37);
  assert.equal(b!.busy, false);
  assert.match(b!.text, /37 terminais que estavam abertos antes/);
  assert.match(b!.text, /retomar as sessões/);
});

test("lista de antes guardada com um terminal: singular", () => {
  const b = restoreBanner({ ev: "restore", stage: "ask_saved", total: 1, done: 0 });
  assert.match(b!.text, /1 terminal que estava aberto antes/);
});

test("WSL caiu sem memória: sugere aumentar", () => {
  const b = restoreBanner({ ev: "restore", stage: "ask_reopen", total: 3, done: 0, distro: "Debian", low_mem: true, message: "Antes de cair, o WSL tinha só 0,5 GB livres de 16,0 GB." });
  assert.match(b!.text, /0,5 GB livres/);
  assert.match(b!.text, /aumentar a memória do WSL/);
});

test("etapas: conferindo as pastas mostra a etapa 2 e a pasta", () => {
  const b = restoreBanner({ ev: "restore", stage: "dirs", total: 17, done: 0, distro: "Debian", message: "Conferindo a pasta /mnt/k/a (1 de 14)…" });
  assert.equal(b!.steps!.current, 1);
  assert.match(b!.text, /Conferindo a pasta/);
});

test("init passou do tempo: pergunta, sem abrir sozinho, com as três ações", () => {
  const b = restoreBanner(ev({ stage: "init_timeout", distro: "Debian", pane: 41, timeout_sec: 300, total: 17, done: 3 }));
  assert.equal(b!.text, "O init do WSL (Debian) não terminou em 5 min. Os terminais dele ainda não abriram.");
  assert.equal(b!.busy, false);
  assert.deepEqual(b!.initTimeout, { distro: "Debian", pane: 41 });
  assert.equal(b!.steps!.current, 2);
  assert.equal(b!.init, undefined);
  assert.match(restoreBanner(ev({ stage: "init_timeout", distro: "Debian", timeout_sec: 90 }))!.text, /não terminou em 90 s/);
});

test("abriu sem esperar o init: uma frase só, sem parecer que falhou", () => {
  const b = restoreBanner(
    ev({ stage: "finished", total: 17, done: 17, no_init: [{ distro: "Debian", timeout_sec: 300 }] }),
    1_000_000,
    1,
  );
  assert.equal(b!.text, "17 de 17 terminais restaurados, sem esperar o init do WSL Debian (não terminou em 5 min).");
  assert.deepEqual(b!.details, []);
  // com falhas também, as partes seguem depois
  const c = restoreBanner(ev({ stage: "finished", total: 5, done: 4, failed: [{ pane_id: 2, reason: "x" }], no_init: [{ distro: "Debian", timeout_sec: 300 }] }));
  assert.equal(c!.text, "4 de 5 terminais restaurados, sem esperar o init do WSL Debian (não terminou em 5 min), 1 não voltou.");
});

test("o WSL não subiu: pergunta tentar de novo ou desistir, sem dar os terminais por perdidos", () => {
  const b = restoreBanner(ev({ stage: "wsl_down", distro: "Debian", timeout_sec: 300, total: 39, done: 5 }));
  assert.equal(b!.text, "O WSL (Debian) não subiu em 5 min. Os terminais WSL dele continuam guardados e não abriram.");
  assert.equal(b!.busy, false);
  assert.deepEqual(b!.wslDown, { distro: "Debian" });
  assert.equal(b!.steps!.current, 0);
  assert.match(restoreBanner(ev({ stage: "wsl_down", distro: "Debian", timeout_sec: 60 }))!.text, /não subiu em 1 min/);
});

test("resumo: terminais guardados porque o WSL não subiu contam à parte", () => {
  const b = restoreBanner(
    ev({
      stage: "finished",
      total: 39,
      done: 5,
      pending: [
        { pane_id: 1, distro: "Debian", cwd: "/home/dev", keep: true, wsl_down: true },
        { pane_id: 2, distro: "Debian", cwd: "/mnt/x", keep: true, wsl_down: true },
        { pane_id: 3, distro: "Ubuntu", cwd: "/srv" },
      ],
    }),
  );
  assert.equal(b!.text, "5 de 39 restaurados, 2 aguardando o WSL, 1 aguardando a pasta.");
  assert.equal(b!.pending!.length, 3);
});

test("celular: aviso da queda do WSL só com a pergunta aberta", () => {
  const ask: RestoreEvent = { ev: "restore", stage: "ask_reopen", total: 35, done: 0, distro: "Debian" };
  assert.equal(wslDownPhoneText(ask), "O WSL Debian caiu no PC: 35 terminais fecharam. Reabrir nas mesmas pastas e retomar as sessões?");
  assert.match(wslDownPhoneText({ ...ask, total: 1 }) ?? "", /1 terminal fechou/);
  assert.equal(wslDownPhoneText({ ...ask, stage: "finished" }), null);
  assert.equal(wslDownPhoneText(null), null);
});

test("a faixa da queda do WSL não tem Fechar nem some sozinha", () => {
  const ask: RestoreEvent = { ev: "restore", stage: "ask_reopen", total: 3, done: 0, distro: "Debian" };
  // muito tempo depois continua lá (só o resumo "finished" some sozinho)
  const info = restoreBanner(ask, Date.now() + 24 * 3600_000, 0);
  assert.ok(info?.reopen);
  assert.equal(info?.busy, false);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { clock, histText, pausaActive, pausaPanes, resumeText, statusText, waitCounts, type PausaAgent } from "../src/lib/pausa.ts";
import type { PaneInfo } from "../src/lib/types.ts";

const ag = (over: Partial<PausaAgent>): PausaAgent => ({ pane: 1, label: "A", phase: "running", notified: true, status: "terminando", ...over });

test("pausa: etapas ativas", () => {
  for (const s of ["aguardando", "confirmar", "reiniciando", "retomando"] as const) assert.equal(pausaActive(s), true, s);
  for (const s of ["", "concluida", "cancelada", undefined] as const) assert.equal(pausaActive(s), false, String(s));
});

test("pausa: só terminais com agente, com a fase da lista lateral", () => {
  const p = (id: number, over: Partial<PaneInfo>) => ({ pane_id: id, title: "", cwd: "C:/x", ...over }) as PaneInfo;
  const panes = [
    p(3, { agent_name: "claude", title: "Claude Code" }),
    p(1, { title: "cmd.exe" }),
    p(2, { agent_name: "claude", title: "⠂ trabalhando" }),
    p(4, { agent_name: "codex" }),
  ];
  const got = pausaPanes(
    panes,
    (id) => id === 4,
    (id) => (id === 2 ? "Thinking… (esc to interrupt)" : ""),
    (x) => `t${x.pane_id}`,
  );
  assert.deepEqual(
    got.map((x) => [x.pane, x.phase]),
    [
      [2, "running"],
      [3, "ready"],
      [4, "waiting"],
    ],
  );
});

test("pausa: textos de situação", () => {
  assert.deepEqual(statusText(ag({ status: "pronto" })), { text: "pronto", tone: "ok" });
  assert.equal(statusText(ag({ status: "sem_ponte" })).tone, "err");
  assert.equal(statusText(ag({ status: "parado", phase: "waiting" })).text, "aguardando você: só será retomado");
  assert.equal(histText(ag({ hist: "sem_arquivo" }))?.red, true);
  assert.equal(histText(ag({ hist: "sem_arquivo", hist_ok: true }))?.red, false);
  assert.equal(histText(ag({ hist: "grande" }))?.red, false);
  assert.equal(histText(ag({})), null);
  assert.equal(resumeText(ag({ resume: "retomado", continue: "enviado" })), "retomado · mandado continuar");
  assert.equal(resumeText(ag({})), null);
});

test("pausa: contagens e relógio", () => {
  const c = waitCounts([ag({ status: "pronto" }), ag({ status: "pronto_arquivo" }), ag({ status: "terminando" }), ag({ status: "sem_ponte" }), ag({ status: "parado" })]);
  assert.deepEqual(c, { pronto: 2, terminando: 1, semResposta: 1, parados: 1 });
  assert.equal(clock(245), "4:05");
  assert.equal(clock(-3), "0:00");
});

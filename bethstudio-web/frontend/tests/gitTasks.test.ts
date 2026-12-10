import { test } from "node:test";
import assert from "node:assert/strict";
import { archiveRisks, issueNumber, linesToList, repoSideLabel, taskSlug, taskStateSummary } from "../src/lib/gitTasks.ts";

const st = (o: Partial<Parameters<typeof archiveRisks>[0]>) => ({
  exists: true,
  branch: "beth/x",
  upstream: false,
  ahead: 0,
  behind: 0,
  dirty: 0,
  unpushed: 0,
  pane_open: false,
  ...o,
});

test("tarefas: slug igual ao do Go", () => {
  assert.equal(taskSlug("Corrigir ação do botão"), "corrigir-acao-do-botao");
  assert.equal(taskSlug("  --Olá, Mundo!!  "), "ola-mundo");
  assert.equal(taskSlug("!!!"), "");
  assert.equal(taskSlug("abcde ".repeat(20)), "abcde-abcde-abcde-abcde-abcde-abcde-abcd");
});

test("tarefas: número da issue", () => {
  assert.equal(issueNumber("https://github.com/o/r/issues/12"), 12);
  assert.equal(issueNumber("https://git.mcu.com.br/o/r/issues/3#comment"), 3);
  assert.equal(issueNumber("#7"), 7);
  assert.equal(issueNumber("42"), 42);
  assert.equal(issueNumber("abc"), null);
  assert.equal(issueNumber("#0"), null);
});

test("tarefas: resumo do git", () => {
  assert.equal(taskStateSummary(undefined), "…");
  assert.equal(taskStateSummary(st({})), "limpa");
  assert.equal(taskStateSummary(st({ upstream: true, ahead: 2, behind: 1, dirty: 3 })), "2 à frente · 1 atrás · 3 sem commit");
  assert.equal(taskStateSummary(st({ ahead: 1, compare_base: "main" })), "1 à frente de main · não enviada");
  assert.equal(taskStateSummary(st({ error: "a pasta da tarefa não existe mais" })), "a pasta da tarefa não existe mais");
});

test("tarefas: o que se perde ao arquivar", () => {
  assert.deepEqual(archiveRisks(st({})), []);
  const r = archiveRisks(st({ dirty: 1, unpushed: 2, pane_open: true }));
  assert.equal(r.length, 3);
  assert.match(r[0], /1 arquivo com mudanças/);
  assert.match(r[1], /2 commits não enviados/);
  assert.match(r[2], /terminal/);
});

test("tarefas: lado e linhas", () => {
  assert.equal(repoSideLabel("wsl.Ubuntu"), "WSL Ubuntu");
  assert.equal(repoSideLabel("powershell"), "neste computador");
  assert.deepEqual(linesToList(" .env \n\n config/local.json\n"), [".env", "config/local.json"]);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { cleanCode, codeLooksValid, loginActive, loginCanRetry, loginStepText, nickError, statusText, type ClaudeLogin, type ClaudeStoredAccount } from "../src/lib/claudeAccounts.ts";
import { accountTitle, anyPending, profileText, type AiAccount } from "../src/lib/aiAccounts.ts";

const accts: ClaudeStoredAccount[] = [{ id: "0123456789abcdef", nick: "Trabalho", added_at: 1 }];

test("apelido: vazio, longo, repetido e o próprio ao renomear", () => {
  assert.match(nickError("", accts) ?? "", /apelido/);
  assert.match(nickError("x".repeat(41), accts) ?? "", /40/);
  assert.match(nickError(" trabalho ", accts) ?? "", /Já existe/);
  assert.equal(nickError("trabalho", accts, "0123456789abcdef"), null);
  assert.equal(nickError("pessoal", accts), null);
});

test("código colado: espaços e quebras somem; lixo é recusado", () => {
  assert.equal(cleanCode(" abcDEF123#st ate\n"), "abcDEF123#state");
  assert.ok(codeLooksValid("abcDEF123_-#state.~"));
  assert.ok(!codeLooksValid("curto"));
  assert.ok(!codeLooksValid("tem<html>"));
});

test("passos do login e prazo", () => {
  const l: ClaudeLogin = { nick: "t", state: "link", url: "https://claude.ai/oauth/authorize?x", started: 1000, deadline: 1600 };
  assert.ok(loginActive(l));
  assert.match(loginStepText(l, 1000), /Prazo: 10 min/);
  assert.match(loginStepText({ ...l, state: "code" }, 1000), /Esperando/);
  assert.ok(!loginActive({ ...l, state: "done" }));
  assert.match(loginStepText({ ...l, state: "done" }, 1000), /cofre/);
  assert.equal(loginStepText({ ...l, state: "error", error: "o prazo de 10 minutos acabou" }, 2000), "o prazo de 10 minutos acabou");
  assert.ok(!loginActive(null));
});

test("estado da cota", () => {
  assert.equal(statusText({ status: "exhausted", windows: [], at: 1 }), "esgotada");
  assert.equal(statusText({ status: "allowed_warning", windows: [], at: 1 }), "perto do limite");
  assert.equal(statusText({ status: "allowed", windows: [], at: 1 }), "");
  assert.equal(statusText(undefined), "");
});

test("conta guardada na lateral: perfil, esgotada e leitura em andamento", () => {
  const a: AiAccount = { tool: "claude", id: "claude/studio/x", profile: "Trabalho", where: "guardada no Studio", label: "Trabalho", stored: true, status: "exhausted", pending: true };
  assert.equal(profileText(a), "conta guardada no Studio");
  assert.match(accountTitle(a, 1), /Cota esgotada/);
  assert.ok(anyPending([a]));
  assert.ok(!anyPending([{ ...a, pending: false }]));
});

test("erro de login: tentar de novo e últimas linhas", () => {
  const l: ClaudeLogin = { nick: "mcu", state: "error", error: "o Claude encerrou antes de mostrar o link (código de saída 1)", tail: ["Error: x"], started: 1000, deadline: 1600 };
  assert.ok(loginCanRetry(l));
  assert.ok(!loginActive(l));
  assert.match(loginStepText(l, 1010), /código de saída 1/);
  assert.ok(!loginCanRetry({ ...l, state: "done" }));
  assert.ok(!loginCanRetry({ ...l, state: "canceled" }));
  assert.ok(!loginCanRetry(null));
});

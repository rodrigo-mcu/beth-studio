import { test } from "node:test";
import assert from "node:assert/strict";
import { detectQuotaStop, quotaStopStep, quotaStopBody } from "../src/lib/quotaStop.ts";

// Tela de exemplo: histórico em cima, mensagem de limite e a caixa de entrada embaixo.
const claudeBox = ["╭──────────────────────────────╮", "│ >                            │", "╰──────────────────────────────╯", "  ? for shortcuts"];
const screen = (...lines: string[]) => ["● Fiz a alteração no arquivo.", "", ...lines, "", ...claudeBox].join("\n");

test("Claude Code: frases de limite são reconhecidas, com a hora de volta", () => {
  const cases: [string, string | undefined][] = [
    ["  ⎿  Claude usage limit reached. Your limit will reset at 3pm (America/Sao_Paulo).", "3pm (America/Sao_Paulo)"],
    ["5-hour limit reached ∙ resets 3pm", "3pm"],
    ["Weekly limit reached ∙ resets Dec 12, 9am", "Dec 12, 9am"],
    ["  ⎿  Limit reached · resets at 15:00", "15:00"],
    ["You've hit your limit · resets 11pm (America/Sao_Paulo)", "11pm (America/Sao_Paulo)"],
    ["CLAUDE USAGE LIMIT REACHED", undefined],
  ];
  for (const [line, when] of cases) {
    const r = detectQuotaStop(screen(line));
    assert.ok(r, `deveria reconhecer: ${line}`);
    assert.equal(r.resetsAt, when, line);
  }
});

test("Codex: usage limit com 'try again at/in'", () => {
  const a = detectQuotaStop(screen("■ You've hit your usage limit. Upgrade to Pro (https://openai.com/chatgpt/pricing) or try again at 3:05 PM."));
  assert.ok(a);
  assert.equal(a.resetsAt, "3:05 PM");
  const b = detectQuotaStop(screen("■ You've hit your usage limit. Try again in 2 hours 13 minutes."));
  assert.ok(b);
  assert.equal(b.resetsAt, "2 hours 13 minutes");
  assert.ok(detectQuotaStop(screen("error: usage limit reached for this account")));
});

test("genéricas: rate limit atingido e cota excedida", () => {
  assert.ok(detectQuotaStop(screen('API Error: 429 {"type":"error","error":{"type":"rate_limit_error","message":"..."}}')));
  assert.ok(detectQuotaStop(screen("Error: rate limit exceeded")));
  assert.ok(detectQuotaStop(screen("Error: Quota exceeded for this project")));
  assert.ok(detectQuotaStop(screen("You exceeded your current quota, please check your plan")));
});

test("falso positivo: diff ou código que só cita a frase", () => {
  assert.equal(detectQuotaStop(screen("     12 +  if (msg.includes('rate limit exceeded')) retry();")), null);
  assert.equal(detectQuotaStop(screen("     40 -  // usage limit reached: wait")), null);
  assert.equal(detectQuotaStop(screen("@@ -1,3 +1,4 @@ usage limit reached")), null);
  assert.equal(detectQuotaStop(screen("+ throw new Error(\"Claude usage limit reached\")")), null);
  assert.equal(detectQuotaStop(screen('O Studio mostra um aviso quando aparece "usage limit reached" na tela.')), null);
  assert.equal(detectQuotaStop(screen("Procure por `rate limit exceeded` no log.")), null);
});

test("identificador de erro de API só vale numa linha de erro de API", () => {
  assert.equal(detectQuotaStop(screen('  if (err.type === "rate_limit_error") return;')), null);
  assert.ok(detectQuotaStop(screen('429 {"error":{"code":"insufficient_quota"}}')));
});

test("falso positivo: prosa que só fala de rate limit, sem limite atingido", () => {
  assert.equal(detectQuotaStop(screen("● Adicionei um rate limit de 10 req/s na API.")), null);
  assert.equal(detectQuotaStop(screen("● Configurei a quota do bucket.")), null);
});

test("só o final da tela conta: mensagem antiga lá em cima é ignorada", () => {
  const old = ["Claude usage limit reached. Your limit will reset at 3pm."];
  for (let i = 0; i < 40; i++) old.push(`linha ${i} do trabalho novo`);
  assert.equal(detectQuotaStop(old.join("\n") + "\n" + claudeBox.join("\n")), null);
  assert.equal(detectQuotaStop(""), null);
  assert.equal(detectQuotaStop(undefined), null);
});

test("quotaStopStep: avisa uma vez por episódio e rearma quando o agente volta a trabalhar", () => {
  const stop = { matched: "5-hour limit reached", resetsAt: "3pm" };
  // primeira leitura do pane já parado: avisa (o pane pode estar em outra aba)
  let r = quotaStopStep(new Set(), [{ pane: 1, stop, working: false }]);
  assert.deepEqual(r.alerts.map((a) => a.pane), [1]);
  // mesma tela de novo: não repete
  r = quotaStopStep(r.alerted, [{ pane: 1, stop, working: false }]);
  assert.equal(r.alerts.length, 0);
  // mensagem some da cauda mas o agente não voltou a trabalhar: continua sem repetir
  r = quotaStopStep(r.alerted, [{ pane: 1, stop: null, working: false }]);
  assert.equal(r.alerts.length, 0);
  r = quotaStopStep(r.alerted, [{ pane: 1, stop, working: false }]);
  assert.equal(r.alerts.length, 0);
  // voltou a trabalhar: rearma
  r = quotaStopStep(r.alerted, [{ pane: 1, stop: null, working: true }]);
  assert.equal(r.alerted.has(1), false);
  r = quotaStopStep(r.alerted, [{ pane: 1, stop, working: false }]);
  assert.deepEqual(r.alerts.map((a) => a.pane), [1]);
  // tela trabalhando com a frase antiga ainda visível: não avisa
  r = quotaStopStep(new Set(), [{ pane: 2, stop, working: true }]);
  assert.equal(r.alerts.length, 0);
});

test("quotaStopStep: pane que sumiu sai do conjunto", () => {
  const r = quotaStopStep(new Set([5, 6]), [{ pane: 6, stop: null, working: false }]);
  assert.deepEqual([...r.alerted], [6]);
});

test("quotaStopBody: diz qual terminal, que foi cota, e quando volta", () => {
  assert.equal(quotaStopBody("Claude · api", { matched: "x", resetsAt: "3pm" }), "Claude · api parou: acabou a cota de uso. Volta: 3pm.");
  assert.equal(quotaStopBody("Terminal 4", { matched: "x" }), "Terminal 4 parou: acabou a cota de uso.");
});

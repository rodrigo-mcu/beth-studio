import { test } from "node:test";
import assert from "node:assert/strict";
import { ageText, limitAlerts, limitLevel, limitTitle, providerName, resetText, type LimitEntry } from "../src/lib/usageLimits.ts";

const NOW = 1_000_000;
const entry = (over: Partial<LimitEntry> = {}): LimitEntry => ({
  provider: "claude",
  source: "statusline do Claude Code",
  exact: true,
  at: NOW - 12,
  five_hour: { used_pct: 71, window_min: 300, resets_at: NOW + 2 * 3600 + 14 * 60 },
  week: { used_pct: 30, window_min: 10080, resets_at: NOW + 3 * 86400 + 4 * 3600 },
  ...over,
});

test("faixas de cor", () => {
  assert.equal(limitLevel(0), "ok");
  assert.equal(limitLevel(69), "ok");
  assert.equal(limitLevel(70), "warn");
  assert.equal(limitLevel(89), "warn");
  assert.equal(limitLevel(90), "err");
});

test("texto de renovação", () => {
  assert.equal(resetText(NOW + 2 * 3600 + 14 * 60, NOW), "renova em 2h14");
  assert.equal(resetText(NOW + 5 * 3600 + 5 * 60, NOW), "renova em 5h05");
  assert.equal(resetText(NOW + 12 * 60, NOW), "renova em 12 min");
  assert.equal(resetText(NOW + 10, NOW), "renova em 1 min");
  assert.equal(resetText(NOW + 3 * 86400 + 4 * 3600, NOW), "renova em 3d 4h");
  assert.equal(resetText(NOW - 1, NOW), "renovou");
  assert.equal(resetText(0, NOW), "");
});

test("idade do dado", () => {
  assert.equal(ageText(NOW - 12, NOW), "há 12 s");
  assert.equal(ageText(NOW - 300, NOW), "há 5 min");
  assert.equal(ageText(NOW - 7200, NOW), "há 2 h");
  assert.equal(ageText(NOW - 4 * 86400, NOW), "há 4 d");
  assert.equal(ageText(NOW + 50, NOW), "há 0 s");
});

test("nome do provedor e da conta", () => {
  assert.equal(providerName({ provider: "codex" }), "Codex");
  assert.equal(providerName({ provider: "claude", account: "default" }), "Claude");
  assert.equal(providerName({ provider: "claude", account: "work" }), "Claude (work)");
});

test("dica: fonte, idade, e 'estimativa' quando não é exato", () => {
  const t = limitTitle(entry(), NOW);
  assert.match(t, /5 horas: 71% — renova em 2h14/);
  assert.match(t, /Semana: 30% — renova em 3d 4h/);
  assert.match(t, /dado de statusline do Claude Code, atualizado há 12 s/);
  assert.match(limitTitle(entry({ exact: false, source: "transcripts" }), NOW), /estimativa a partir de transcripts/);
  const exp = limitTitle(entry({ week: { used_pct: 0, resets_at: NOW - 5, expired: true } }), NOW);
  assert.match(exp, /Semana: janela renovada/);
  assert.match(limitTitle(entry({ week: undefined }), NOW), /Semana: sem dado/);
});

test("avisos: 80 e 95 uma vez por janela", () => {
  let e = [entry({ five_hour: { used_pct: 79, resets_at: NOW + 3600 } })];
  let r = limitAlerts(e, {}, NOW);
  assert.equal(r.alerts.length, 0);
  e = [entry({ five_hour: { used_pct: 81, resets_at: NOW + 3600 } })];
  r = limitAlerts(e, r.seen, NOW);
  assert.deepEqual(r.alerts.map((a) => a.threshold), [80]);
  r = limitAlerts(e, r.seen, NOW); // de novo: nada
  assert.equal(r.alerts.length, 0);
  e = [entry({ five_hour: { used_pct: 96, resets_at: NOW + 3600 } })];
  r = limitAlerts(e, r.seen, NOW);
  assert.deepEqual(r.alerts.map((a) => a.threshold), [95]);
  assert.match(r.alerts[0].title, /Claude: 96%/);
  r = limitAlerts(e, r.seen, NOW);
  assert.equal(r.alerts.length, 0);
});

test("avisos: pulou direto para 95 avisa só 95; janela nova avisa de novo", () => {
  const w = (pct: number, rst: number) => [entry({ five_hour: { used_pct: pct, resets_at: rst } })];
  let r = limitAlerts(w(97, NOW + 100), {}, NOW);
  assert.deepEqual(r.alerts.map((a) => a.threshold), [95]);
  r = limitAlerts(w(85, NOW + 5 * 3600), r.seen, NOW); // janela nova (resets_at diferente)
  assert.deepEqual(r.alerts.map((a) => a.threshold), [80]);
});

test("avisos: janela renovada ou vencida não avisa e some do seen", () => {
  const r = limitAlerts([entry({ five_hour: { used_pct: 99, resets_at: NOW - 1 }, week: { used_pct: 0, resets_at: NOW + 9, expired: true } })], { velho: 95 }, NOW);
  assert.equal(r.alerts.length, 0);
  assert.deepEqual(r.seen, {});
});

test("avisos: semana e contas separadas", () => {
  const r = limitAlerts(
    [
      entry({ week: { used_pct: 90, resets_at: NOW + 99 } }),
      entry({ account: "work", five_hour: { used_pct: 82, resets_at: NOW + 99 } }),
    ],
    {},
    NOW,
  );
  assert.equal(r.alerts.length, 2);
  assert.match(r.alerts[0].body, /uma semana/);
  assert.match(r.alerts[1].title, /Claude \(work\)/);
});

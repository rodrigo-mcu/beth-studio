import { test } from "node:test";
import assert from "node:assert/strict";
import {
  accountResetAt,
  agentRunning,
  emptyResumeState,
  inputBoxText,
  isUserTyping,
  loadResumePrefs,
  parseResetAt,
  resumeCancel,
  resumeCheck,
  resumeChipText,
  resumeDue,
  resumeFollowUp,
  resumePrune,
  resumeSent,
  resumeTrack,
  RESUME_SPREAD_MS,
  type ResumeObs,
} from "../src/lib/quotaResume.ts";
import type { LimitEntry } from "../src/lib/usageLimits.ts";

const MIN = 60_000;
const HOUR = 60 * MIN;

test("preferências: desligado por padrão, texto e margem saneados", () => {
  assert.deepEqual(loadResumePrefs(null), { on: false, text: "continue", marginMin: 2 });
  assert.deepEqual(loadResumePrefs("lixo"), { on: false, text: "continue", marginMin: 2 });
  assert.deepEqual(loadResumePrefs(JSON.stringify({ on: true, text: "  segue  ", marginMin: 5 })), { on: true, text: "segue", marginMin: 5 });
  // texto vazio volta ao padrão; quebra de linha vira espaço; margem fora da faixa é presa
  assert.deepEqual(loadResumePrefs(JSON.stringify({ on: 1, text: "", marginMin: 99 })), { on: true, text: "continue", marginMin: 30 });
  assert.equal(loadResumePrefs(JSON.stringify({ text: "a\nb" })).text, "a b");
  assert.equal(loadResumePrefs(JSON.stringify({ marginMin: -3 })).marginMin, 0);
  assert.equal(loadResumePrefs(JSON.stringify({ text: "x".repeat(500) })).text.length, 200);
});

test("hora de volta relativa: conta a partir de agora", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  assert.equal(parseResetAt("2 hours 13 minutes", now), now + 2 * HOUR + 13 * MIN);
  assert.equal(parseResetAt("in 45 minutes", now), now + 45 * MIN);
  assert.equal(parseResetAt("1h 20m", now), now + HOUR + 20 * MIN);
  assert.equal(parseResetAt("30 seconds", now), now + 30_000);
  assert.equal(parseResetAt("2 days", now), now + 48 * HOUR);
});

test("hora de volta absoluta com fuso entre parênteses", () => {
  // 12:00 UTC = 09:00 em São Paulo (UTC-3)
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  assert.equal(parseResetAt("3pm (America/Sao_Paulo)", now), Date.UTC(2026, 11, 9, 18, 0, 0));
  assert.equal(parseResetAt("11pm (America/Sao_Paulo)", now), Date.UTC(2026, 11, 10, 2, 0, 0));
  assert.equal(parseResetAt("15:00 (UTC)", now), Date.UTC(2026, 11, 9, 15, 0, 0));
  // já passou hoje: amanhã
  assert.equal(parseResetAt("8am (America/Sao_Paulo)", now), Date.UTC(2026, 11, 10, 11, 0, 0));
  // com data
  assert.equal(parseResetAt("Dec 12, 9am (America/Sao_Paulo)", now), Date.UTC(2026, 11, 12, 12, 0, 0));
  // virada de ano
  assert.equal(parseResetAt("Jan 2, 9:30am (UTC)", Date.UTC(2026, 11, 30, 12, 0, 0)), Date.UTC(2027, 0, 2, 9, 30, 0));
  // mais de 8 dias à frente: não confia
  assert.equal(parseResetAt("Jan 2, 9:30am (UTC)", now), null);
});

test("hora de volta sem fuso usa o relógio local", () => {
  const now = new Date(2026, 11, 9, 9, 0, 0).getTime();
  assert.equal(parseResetAt("3:05 PM", now), new Date(2026, 11, 9, 15, 5, 0).getTime());
  assert.equal(parseResetAt("at 15:00", now), new Date(2026, 11, 9, 15, 0, 0).getTime());
  assert.equal(parseResetAt("7am", now), new Date(2026, 11, 10, 7, 0, 0).getTime());
});

test("hora de volta desconhecida ou absurda: null", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  assert.equal(parseResetAt(undefined, now), null);
  assert.equal(parseResetAt("", now), null);
  assert.equal(parseResetAt("soon", now), null);
  assert.equal(parseResetAt("25:99", now), null);
  assert.equal(parseResetAt("40 days", now), null);
  assert.equal(parseResetAt("3pm (Nowhere/Nada)", now), null);
});

const entry = (provider: "claude" | "codex", fiveUsed: number, fiveReset: number, weekUsed = 10, weekReset = 0, account?: string): LimitEntry => ({
  provider,
  account,
  source: "x",
  exact: true,
  at: 0,
  five_hour: { used_pct: fiveUsed, resets_at: fiveReset },
  week: { used_pct: weekUsed, resets_at: weekReset },
});

test("hora da conta: uma conta do provedor com janela cheia", () => {
  const now = 1_000_000;
  assert.equal(accountResetAt([entry("claude", 100, now + 3600)], "claude", now), (now + 3600) * 1000);
  // semana cheia vale mais (é a que segura)
  assert.equal(accountResetAt([entry("claude", 100, now + 3600, 99, now + 86400)], "claude", now), (now + 86400) * 1000);
  // nenhuma janela cheia, outro provedor, já renovou, ou várias contas: não sabe
  assert.equal(accountResetAt([entry("claude", 50, now + 3600)], "claude", now), null);
  assert.equal(accountResetAt([entry("codex", 100, now + 3600)], "claude", now), null);
  assert.equal(accountResetAt([entry("claude", 100, now - 5)], "claude", now), null);
  assert.equal(accountResetAt([entry("claude", 100, now + 3600, 10, 0, "a"), entry("claude", 100, now + 7200, 10, 0, "b")], "claude", now), null);
  assert.equal(accountResetAt([], "claude", now), null);
});

test("teclas reais contam; relatório de foco e de mouse não", () => {
  assert.equal(isUserTyping("a"), true);
  assert.equal(isUserTyping("\r"), true);
  assert.equal(isUserTyping("\x1b[A"), true);
  assert.equal(isUserTyping("\x1b[I"), false);
  assert.equal(isUserTyping("\x1b[O"), false);
  assert.equal(isUserTyping("\x1b[<0;10;5M\x1b[<0;10;5m"), false);
  assert.equal(isUserTyping("\x1b[M !!"), false);
  assert.equal(isUserTyping(""), false);
});

const box = (inner: string) => ["╭──────────────────────────────╮", `│ ${inner}`.padEnd(31) + "│", "╰──────────────────────────────╯", "  ? for shortcuts"];
const limitLine = "5-hour limit reached ∙ resets 3pm";
const scr = (...lines: string[]) => ["● Fiz a alteração.", "", limitLine, "", ...lines].join("\r\n");

test("caixa de entrada: texto digitado conta; sugestão esmaecida não", () => {
  assert.equal(inputBoxText(scr(...box("> "))), "");
  assert.equal(inputBoxText(scr(...box("> faz o deploy"))), "faz o deploy");
  assert.equal(inputBoxText(scr(...box(`> \x1b[2mTry "refactor"\x1b[22m`))), "");
  assert.equal(inputBoxText(scr(...box(`> \x1b[90mTry "x"\x1b[39m`))), "");
  // Claude Code 2.1.356: a sugestão vem em cinza, sem o esmaecido
  assert.equal(inputBoxText(scr(...box("\x1b[39m> \x1b[38:2::95:95:95mpode publicar\x1b[39m"))), "");
  assert.equal(inputBoxText(scr(...box("\x1b[38:2::95:95:95m> meu texto"))), "meu texto");
  assert.equal(inputBoxText(scr(...box("> \x1b[38:2::2:2:2mmeu texto"))), "meu texto");
  assert.equal(inputBoxText(scr(`\x1b[1m›\x1b[0m oi`, "", "  ⏎ send")), "oi");
  assert.equal(inputBoxText(scr("$ ")), "");
});

const obs = (pane: number, o: Partial<ResumeObs> = {}): ResumeObs => ({
  pane,
  agent: "claude",
  stop: { matched: "limit reached", resetsAt: "3pm (UTC)" },
  working: false,
  ...o,
});

test("planeja uma vez por episódio, com a margem; rearma quando volta a trabalhar", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "continue", marginMin: 2 };
  let r = resumeTrack(emptyResumeState(), [obs(1)], now, prefs);
  assert.equal(r.events.length, 1);
  assert.equal(r.events[0].kind, "planned");
  assert.equal(r.state.plans[1].dueAt, Date.UTC(2026, 11, 9, 15, 2, 0));
  assert.equal(r.state.plans[1].source, "tela");
  // mesma tela de novo: nada novo
  r = resumeTrack(r.state, [obs(1)], now + 1000, prefs);
  assert.equal(r.events.length, 0);
  // voltou a trabalhar: plano some (sem aviso), episódio acaba
  r = resumeTrack(r.state, [obs(1, { stop: null, working: true })], now + 2000, prefs);
  assert.equal(r.state.plans[1], undefined);
  assert.equal(r.events.length, 0);
  r = resumeTrack(r.state, [obs(1)], now + 3000, prefs);
  assert.equal(r.events[0]?.kind, "planned");
});

test("a hora da conta vence a da tela", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const r = resumeTrack(emptyResumeState(), [obs(1, { accountResetAt: now + HOUR })], now, { on: true, text: "c", marginMin: 0 });
  assert.equal(r.state.plans[1].dueAt, now + HOUR);
  assert.equal(r.state.plans[1].source, "conta");
});

test("sem hora conhecida, agente que não é Claude/Codex ou opção desligada: não planeja", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 2 };
  assert.equal(resumeTrack(emptyResumeState(), [obs(1, { stop: { matched: "x" } })], now, prefs).events.length, 0);
  assert.equal(resumeTrack(emptyResumeState(), [obs(1, { agent: "grok" })], now, prefs).events.length, 0);
  assert.equal(resumeTrack(emptyResumeState(), [obs(1, { agent: "" })], now, prefs).events.length, 0);
  assert.equal(resumeTrack(emptyResumeState(), [obs(1)], now, { ...prefs, on: false }).events.length, 0);
  // sem hora: o episódio fica marcado (não tenta a cada tela)
  const s = resumeTrack(emptyResumeState(), [obs(1, { stop: { matched: "x" } })], now, prefs).state;
  assert.equal(resumeTrack(s, [obs(1)], now + 1000, prefs).events.length, 0);
});

test("relativa conta do início do episódio, não de cada tela", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  const r = resumeTrack(emptyResumeState(), [obs(1, { stop: { matched: "x", resetsAt: "2 hours" } })], now, prefs);
  const again = resumeTrack(r.state, [obs(1, { stop: { matched: "x", resetsAt: "2 hours" } })], now + 30 * MIN, prefs);
  assert.equal(again.state.plans[1].dueAt, now + 2 * HOUR);
});

test("vencidos saem um por vez, em ordem, com intervalo entre terminais", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  let s = resumeTrack(emptyResumeState(), [obs(2), obs(1), obs(3, { stop: { matched: "x", resetsAt: "4pm (UTC)" } })], now, prefs).state;
  const due = Date.UTC(2026, 11, 9, 15, 0, 0);
  assert.equal(resumeDue(s, due - 1), null);
  assert.equal(resumeDue(s, due), 1);
  s = resumeSent(s, 1, due);
  assert.equal(resumeDue(s, due + 1000), null); // espera o intervalo
  assert.equal(resumeDue(s, due + RESUME_SPREAD_MS), 2);
  s = resumeSent(s, 2, due + RESUME_SPREAD_MS);
  assert.equal(resumeDue(s, due + 2 * RESUME_SPREAD_MS), null); // o 3 é às 16h
  assert.ok(RESUME_SPREAD_MS >= 5000);
});

test("no máximo 1 envio por episódio; parou de novo logo depois: só avisa", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  let s = resumeTrack(emptyResumeState(), [obs(1)], now, prefs).state;
  const due = Date.UTC(2026, 11, 9, 15, 0, 0);
  s = resumeSent(s, 1, due);
  // mesma tela de limite (não voltou a trabalhar): não planeja de novo
  let r = resumeTrack(s, [obs(1)], due + 5000, prefs);
  assert.equal(r.events.length, 0);
  assert.equal(resumeDue(r.state, due + HOUR), null);
  // trabalhou e parou de novo em 10 min: desiste, avisa
  r = resumeTrack(r.state, [obs(1, { stop: null, working: true })], due + 6000, prefs);
  r = resumeTrack(r.state, [obs(1, { stop: { matched: "limit reached", resetsAt: "8pm (UTC)" } })], due + 10 * MIN, prefs);
  assert.equal(r.events.length, 1);
  assert.equal(r.events[0].kind, "refail");
  assert.equal(r.state.plans[1], undefined);
  // depois de muito tempo trabalhando, um limite novo volta a planejar
  r = resumeTrack(r.state, [obs(1, { stop: null, working: true })], due + 3 * HOUR, prefs);
  r = resumeTrack(r.state, [obs(1, { stop: { matched: "x", resetsAt: "11pm (UTC)" } })], due + 4 * HOUR, prefs);
  assert.equal(r.events[0]?.kind, "planned");
});

test("conferência 3 min depois do envio: ainda no limite = avisa uma vez", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  let s = resumeTrack(emptyResumeState(), [obs(1)], now, prefs).state;
  s = resumeSent(s, 1, now + HOUR);
  const last = new Map([[1, obs(1)]]);
  assert.deepEqual(resumeFollowUp(s, now + HOUR + MIN, last).panes, []);
  const f = resumeFollowUp(s, now + HOUR + 3 * MIN, last);
  assert.deepEqual(f.panes, [1]);
  assert.deepEqual(resumeFollowUp(f.state, now + HOUR + 4 * MIN, last).panes, []);
  // se voltou a trabalhar, não avisa
  const s2 = resumeSent(resumeTrack(emptyResumeState(), [obs(2)], now, prefs).state, 2, now + HOUR);
  assert.deepEqual(resumeFollowUp(s2, now + HOUR + 3 * MIN, new Map([[2, obs(2, { stop: null, working: true })]])).panes, []);
});

test("cancelar vale para o episódio; terminal fechado sai do estado", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  let s = resumeTrack(emptyResumeState(), [obs(1), obs(2)], now, prefs).state;
  s = resumeCancel(s, 1);
  assert.equal(s.plans[1], undefined);
  assert.equal(resumeTrack(s, [obs(1)], now + 1000, prefs).events.length, 0);
  s = resumePrune(s, new Set([1]));
  assert.equal(s.plans[2], undefined);
});

test("conferência na hora: só envia com tudo certo", () => {
  const plan = { pane: 1, agent: "claude", resetAt: 0, dueAt: 0, source: "tela" as const, createdAt: 1000, sig: "" };
  const good = scr(...box("> "));
  const base = { plan, agentName: "claude", screen: good, fresh: true, waiting: false, typedAt: 0, title: "✳ Claude Code" };
  assert.equal(resumeCheck(base), null);
  assert.match(resumeCheck({ ...base, agentName: undefined }) ?? "", /fechado|sumiu|agente/);
  assert.match(resumeCheck({ ...base, agentName: "codex" }) ?? "", /agente/);
  assert.match(resumeCheck({ ...base, fresh: false }) ?? "", /tela/);
  assert.match(resumeCheck({ ...base, screen: scr(...box("> ")).replace(limitLine, "tudo certo") }) ?? "", /limite/);
  assert.match(resumeCheck({ ...base, title: "⠂ Claude Code" }) ?? "", /trabalh/);
  assert.match(resumeCheck({ ...base, waiting: true }) ?? "", /resposta|permiss/);
  assert.match(resumeCheck({ ...base, screen: good + "\r\nDo you want to proceed?\r\n❯ 1. Yes" }) ?? "", /resposta|permiss|escolha/);
  assert.match(resumeCheck({ ...base, typedAt: 2000 }) ?? "", /digit/);
  assert.equal(resumeCheck({ ...base, typedAt: 500 }), null);
  assert.match(resumeCheck({ ...base, screen: scr(...box("> meu texto")) }) ?? "", /texto/);
});

test("selo: hora local curta", () => {
  const t = new Date(2026, 11, 9, 15, 2, 0).getTime();
  assert.equal(resumeChipText(t), "Continua às 15:02");
});

test("trabalhando: spinner ou rodapé de trabalho; o ✳ parado do Claude não conta", () => {
  assert.equal(agentRunning("✳ Claude Code", "5-hour limit reached ∙ resets 3pm"), false);
  assert.equal(agentRunning("⠂ Claude Code", ""), true);
  assert.equal(agentRunning("✳ x", "✻ Thinking… (esc to interrupt)"), true);
});

test("a mensagem antiga ainda na tela depois de continuar não é uma parada nova", () => {
  const now = Date.UTC(2026, 11, 9, 12, 0, 0);
  const prefs = { on: true, text: "c", marginMin: 0 };
  let s = resumeTrack(emptyResumeState(), [obs(1)], now, prefs).state;
  s = resumeSent(s, 1, now + 3 * HOUR);
  let r = resumeTrack(s, [obs(1, { stop: null, working: true })], now + 3 * HOUR + 5000, prefs);
  // turno curto: a linha de limite antiga continua nas últimas linhas
  r = resumeTrack(r.state, [obs(1)], now + 3 * HOUR + 60_000, prefs);
  assert.equal(r.events.length, 0);
  // um limite novo (outra hora de volta) logo depois é falha seguida
  r = resumeTrack(r.state, [obs(1, { stop: null, working: true })], now + 3 * HOUR + 70_000, prefs);
  r = resumeTrack(r.state, [obs(1, { stop: { matched: "limit reached", resetsAt: "8pm (UTC)" } })], now + 3 * HOUR + 5 * MIN, prefs);
  assert.equal(r.events[0]?.kind, "refail");
});

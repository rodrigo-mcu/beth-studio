import { test } from "node:test";
import assert from "node:assert/strict";
import {
  accountPeak,
  accountTitle,
  groupByTool,
  mainWindows,
  pctText,
  resetClock,
  windowLevel,
  windowPct,
  windowRenew,
  type AiAccount,
} from "../src/lib/aiAccounts.ts";

const at = (y: number, mo: number, d: number, h: number, mi = 0) => Math.floor(new Date(y, mo - 1, d, h, mi).getTime() / 1000);
const NOW = at(2026, 12, 15, 15, 0); // terça

const claude: AiAccount = {
  tool: "claude",
  id: "claude/Windows/padrão",
  profile: "padrão",
  where: "Windows",
  label: "rodrigo",
  email: "rodrigo@exemplo.com",
  plan: "Max 20x",
  active: true,
  windows: [
    { key: "5h", label: "5 horas", used_pct: 42.4, resets_at: at(2026, 12, 15, 17, 0) },
    { key: "semana", label: "Semana", used_pct: 91, resets_at: at(2026, 12, 17, 5, 0) },
  ],
  at: NOW - 180,
  source: "API de uso da conta",
};
const trabalho: AiAccount = {
  tool: "claude",
  id: "claude/Windows/claude-max1",
  profile: "claude-max1",
  where: "Windows",
  label: "claude-max1",
  email: "trabalho@exemplo.com",
  windows: [
    { key: "5h", label: "5 horas", used_pct: 0, idle: true },
    { key: "semana", label: "Semana", used_pct: 76, resets_at: at(2026, 12, 16, 9, 30) },
  ],
  at: NOW - 60,
};
const cursor: AiAccount = { tool: "cursor", id: "cursor/x", profile: "editor", where: "Windows", label: "dev", email: "dev@exemplo.com", no_data: "o Cursor não grava a cota no PC" };
const codex: AiAccount = {
  tool: "codex",
  id: "codex/x",
  profile: "padrão",
  where: "WSL Debian",
  label: "dev",
  windows: [{ key: "5h", label: "5 horas", used_pct: 30, resets_at: NOW - 10, expired: true }],
};

test("faixas: as mesmas do Medidor de limites (70 e 90)", () => {
  assert.equal(windowLevel({ key: "5h", label: "", used_pct: 69 }), "ok");
  assert.equal(windowLevel({ key: "5h", label: "", used_pct: 70 }), "warn");
  assert.equal(windowLevel({ key: "5h", label: "", used_pct: 89.6 }), "err"); // arredonda para 90
  assert.equal(windowLevel({ key: "5h", label: "", used_pct: 0, idle: true }), "ok");
  assert.equal(windowLevel({ key: "5h", label: "", used_pct: 50, expired: true }), "none");
  assert.equal(windowLevel(undefined), "none");
});

test("percentual: limites, ociosa e renovada", () => {
  assert.equal(windowPct({ key: "5h", label: "", used_pct: 142 }), 100);
  assert.equal(windowPct({ key: "5h", label: "", used_pct: -3 }), 0);
  assert.equal(pctText(claude.windows![0]), "42%");
  assert.equal(pctText(trabalho.windows![0]), "0%");
  assert.equal(pctText(codex.windows![0]), "—");
});

test("pior janela da conta", () => {
  assert.deepEqual(accountPeak(claude), { pct: 91, level: "err" });
  assert.deepEqual(accountPeak(trabalho), { pct: 76, level: "warn" });
  assert.deepEqual(accountPeak(cursor), { pct: null, level: "none" });
  assert.deepEqual(accountPeak(codex), { pct: null, level: "none" });
});

test("renovação: relativa e hora local", () => {
  assert.equal(resetClock(at(2026, 12, 15, 17, 0), NOW), "hoje 17:00");
  assert.equal(resetClock(at(2026, 12, 16, 9, 30), NOW), "amanhã 09:30");
  assert.equal(resetClock(at(2026, 12, 17, 5, 0), NOW), "qui 05:00");
  assert.equal(resetClock(at(2026, 12, 28, 5, 0), NOW), "28/12 05:00");
  assert.equal(windowRenew(claude.windows![0], NOW), "renova em 2h00 (hoje 17:00)");
  assert.equal(windowRenew(trabalho.windows![0], NOW), "ainda não começou");
  assert.equal(windowRenew(codex.windows![0], NOW), "renovou; aguardando leitura nova");
});

test("dica do hover traz e-mail, perfil, plano e limites; sem dados traz o motivo", () => {
  const t = accountTitle(claude, NOW);
  assert.match(t, /Claude: rodrigo@exemplo.com/);
  assert.match(t, /Perfil padrão, Windows/);
  assert.match(t, /Plano: Max 20x/);
  assert.match(t, /5 horas: 42%, renova em 2h00 \(hoje 17:00\)/);
  assert.match(t, /Semana: 91%/);
  assert.match(t, /Atualizado há 3 min, API de uso da conta/);
  assert.match(t, /em uso/);
  const c = accountTitle(cursor, NOW);
  assert.match(c, /Sem dados: o Cursor não grava a cota no PC/);
  assert.doesNotMatch(c, /5 horas/);
});

test("agrupa por ferramenta com a conta em uso primeiro", () => {
  const g = groupByTool([cursor, trabalho, codex, claude]);
  assert.deepEqual(
    g.map((x) => [x.tool, x.accounts.map((a) => a.id)]),
    [
      ["claude", ["claude/Windows/padrão", "claude/Windows/claude-max1"]],
      ["codex", ["codex/x"]],
      ["cursor", ["cursor/x"]],
    ],
  );
  assert.equal(g[0].name, "Claude");
});

test("janelas principais: 5 h e semana, ou a primeira longa", () => {
  assert.equal(mainWindows(claude).week?.label, "Semana");
  const only = mainWindows({ ...codex, windows: [{ key: "outro", label: "3 dias", used_pct: 10 }] });
  assert.equal(only.short, undefined);
  assert.equal(only.week?.label, "3 dias");
});

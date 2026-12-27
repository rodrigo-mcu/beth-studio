import { test } from "node:test";
import assert from "node:assert/strict";
import {
  accountMatches,
  accountPeak,
  goKeyMode,
  removeStoredCall,
  textMatches,
  accountTitle,
  groupByTool,
  hiddenText,
  mainWindows,
  profileText,
  removeActions,
  splitNoLogin,
  subscriptionOrder,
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

test("cartão juntado: as duas origens na linha de baixo", () => {
  assert.equal(profileText({ ...claude, where: "Windows, WSL Debian", also_stored: true, stored_id: "a1" }), "perfil padrão, Windows, WSL Debian · também guardada no Studio");
  assert.equal(profileText({ ...claude, stored: true, stored_id: "a1" }), "conta guardada no Studio");
  assert.equal(profileText(claude), "perfil padrão, Windows");
});

test("remover da lista: perfil só oculta, guardada apaga o token, juntado oferece os dois", () => {
  assert.deepEqual(removeActions(claude), { hide: true, removeStored: false });
  assert.deepEqual(removeActions({ ...claude, stored: true, stored_id: "a1" }), { hide: false, removeStored: true });
  assert.deepEqual(removeActions({ ...claude, also_stored: true, stored_id: "a1" }), { hide: true, removeStored: true });
});

test("perfis sem login vão para o rodapé; vencido e guardada continuam", () => {
  const muse: AiAccount = { tool: "claude", id: "claude/Windows/claude-muse", profile: "claude-muse", where: "Windows", label: "claude-muse", no_login: true, no_data: "sem login" };
  const vencido: AiAccount = { ...muse, id: "claude/WSL/claude-max3", no_login: false, no_data: "login vencido: abra o Claude" };
  const juntado: AiAccount = { ...muse, id: "claude/Windows/claude-max2", also_stored: true, stored_id: "b2" };
  const { shown, noLogin } = splitNoLogin([claude, muse, vencido, juntado]);
  assert.deepEqual(noLogin.map((a) => a.id), ["claude/Windows/claude-muse"]);
  assert.deepEqual(shown.map((a) => a.id), [claude.id, vencido.id, juntado.id]);
});

test("texto do perfil oculto", () => {
  assert.equal(hiddenText({ id: "x", tool: "claude", label: "claude-muse", where: "WSL Debian", at: 1 }), "Claude: claude-muse, WSL Debian");
  assert.equal(hiddenText({ id: "y", tool: "claude", label: "claude-max3", email: "c3@exemplo.com", at: 1 }), "Claude: c3@exemplo.com (claude-max3)");
});

const opencode: AiAccount = {
  tool: "opencode",
  id: "opencode/Windows",
  profile: "padrão",
  where: "Windows",
  label: "OpenCode Go",
  windows: [
    { key: "5h", label: "5 horas", used_pct: 10, resets_at: at(2026, 12, 15, 17, 0) },
    { key: "semana", label: "Semana", used_pct: 40, resets_at: at(2026, 12, 21, 0, 0) },
    { key: "mes", label: "Mês", used_pct: 93, resets_at: at(2027, 1, 1, 0, 0) },
  ],
  at: NOW - 60,
};

test("OpenCode Go: grupo próprio, depois das outras ferramentas", () => {
  const g = groupByTool([opencode, cursor, claude]);
  assert.deepEqual(g.map((x) => x.name), ["Claude", "Cursor", "OpenCode"]);
});

test("OpenCode Go: o mês conta na pior janela e aparece no hover", () => {
  assert.deepEqual(accountPeak(opencode), { pct: 93, level: "err" });
  assert.match(accountTitle(opencode, NOW), /Mês: 93%, renova em .*01\/01 00:00/);
});

test("janela do mês: só em quem tem, e não ocupa o lugar da semana", () => {
  assert.equal(mainWindows(opencode).month?.used_pct, 93);
  assert.equal(mainWindows(claude).month, undefined);
  assert.equal(mainWindows({ ...opencode, windows: [opencode.windows![2]] }).week, undefined);
});

const goStudio: AiAccount = { tool: "opencode", id: "opencode/studio", profile: "padrão", where: "", label: "OpenCode Go", stored: true, stored_id: "opencode-go", windows: [{ key: "5h", label: "5 horas", used_pct: 10 }] };

test("OpenCode Go com chave do Studio: diz de onde vem e remove só a do Studio", () => {
  assert.equal(profileText(goStudio), "chave guardada no Studio");
  assert.equal(profileText({ ...goStudio, where: "Windows", also_stored: true }), "chave guardada no Studio · a mesma do OpenCode (Windows)");
  assert.deepEqual(removeActions(goStudio), { hide: false, removeStored: true });
  assert.deepEqual(removeStoredCall(goStudio), { path: "/api/ai-accounts/opencode/remove", body: {} });
  assert.deepEqual(removeStoredCall({ ...trabalho, stored_id: "abc" }), { path: "/api/claude-accounts/remove", body: { id: "abc" } });
});

test("busca em Provedores: ferramenta, e-mail, perfil e plano, sem acento", () => {
  assert.ok(accountMatches(claude, ""));
  for (const q of ["claude", "EXEMPLO.com", "max 20", "padrao", " windows "]) assert.ok(accountMatches(claude, q), q);
  assert.ok(!accountMatches(claude, "opencode"));
  assert.ok(accountMatches(goStudio, "opencode go"));
  assert.ok(textMatches("OpenCode Go assinatura", "assin"));
});

test("OpenCode Go em Provedores: a chave é pedida sem conta ou quando a leitura falhou", () => {
  assert.equal(goKeyMode(undefined), "connect");
  assert.equal(goKeyMode(goStudio), "ok");
  assert.equal(goKeyMode({ ...goStudio, windows: undefined, no_data: "chave recusada" }), "retry");
  // leitura antiga ainda boa: não abre o campo
  assert.equal(goKeyMode({ ...goStudio, no_data: "sem conexão" }), "ok");
  assert.equal(goKeyMode({ ...goStudio, windows: undefined, pending: true }), "ok");
});

test("Provedores: contas com consumo primeiro, depois as que não informam", () => {
  assert.deepEqual(subscriptionOrder([cursor, goStudio, claude]).map((a) => a.tool), ["claude", "opencode", "cursor"]);
  // o OpenCode Go sem leitura fica antes das sem dados: é onde se cola a chave
  assert.deepEqual(subscriptionOrder([cursor, { ...goStudio, windows: undefined }]).map((a) => a.tool), ["opencode", "cursor"]);
});

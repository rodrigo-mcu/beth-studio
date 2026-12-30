import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { affectedText, API_OPTIONS, isOpenAI, setApi, compactHint, defaultSide, formFromCatalog, formFromProvider, keyStatus, paneOptions, openText, paceText, parseTokens, peakText, permissionModes, providerHost, providerOrder, providerSite, PROVIDER_SITES, requestsText, shortCount, tokensText, type CstSide } from "../src/lib/claudeStudio.ts";
import { contextLine } from "../src/lib/chatContext.ts";

const t = (ok: boolean, code: string) => ({ ok, code, msg: "", at: 1 });

test("Claude Studio: selo da chave", () => {
  assert.equal(keyStatus({ has_key: false, helper_sides: [] }, "windows").text, "sem chave");
  // o comando que o perfil do WSL já tinha não vale no Windows
  assert.equal(keyStatus({ has_key: false, helper_sides: ["wsl:U"], test: t(true, "ok") }, "windows").tone, "none");
  assert.equal(keyStatus({ has_key: false, helper_sides: ["wsl:U"], test: t(true, "ok") }, "wsl:U").text, "chave ok");
  assert.equal(keyStatus({ has_key: true, helper_sides: [] }, "windows").text, "não testada");
  assert.equal(keyStatus({ has_key: true, helper_sides: [], test: t(false, "recusada") }, "windows").text, "chave recusada");
  assert.equal(keyStatus({ has_key: true, helper_sides: [], test: t(false, "nao_verificado") }, "windows").tone, "idle");
});

test("Claude Studio: lado inicial e terminais afetados", () => {
  const s = (id: string, p: Partial<CstSide>): CstSide => ({ id, label: id, running: true, exists: true, profile: "", terminals: [], command: "", ...p });
  assert.equal(defaultSide([s("windows", {}), s("wsl:U", { terminals: [1] })]), "wsl:U");
  assert.equal(defaultSide([s("windows", {}), s("wsl:U", { running: false })]), "windows");
  assert.equal(defaultSide([]), "");
  assert.match(affectedText(0), /^Nenhum/);
  assert.match(affectedText(1), /^1 terminal aberto muda/);
  assert.match(affectedText(3), /^3 terminais abertos mudam/);
});

test("Claude Studio: seletor só nos terminais do perfil", () => {
  const v = {
    panes: { "7": { side: "windows", provider: "a", name: "A" }, "9": { side: "wsl:U", provider: "a", name: "A" } },
    providers: [
      { id: "a", name: "A", model: "m", sides: ["windows"] },
      { id: "b", name: "B", model: "m" },
      { id: "c", name: "C", model: "m", no_key: true },
    ],
  };
  assert.equal(paneOptions(v, 8), null);
  assert.equal(paneOptions(null, 7), null);
  const o = paneOptions(v, 7);
  assert.equal(o?.count, 1);
  assert.deepEqual(o?.options.map((p) => [p.usable, p.current]), [[true, true], [true, false], [false, false]]);
  assert.equal(paneOptions(v, 9)?.options[0].usable, false);
});

test("Claude Studio: formulário e contexto do provedor no rodapé", () => {
  assert.equal(formFromCatalog(undefined).base_url, "");
  assert.equal(formFromCatalog({ id: "x", name: "X", base_url: "https://x", main: "m", context: 5 }).context, 5);
  const compact = { name: "X", base_url: "https://x", main: "m", compact: 800_000 };
  assert.equal(formFromCatalog({ ...compact, id: "x" }).compact, 800_000);
  // um servidor que só fala a API da OpenAI já nasce assim; nos outros o campo nem existe
  assert.equal(formFromCatalog({ id: "x", name: "X", base_url: "https://x", main: "m", api: "openai" }).api, "openai");
  assert.equal("api" in formFromCatalog({ id: "x", name: "X", base_url: "https://x", main: "m" }), false);
  assert.equal(formFromProvider({ ...compact, id: "p", has_key: true, helper_sides: [] }).compact, 800_000);
  assert.equal(compactHint(), "o Claude decide");
  assert.equal(compactHint(800_000), "800.000, pelo provedor");
  assert.equal(parseTokens("1.000.000"), 1_000_000);
  assert.equal(parseTokens(""), undefined);
  const u = { tokens: 100_000, model: "deepseek" };
  assert.doesNotMatch(contextLine(u, "auto"), /%/);
  assert.match(contextLine(u, "auto", 1_000_000), /\(10%\)/);
  assert.match(contextLine(u, "200k", 1_000_000), /\(50%\)/); // a escolha da pessoa vale mais
});

test("Claude Studio: cartões com o provedor em uso primeiro", () => {
  const l = [{ id: "a" }, { id: "b" }, { id: "c" }];
  assert.deepEqual(providerOrder(l, "b").map((p) => p.id), ["b", "a", "c"]);
  assert.deepEqual(providerOrder(l).map((p) => p.id), ["a", "b", "c"]);
  assert.equal(providerHost("https://api.deepseek.com/anthropic"), "api.deepseek.com");
  assert.equal(providerHost("sem endereço"), "sem endereço");
  assert.equal(openText(0), "nenhum aberto");
  assert.equal(openText(1), "1 aberto");
  assert.equal(openText(2), "2 abertos");
});

test("Claude Studio: requisições e tokens no cartão", () => {
  const t = { requests: 8338, input: 63_980_090, output: 6_924_320, cache_read: 3_107_805_736, cache_write: 0 };
  const zero = { requests: 0, input: 0, output: 0, cache_read: 0, cache_write: 0 };
  const pace = { last_hour: 1229, last_minute: 4, peak_hour: { requests: 436, at: new Date(2026, 11, 17, 20).getTime() / 1000 }, peak_minute: { requests: 30, at: new Date(2026, 11, 28, 22, 8).getTime() / 1000 } };
  assert.equal(paceText(pace), "1.229 na última hora · 4 no último minuto");
  assert.equal(peakText(pace), "436 numa hora (17/12 20h) · 30 num minuto (28/12 22:08)");
  assert.equal(requestsText({ ...pace, today: { ...zero, requests: 12 }, total: t }), "8.338 (hoje 12)");
  assert.equal(requestsText({ ...pace, today: zero, total: t }), "8.338");
  assert.equal(requestsText({ ...pace, today: zero, total: zero }), "nenhuma");
  assert.equal(tokensText(t), "entrada 64 mi · saída 6,9 mi · cache lido 3,1 bi · cache gravado 0");
  assert.deepEqual([999, 1500, 999_990].map(shortCount), ["999", "1,5 mil", "1 mi"]);
});

test("Claude Studio: modos de permissão", () => {
  assert.equal(permissionModes("bypassPermissions").length, 4);
  // um modo escrito à mão no arquivo não some da lista
  assert.deepEqual(permissionModes("plan").at(-1), ["plan", "plan"]);
});

test("Claude Studio: página do provedor só para o que é mesmo do catálogo", () => {
  // a lista do Go (claude_studio.go): todo id tem página https, sem chave no endereço
  const go = readFileSync(new URL("../../claude_studio.go", import.meta.url), "utf8");
  const catalog = [...go.matchAll(/\{ID: "([^"]+)", Name: "[^"]+", BaseURL: "([^"]+)"/g)].map(([, id, base_url]) => ({ id, base_url }));
  assert.ok(catalog.length >= 10);
  for (const c of catalog) {
    const u = new URL(PROVIDER_SITES[c.id]);
    assert.equal(u.protocol, "https:", c.id);
    assert.equal(u.search + u.username + u.password, "", c.id);
    assert.equal(providerSite({ catalog: c.id, base_url: `${c.base_url}/x` }, catalog), u.href, c.id);
  }
  assert.equal(providerSite({ catalog: "deepseek", base_url: "https://outro.exemplo/anthropic" }, catalog), undefined);
  assert.equal(providerSite({ base_url: "https://api.deepseek.com/anthropic" }, catalog), undefined);
});

test("Claude Studio: formato da API no cadastro", () => {
  const base = { name: "X", base_url: "https://api.openai.com/v1", main: "m", id: "p", has_key: true, helper_sides: [] };
  assert.deepEqual(API_OPTIONS.map((o) => o.value), ["", "openai", "openai-chat"]);
  assert.deepEqual([{}, { api: "" }, { api: "openai" }, { api: "openai-chat" }].map(isOpenAI), [false, false, true, true]);
  // editar e salvar não perde o formato nem o raciocínio
  const f = formFromProvider({ ...base, api: "openai-chat", reasons: "no" });
  assert.deepEqual([f.api, f.reasons], ["openai-chat", "no"]);
  assert.deepEqual([setApi(f, "openai").api, setApi(f, "openai").reasons], ["openai", "no"]);
  const back = JSON.parse(JSON.stringify(setApi(f, "")));
  assert.ok(!("api" in back) && !("reasons" in back));
  // no seletor do terminal o provedor da OpenAI não pode ser escolhido
  const v = { panes: { "1": { side: "windows", provider: "a", name: "A" } }, providers: [{ id: "a", name: "A", model: "m" }, { id: "o", name: "O", model: "m", api: "openai" as const }] };
  assert.deepEqual(paneOptions(v, 1)?.options.map((p) => p.usable), [true, false]);
});

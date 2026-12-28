import { test } from "node:test";
import assert from "node:assert/strict";
import {
  actionsSummary,
  buildRows,
  clampSplitPct,
  clipResult,
  decorateCode,
  dayLabel,
  editStat,
  fmtTime,
  growRows,
  isNearBottom,
  shortArg,
  shouldStack,
  toolKind,
  toolStatus,
  type ChatRow,
} from "../src/lib/chatView.ts";
import type { ChatBlock, ChatItem } from "../src/lib/chat.ts";
import { contrast, LIGHT, NAVY_DARK, VSCODE_DARK, mix } from "../src/lib/uiTheme.ts";

const NOW = new Date(2026, 11, 4, 15, 0, 0); // 4 dez 2026, 15:00 local
const at = (h: number, m: number, d = 4) => new Date(2026, 11, d, h, m, 0).toISOString();
const it = (id: string, seq: number, over: Partial<ChatItem> = {}): ChatItem => ({ id, seq, kind: "user", text: id, rev: 1, ts: at(10, seq), ...over });
const asst = (id: string, seq: number, blocks: ChatBlock[], over: Partial<ChatItem> = {}): ChatItem =>
  it(id, seq, { kind: "assistant", text: undefined, blocks, done: true, ...over });
const tool = (name: string, brief = "", over: Partial<ChatBlock> = {}): ChatBlock => ({ kind: "tool", tool: name, brief, has_result: true, ...over });
const txt = (text: string): ChatBlock => ({ kind: "text", text });

test("fmtTime: HH:MM local; inválido vira vazio", () => {
  assert.equal(fmtTime(at(9, 5)), "09:05");
  assert.equal(fmtTime("lixo"), "");
  assert.equal(fmtTime(undefined), "");
});

test("dayLabel: Hoje, Ontem, data por extenso (com ano se for outro)", () => {
  assert.equal(dayLabel(at(8, 0), NOW), "Hoje");
  assert.equal(dayLabel(at(8, 0, 3), NOW), "Ontem");
  assert.equal(dayLabel(at(8, 0, 1), NOW), "1 de dezembro");
  assert.equal(dayLabel(new Date(2025, 2, 9, 8).toISOString(), NOW), "9 de março de 2025");
  assert.equal(dayLabel("lixo", NOW), "");
});

test("buildRows: mensagens seguidas do mesmo lado formam um grupo só", () => {
  const rows = buildRows([it("a", 1), it("b", 2), asst("c", 3, [txt("oi")]), it("d", 4)], NOW);
  const groups = rows.filter((r) => r.type === "group");
  assert.deepEqual(groups.map((g) => (g as Extract<ChatRow, { type: "group" }>).side), ["user", "agent", "user"]);
  assert.equal((groups[0] as Extract<ChatRow, { type: "group" }>).items.length, 2);
});

test("buildRows: separador de dia na primeira mensagem e a cada dia novo; pausa longa quebra o grupo", () => {
  const rows = buildRows([it("a", 1, { ts: at(9, 0, 3) }), it("b", 2, { ts: at(9, 1, 3) }), it("c", 3, { ts: at(9, 2, 4) }), it("d", 4, { ts: at(11, 0, 4) })], NOW);
  assert.deepEqual(
    rows.map((r) => (r.type === "day" ? `dia:${r.label}` : r.type === "group" ? `g${r.items.length}` : r.type)),
    ["dia:Ontem", "g2", "dia:Hoje", "g1", "g1"],
  );
});

test("buildRows: sem horário não há separador de dia e o grupo segue só pelo lado", () => {
  const rows = buildRows([it("a", 1, { ts: undefined }), it("b", 2, { ts: undefined })], NOW);
  assert.deepEqual(rows.map((r) => r.type), ["group"]);
});

test("buildRows: separador do servidor (compactação) quebra o grupo", () => {
  const rows = buildRows([it("a", 1), it("s", 2, { kind: "separator", text: "Conversa compactada" }), it("b", 3)], NOW);
  assert.deepEqual(rows.map((r) => r.type), ["day", "group", "sep", "group"]);
});

test("buildRows: ações seguidas viram uma série só, mesmo entre mensagens do agente", () => {
  const rows = buildRows(
    [asst("a", 1, [txt("vou ler"), tool("Read", "a.ts"), tool("Read", "b.ts")]), asst("b", 2, [tool("Bash", "ls"), txt("pronto")])],
    NOW,
  );
  const g = rows.find((r) => r.type === "group") as Extract<ChatRow, { type: "group" }>;
  assert.deepEqual(g.segments.map((s) => s.kind), ["text", "actions", "text"]);
  const run = g.segments[1] as Extract<(typeof g.segments)[number], { kind: "actions" }>;
  assert.equal(run.blocks.length, 3);
});

test("buildRows: texto vazio some; pensamento vira segmento próprio; hora do rodapé é a da última mensagem", () => {
  const rows = buildRows([asst("a", 1, [txt("  "), { kind: "thinking", text: "hum" }, txt("ok")]), asst("b", 2, [txt("fim")])], NOW);
  const g = rows.find((r) => r.type === "group") as Extract<ChatRow, { type: "group" }>;
  assert.deepEqual(g.segments.map((s) => s.kind), ["thinking", "text", "text"]);
  assert.equal(g.time, "10:02");
});

test("toolKind: agrupa as ferramentas do Claude por tipo", () => {
  assert.equal(toolKind("Read"), "read");
  assert.equal(toolKind("Edit"), "edit");
  assert.equal(toolKind("MultiEdit"), "edit");
  assert.equal(toolKind("Write"), "edit");
  assert.equal(toolKind("Bash"), "bash");
  assert.equal(toolKind("Grep"), "search");
  assert.equal(toolKind("Glob"), "search");
  assert.equal(toolKind("WebFetch"), "web");
  assert.equal(toolKind("Task"), "task");
  assert.equal(toolKind("mcp__x__y"), "other");
  assert.equal(toolKind(undefined), "other");
});

test("toolStatus: executando, ok, erro e sem resultado", () => {
  assert.equal(toolStatus({ kind: "tool", pending: true }), "running");
  assert.equal(toolStatus({ kind: "tool", has_result: true, err: true }), "err");
  assert.equal(toolStatus({ kind: "tool", has_result: true }), "ok");
  assert.equal(toolStatus({ kind: "tool" }), "none");
});

test("shortArg: arquivo vira só o nome; comando, a primeira linha cortada; URL, o domínio", () => {
  assert.equal(shortArg("read", "C:\\mcu\\repo\\src\\app.ts"), "app.ts");
  assert.equal(shortArg("edit", "/home/u/proj/lib/x.go"), "x.go");
  assert.equal(shortArg("bash", "npm run test && echo " + "x".repeat(200)).length, 80);
  assert.ok(shortArg("bash", "npm run test && echo " + "x".repeat(200)).endsWith("…"));
  assert.equal(shortArg("web", "https://example.com/a/b?q=1"), "example.com/a/b?q=1");
  assert.equal(shortArg("search", "TODO"), "TODO");
  assert.equal(shortArg("read", ""), "");
});

test("actionsSummary: contagem por tipo no plural certo; status do conjunto", () => {
  const s = actionsSummary([tool("Read"), tool("Read"), tool("Edit"), tool("Bash"), tool("Bash"), tool("Grep")]);
  assert.equal(s.text, "2 leituras, 1 edição, 2 comandos, 1 busca");
  assert.equal(s.status, "ok");
  assert.equal(actionsSummary([tool("Read"), tool("Bash", "", { pending: true })]).status, "running");
  assert.equal(actionsSummary([tool("Read", "", { err: true }), tool("Bash", "", { pending: true })]).status, "err");
});

test("editStat: conta linhas de old_string/new_string do JSON; truncado ou outra ferramenta dá null", () => {
  const input = JSON.stringify({ file_path: "a", old_string: "a\nb", new_string: "a\nb\nc\nd" });
  assert.deepEqual(editStat({ kind: "tool", tool: "Edit", input }), { add: 4, del: 2 });
  assert.deepEqual(editStat({ kind: "tool", tool: "Write", input: JSON.stringify({ file_path: "a", content: "x\ny\nz" }) }), { add: 3, del: 0 });
  assert.equal(editStat({ kind: "tool", tool: "Edit", input: '{"old_string": "abc' }), null);
  assert.equal(editStat({ kind: "tool", tool: "Bash", input }), null);
});

test("clipResult: corta no limite e avisa", () => {
  assert.deepEqual(clipResult("abc", 10), { text: "abc", cut: false });
  assert.deepEqual(clipResult("abcdef", 3), { text: "abc", cut: true });
});

test("isNearBottom e growRows", () => {
  assert.equal(isNearBottom(1000, 540, 400), true); // 60 do fim
  assert.equal(isNearBottom(1000, 400, 400), false);
  assert.equal(growRows(20, 20, 8), 1);
  assert.equal(growRows(100, 20, 8), 5);
  assert.equal(growRows(900, 20, 8), 8);
});

test("divisor: largura limitada e empilha quando estreito", () => {
  assert.equal(clampSplitPct(10, 1200), 25);
  assert.equal(clampSplitPct(90, 1200), 70);
  assert.equal(clampSplitPct(45, 1200), 45);
  assert.equal(clampSplitPct(Number.NaN, 1200), 45);
  assert.equal(shouldStack(600), true);
  assert.equal(shouldStack(900), false);
});

import { readFileSync } from "node:fs";
import { parseChatBubble } from "../src/lib/chat.ts";

const CSS = readFileSync(new URL("../src/index.css", import.meta.url), "utf8");
/** O par âmbar (fundo, texto) do tema claro (bloco .bc-root) ou escuro (html.dark .bc-root), lido do CSS. */
function amber(dark: boolean): { bg: string; fg: string } {
  const block = dark ? /html\.dark \.bc-root \{([^}]*)\}/.exec(CSS) : /\.bc-root \{([^}]*)\}/.exec(CSS);
  assert.ok(block, "bloco do âmbar no CSS");
  const bg = /--bc-amber-bg:\s*(#[0-9a-f]{6})/i.exec(block[1]);
  const fg = /--bc-amber-fg:\s*(#[0-9a-f]{6})/i.exec(block[1]);
  assert.ok(bg && fg, "variáveis do âmbar no CSS");
  return { bg: bg[1], fg: fg[1] };
}

/** Força do Neutro (--bc-user-mix do bloco .bc-root), de 0 a 1. */
function neutralMix(): number {
  const m = /--bc-user-mix:\s*(\d+)%/.exec(CSS);
  assert.ok(m, "--bc-user-mix no CSS");
  return Number(m[1]) / 100;
}

test("cor dos balões: o padrão é Neutro", () => {
  assert.equal(parseChatBubble(null), "neutral");
  assert.equal(parseChatBubble("lixo"), "neutral");
  assert.equal(parseChatBubble("accent"), "accent");
  assert.equal(parseChatBubble("amber"), "amber");
});

test("contraste do chat nos temas: texto das bolhas >= 4,5:1 nos três modos de cor", () => {
  for (const [name, t] of Object.entries({ NAVY_DARK, LIGHT, VSCODE_DARK })) {
    // Destaque do tema: acento 14% sobre o fundo, texto em text-1
    const userBg = mix(t["bg-body"], t.accent, 0.14);
    assert.ok(contrast(t["text-1"], userBg) >= 4.5, `${name}: texto na bolha do usuário (destaque)`);
    assert.ok(contrast(t["text-2"], userBg) >= 4.5, `${name}: hora na bolha do usuário (destaque)`);
    // Neutro: cartão do agente + uma pitada de text-1 (nunca preto), texto em text-1; vale também nas três forças candidatas
    for (const pct of [0.08, 0.13, 0.2, neutralMix()]) {
      const nb = mix(t["bg-card"], t["text-1"], pct);
      assert.ok(contrast(t["text-1"], nb) >= 4.5, `${name}: texto na bolha neutra (${Math.round(pct * 100)}%)`);
      assert.ok(contrast(t["text-1"], mix(t["bg-card"], t["text-1"], 0.3)) >= 4.5, `${name}: teto de 30%`);
    }
    assert.ok(contrast(t["bg-body"], mix(t["bg-card"], t["text-1"], neutralMix())) < 9, `${name}: a bolha neutra não é de tinta`);
    // Âmbar: cores próprias do CSS, por tema claro/escuro
    const am = amber(t.dark);
    assert.ok(contrast(am.fg, am.bg) >= 4.5, `${name}: texto na bolha âmbar (${am.fg} sobre ${am.bg})`);
    // comum
    // Responder: a citação na bolha (78% da cor do texto) e a faixa citada da janela (5% de texto no fundo)
    for (const [bg, fg] of [[mix(t["bg-card"], t["text-1"], neutralMix()), t["text-1"]], [userBg, t["text-1"]], [am.bg, am.fg]]) {
      assert.ok(contrast(mix(bg, fg, 0.78), bg) >= 4.5, `${name}: citação na bolha enviada (${bg})`);
    }
    assert.ok(contrast(t["text-2"], mix(t["bg-body"], t["text-1"], 0.05)) >= 4.5, `${name}: linha citada na janela Responder`);
    assert.ok(contrast(t["text-1"], t["bg-card"]) >= 4.5, `${name}: texto na bolha do agente`);
    assert.ok(contrast(t["text-2"], t["bg-card"]) >= 4.5, `${name}: texto secundário no cartão`);
    assert.ok(contrast(t["text-2"], t["bg-body"]) >= 4.5, `${name}: texto secundário no fundo`);
    assert.ok(contrast(t["accent-text"], t["bg-body"]) >= 4.5, `${name}: link`);
  }
});

test("decorateCode: barra com linguagem e Copiar em cada bloco; sem bloco, nada muda", () => {
  const out = decorateCode("<p>a</p><pre><code class=\"language-ts\">x &lt; 1\n</code></pre>");
  assert.match(out, /<div class="bc-code"><div class="bc-code-bar"><span class="bc-lang">ts<\/span><button type="button" class="bc-copy" data-bc-copy>Copiar<\/button><\/div><pre><code class="language-ts">x &lt; 1\n<\/code><\/pre><\/div>/);
  assert.match(decorateCode("<pre><code>y</code></pre>"), /bc-lang">código</);
  assert.equal(decorateCode("<p>só texto</p>"), "<p>só texto</p>");
});

import { followEnd as _followEnd } from "../src/lib/chatView.ts";
test("followEnd: subir solta, descer perto do fim volta, crescer mantém", () => {
  assert.equal(_followEnd(true, false, -40), false); // usuário subiu durante a rolagem suave
  assert.equal(_followEnd(true, true, -5), false); // subir solta mesmo estando perto
  assert.equal(_followEnd(false, false, 30), false); // descendo mas ainda longe
  assert.equal(_followEnd(false, true, 30), true); // chegou perto do fim
  assert.equal(_followEnd(true, false, 0), true); // conteúdo cresceu, continua seguindo
  assert.equal(_followEnd(false, false, 0), false);
});

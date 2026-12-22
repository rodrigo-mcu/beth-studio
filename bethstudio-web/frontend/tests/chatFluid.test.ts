import { test } from "node:test";
import assert from "node:assert/strict";
import { changedFiles, changesLabel, fluidRows, fmtSpan, workLabel, type FluidRow, type TurnRow } from "../src/lib/chatFluid.ts";
import { buildRows } from "../src/lib/chatView.ts";
import { Kept } from "../src/lib/chatKept.ts";
import { parseChatSteps, parseChatStyle, type ChatBlock, type ChatItem } from "../src/lib/chat.ts";

const NOW = new Date(2026, 11, 22, 15, 0, 0);
const at = (h: number, m: number, d = 22) => new Date(2026, 11, d, h, m, 0).toISOString();
let n = 0;
const user = (ts: string | undefined, text = "faz isso"): ChatItem => ({ id: `u${++n}`, seq: n, kind: "user", text, ts, rev: 1 });
const asst = (ts: string | undefined, ...blocks: ChatBlock[]): ChatItem => ({ id: `a${++n}`, seq: n, kind: "assistant", ts, blocks, done: true, rev: 1 });
const sep = (ts: string): ChatItem => ({ id: `s${++n}`, seq: n, kind: "separator", text: "Conversa compactada", ts, rev: 1 });
const txt = (text: string): ChatBlock => ({ kind: "text", text });
const tool = (over: Partial<ChatBlock> = {}): ChatBlock => ({ kind: "tool", tool: "Bash", brief: "ls", has_result: true, ...over });
const rowsOf = (items: ChatItem[], busy = false, cut = false): FluidRow[] => fluidRows(buildRows(items, NOW), { busy, cut });
const turns = (items: ChatItem[], busy = false, cut = false): TurnRow[] => rowsOf(items, busy, cut).filter((r): r is TurnRow => r.type === "turn");
const texts = (t: TurnRow, where: "steps" | "answer") => t[where].flatMap((s) => (s.kind === "text" ? [s.text] : []));
const INTERRUPT = "[Request interrupted by user]";

test("estilo: o padrão é Balões", () => {
  assert.equal(parseChatStyle(null), "bubbles");
  assert.equal(parseChatStyle("lixo"), "bubbles");
  assert.equal(parseChatStyle("fluid"), "fluid");
});

test("turno pronto: passos recolhidos, a resposta é o texto depois da última ação", () => {
  const [t] = turns([user(at(10, 0)), asst(at(10, 1), txt("vou olhar"), tool()), asst(at(10, 4), tool(), tool()), asst(at(10, 6), txt("achei"), txt("detalhe"))]);
  assert.deepEqual(texts(t, "steps"), ["vou olhar"]);
  assert.deepEqual(texts(t, "answer"), ["achei", "detalhe"]);
  assert.equal(t.open, false);
  assert.equal(t.live, false);
  assert.deepEqual(t.work, { actions: 3, errors: 0, ms: 6 * 60_000, partial: false, files: [], add: 0, del: 0 });
});

test("sem ações não há linha de trabalho e nada fica recolhido", () => {
  const [t] = turns([user(at(10, 0)), asst(at(10, 1), txt("oi"), txt("tudo bem?"))]);
  assert.equal(t.work, null);
  assert.deepEqual(texts(t, "answer"), ["oi", "tudo bem?"]);
});

test("ocupado: o último turno fica aberto, mesmo com texto no fim; os anteriores seguem recolhidos", () => {
  const items = [user(at(9, 0)), asst(at(9, 1), tool(), txt("fim")), user(at(10, 0)), asst(at(10, 1), tool(), txt("quase"))];
  const [a, b] = turns(items, true);
  assert.deepEqual([a.open, a.live, b.open, b.live], [false, false, true, true]);
  assert.equal(turns(items, false)[1].open, false);
});

test("ocupado sem nada do agente ainda: o turno anterior já terminou e continua recolhido", () => {
  const [a] = turns([user(at(9, 0)), asst(at(9, 1), tool(), txt("fim")), user(at(10, 0))], true);
  assert.equal(a.open, false);
  assert.equal(a.live, false);
});

test("sem resposta final (terminou em ação ou foi interrompido): fica aberto", () => {
  const [a] = turns([user(at(9, 0)), asst(at(9, 1), txt("olhando"), tool())]);
  assert.equal(a.open, true);
  const [b, c] = turns([user(at(9, 0)), asst(at(9, 1), txt("olhando"), tool()), user(at(9, 2), INTERRUPT), user(at(9, 3)), asst(at(9, 4), tool(), txt("fim"))]);
  assert.equal(b.open, true);
  assert.equal(c.open, false);
});

test("ação sem resultado antes de outra mensagem sua: o turno morreu ali e fica aberto", () => {
  const [a, b] = turns([user(at(9, 0)), asst(at(9, 1), txt("olhando"), tool({ has_result: false, pending: true })), user(at(9, 3)), asst(at(9, 4), tool(), txt("fim"))]);
  assert.deepEqual([a.open, b.open], [true, false]);
});

test("pausa de mais de 10 min não parte o turno", () => {
  const ts = turns([user(at(9, 0)), asst(at(9, 1), txt("rodando"), tool()), asst(at(9, 40), tool(), txt("pronto"))]);
  assert.equal(ts.length, 1);
  assert.equal(ts[0].work?.actions, 2);
  assert.equal(ts[0].work?.ms, 40 * 60_000);
});

test("aviso, dia, compactação ou mensagem sua no meio: as partes recolhem quando a resposta chega", () => {
  const head = [user(at(23, 50, 21)), asst(at(23, 55, 21), txt("começo"), tool())];
  const tail = asst(at(0, 5), tool(), txt("fim"));
  const day = rowsOf([...head, tail]);
  assert.deepEqual(day.map((r) => r.type), ["day", "group", "turn", "day", "turn"]);
  for (const mid of [user(at(0, 1), "<system-reminder>x</system-reminder>"), sep(at(0, 1)), user(at(0, 1), "olha também o outro")]) {
    const done = turns([...head, mid, tail]);
    assert.deepEqual(done.map((t) => t.open), [false, false]);
    assert.deepEqual(turns([...head, mid, asst(at(0, 5), tool())]).map((t) => t.open), [true, true]);
    assert.deepEqual(turns([...head, mid, tail], true).map((t) => [t.open, t.live]), [[true, false], [true, true]]);
  }
});

test("aviso depois de um turno já respondido começa outro turno, com o tempo contado do aviso", () => {
  const [a, b] = turns([user(at(9, 0)), asst(at(9, 1), tool(), txt("pronto")), user(at(10, 0), "<task-notification><summary>x</summary></task-notification>"), asst(at(10, 2), tool())]);
  assert.equal(a.open, false);
  assert.equal(b.open, true);
  assert.equal(b.work?.ms, 2 * 60_000);
});

test("duração omitida sem horário; janela cortada avisa que há mais", () => {
  assert.equal(turns([user(undefined), asst(undefined, tool(), txt("x"))])[0].work?.ms, null);
  const [t] = turns([asst(at(9, 1), tool()), asst(at(9, 9), txt("x"))], false, true);
  assert.deepEqual(t.work, { actions: 1, errors: 0, ms: null, partial: true, files: [], add: 0, del: 0 });
});

test("nenhum bloco se perde nem se repete, em qualquer estado", () => {
  const items = [user(at(9, 0)), asst(at(9, 1), txt("a"), tool()), asst(at(9, 30), { kind: "thinking", text: "p" }, txt("b"), tool({ err: true })), asst(at(9, 31), txt("c")), user(at(9, 40), INTERRUPT), asst(at(9, 41), txt("d"), tool())];
  for (const busy of [true, false]) {
    const segs = turns(items, busy).flatMap((t) => [...t.steps, ...t.answer]);
    assert.deepEqual(segs.flatMap((s) => (s.kind === "actions" ? s.blocks.map(() => "*") : [s.text])).sort(), ["*", "*", "*", "a", "b", "c", "d", "p"]);
  }
});

test("rótulos", () => {
  assert.equal(fmtSpan(8_000), "8 s");
  assert.equal(fmtSpan(6 * 60_000), "6 min");
  assert.equal(fmtSpan(59.8 * 60_000), "1 h");
  assert.equal(fmtSpan(125 * 60_000), "2 h 5 min");
  const w = { actions: 12, errors: 0, ms: 360_000, partial: false, files: [], add: 0, del: 0 };
  assert.equal(workLabel(w, false), "Trabalhou 6 min, 12 ações");
  assert.equal(workLabel({ ...w, actions: 1, ms: null }, false), "Trabalhou, 1 ação");
  assert.equal(workLabel({ ...w, ms: null, partial: true }, false), "Trabalhou, mais de 12 ações");
  assert.equal(workLabel(w, true), "Trabalhando, 12 ações");
});

const edit = (path: string, from: string, to: string, over: Partial<ChatBlock> = {}): ChatBlock =>
  tool({ tool: "Edit", brief: path, input: JSON.stringify({ file_path: path, old_string: from, new_string: to }), ...over });

test("arquivos alterados: distintos, só edições concluídas e sem erro, com a soma das linhas", () => {
  const c = changedFiles([
    edit("C:\\x\\lib\\chat.ts", "a", "a\nb\nc"),
    edit("c:/x/lib/chat.ts", "a\nb", "a"),
    edit("/home/r/Chat.ts", "a", "b"),
    edit("/home/r/chat.ts", "a", "b"),
    edit("C:/x/erro.ts", "a", "b", { err: true }),
    edit("C:/x/rodando.ts", "a", "b", { pending: true, has_result: false }),
    tool(),
  ]);
  assert.deepEqual(c, { files: ["C:\\x\\lib\\chat.ts", "/home/r/Chat.ts", "/home/r/chat.ts"], add: 4, del: 3 });
  assert.equal(changesLabel(c), "alterou chat.ts e mais 2 (+4 −3)");
  assert.equal(changesLabel({ files: ["/a/b.ts"], add: 1, del: 0 }), "alterou b.ts (+1 −0)");
  assert.equal(changesLabel(changedFiles([tool()])), "");
});

test("arquivos alterados: entrada cortada ou replace_all omite a soma, nunca mostra parte dela", () => {
  const ok = edit("C:/x/a.ts", "a", "b");
  const cortada = edit("C:/x/b.ts", "a", "b", { input: '{"file_path":"C:/x/b.ts","old_str' });
  const todas = edit("C:/x/a.ts", "a", "b", { input: JSON.stringify({ file_path: "C:/x/a.ts", old_string: "a", new_string: "b", replace_all: true }) });
  assert.deepEqual(changedFiles([ok, cortada]), { files: ["C:/x/a.ts", "C:/x/b.ts"], add: null, del: null });
  assert.equal(changesLabel(changedFiles([ok, cortada])), "alterou a.ts e mais 1");
  assert.equal(changesLabel(changedFiles([ok, todas])), "alterou a.ts");
});

test("passos do agente: o padrão é recolher no fim", () => {
  assert.equal(parseChatSteps(null), "auto");
  assert.equal(parseChatSteps("lixo"), "auto");
  assert.equal(parseChatSteps("open"), "open");
});

test("o que se abriu à mão é achado por qualquer mensagem do trecho, mesmo com a janela cortada ou mais longa", () => {
  const items = [asst(at(9, 1), tool()), asst(at(9, 30), tool()), asst(at(9, 31), txt("fim"))];
  const ids = (list: ChatItem[], cut = false) => turns(list, false, cut)[0].items.map((i) => i.id);
  const k = new Kept(100);
  k.set("work", ids(items.slice(0, 2)), false);
  assert.equal(k.get("work", ids(items.slice(1), true)), false, "começo cortado e item novo");
  assert.equal(k.get("work", ids(items)), false);
  assert.equal(k.get("run", ids(items)), null, "cada tipo tem o seu");
  assert.equal(k.get("work", ["outra"]), null);
});

test("Kept tem limite: sai o mais antigo", () => {
  const k = new Kept(2);
  k.set("work", ["a"], true);
  k.set("work", ["b"], true);
  k.set("work", ["a"], true);
  k.set("work", ["c"], true);
  assert.deepEqual([k.get("work", ["a"]), k.get("work", ["b"]), k.get("work", ["c"])], [true, null, true]);
});

test("chave da linha: firme com itens novos no fim e, com o começo cortado, sempre a mesma", () => {
  const items = [asst(at(9, 1), tool()), asst(at(9, 2), tool()), asst(at(9, 3), tool())];
  assert.equal(turns(items)[0].key, turns(items.slice(0, 2))[0].key);
  assert.equal(turns(items, true, true)[0].key, turns(items.slice(1), true, true)[0].key);
});

test("chaves das ações acompanham a junção de séries", () => {
  const items = [asst(at(9, 1), txt("x"), tool()), asst(at(9, 2), tool(), tool())];
  const s = turns(items)[0].steps[1];
  assert.deepEqual(s.kind === "actions" && s.keys, [`${items[0].id}:1`, `${items[1].id}:0`, `${items[1].id}:1`]);
});

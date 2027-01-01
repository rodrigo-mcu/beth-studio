import { test } from "node:test";
import assert from "node:assert/strict";
import { ageShort, coresText, loadWslSort, saveWslSort, shortDir, wslRows, wslTop3, type LinuxProc } from "../src/lib/wslProcs.ts";
import { topProcsText } from "../src/lib/phonePanel.ts";

const MB = 1024 ** 2;
const proc = (pid: number, comm: string, cpu: number | undefined, mb: number, more: Partial<LinuxProc> = {}): LinuxProc => ({
  pid,
  comm,
  name: comm,
  cpu,
  rss: mb * MB,
  age: 10,
  ...more,
});
const keys = (rows: ReturnType<typeof wslRows>) => rows.map((r) => r.key);

test("ordem por CPU e por RAM; sem medida vai para o fim, por memória", () => {
  const top = [proc(1, "a", 1, 10), proc(2, "b", 30, 5), proc(3, "c", undefined, 900), proc(4, "d", undefined, 950), proc(5, "e", 0, 1)];
  assert.deepEqual(keys(wslRows(top, [], 4, "cpu")), ["p:2", "p:1", "p:5", "p:4", "p:3"]);
  assert.deepEqual(keys(wslRows(top, [], 4, "ram")), ["p:4", "p:3", "p:1", "p:2", "p:5"]);
  assert.equal(top[0].pid, 1, "não muda a lista recebida");
});

test("muitos iguais viram uma soma com todos, e o que pesa sozinho fica fora dela", () => {
  // 24 núcleos: 10% = 2,4 núcleos (pesado); 1% = 0,24 (leve)
  const top = [proc(1, "MainThread", 10, 100), proc(2, "MainThread", 1, 50), proc(3, "MainThread", 1, 40), proc(4, "MainThread", 0, 2000), proc(9, "redis", 2, 30)];
  const prog = { comm: "MainThread", name: "node", count: 14, rss: 2500 * MB, cpu: 13 };
  const rows = wslRows(top, [prog], 24, "cpu");
  assert.deepEqual(keys(rows), ["p:1", "g:MainThread", "p:9", "p:4"]);
  const g = rows[1];
  assert.ok(g.kind === "group");
  assert.equal(g.g.count, 12);
  assert.equal(g.g.rss, 400 * MB);
  assert.equal(g.g.cpu, 3);
  assert.deepEqual(g.kids.map((k) => k.pid), [2, 3]);
});

test("menos de três leves: cada um na sua linha; primeira coleta sem CPU na soma", () => {
  const top = [proc(1, "x", 20, 10), proc(2, "x", 20, 10), proc(3, "x", 0, 10), proc(4, "x", 0, 10)];
  assert.deepEqual(keys(wslRows(top, [{ comm: "x", name: "x", count: 4, rss: 40 * MB, cpu: 40 }], 4, "cpu")), ["p:1", "p:2", "p:3", "p:4"]);
  const first = wslRows([proc(1, "y", undefined, 1)], [{ comm: "y", name: "y", count: 5, rss: 5 * MB }], 4, "cpu");
  assert.ok(first.length === 1 && first[0].kind === "group" && first[0].g.cpu === undefined);
});

test("os 3 maiores, só de distro ligada", () => {
  const distros = [
    { running: true, top: [proc(1, "a", 1, 10), proc(2, "b", 3, 20), proc(3, "c", 0, 90)] },
    { running: true, top: [proc(4, "d", 2, 30), proc(5, "e", 9, 1)] },
    { running: false, top: [proc(6, "velho", 99, 9999)] },
  ];
  assert.deepEqual(wslTop3(distros, "cpu").map((p) => p.pid), [5, 2, 4]);
  assert.deepEqual(wslTop3(distros, "ram").map((p) => p.pid), [3, 4, 2]);
  assert.deepEqual(wslTop3([{ running: true, top: [proc(1, "a", undefined, 1)] }], "cpu"), []);
  assert.deepEqual(wslTop3(null, "cpu"), []);
});

test("textos", () => {
  assert.equal(coresText(50, 24), "12,00 de 24 núcleos do WSL2, nos últimos 5 s");
  assert.match(coresText(undefined, 24), /^Medindo/);
  assert.deepEqual([-1, 12, 790, 7300, 916000].map(ageShort), ["0s", "12s", "13min", "2h 1min", "10d 14h"]);
  assert.equal(shortDir("/home/ana"), "/home/ana");
  assert.equal(shortDir("/mnt/disco/projetos/loja/api"), "…/loja/api");
  assert.equal(topProcsText([{ name: "node", cpu: 12.5, mem: 1 }, { name: "claude", mem: 2 }], "cpu"), "node 12,5%, claude 0,0%");
  assert.equal(topProcsText([{ name: "node", mem: 1.5 * 1024 ** 3 }], "mem"), "node 1,5 GB");
  assert.equal(topProcsText(undefined, "mem"), "");
});

test("a ordem escolhida fica guardada; o padrão é CPU", () => {
  const m = new Map<string, string>();
  const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  assert.equal(loadWslSort(st), "cpu");
  saveWslSort("ram", st);
  assert.equal(loadWslSort(st), "ram");
  m.set([...m.keys()][0], "lixo");
  assert.equal(loadWslSort(st), "cpu");
});

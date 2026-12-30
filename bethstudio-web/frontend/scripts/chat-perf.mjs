// Mede a fluidez do chat num Edge sem janela, com conversas sintéticas enormes. Não usa o Studio nem conversa real.
//   1. BETH_CHAT_PERF_DIR=<pasta> go test -run TestChatPerfFixtures .     (em bethstudio-web)
//   2. node scripts/chat-perf.mjs <pasta> [margin,fluid,bubbles,clean] [quantas mensagens] [CPU mais lenta N vezes]
// A página é compilada como na versão publicada (React de produção) dentro de <pasta>/site.
import { spawn, execFileSync } from "node:child_process";
import { copyFileSync, createReadStream, existsSync, mkdirSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { build } from "vite";
import react from "@vitejs/plugin-react";

const [dir, styles = "margin", count = "300", slow = "1"] = process.argv.slice(2);
if (!dir) throw new Error("diga a pasta dos dados");
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const site = path.resolve(dir, "site");
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

await build({ root, configFile: false, logLevel: "error", base: "./", plugins: [react()], resolve: { alias: { "@": path.join(root, "src") } }, build: { outDir: site, emptyOutDir: true, target: "es2020", rollupOptions: { input: path.join(root, "dev/chat-perf.html") } } });
for (const i of [1, 2, 3]) copyFileSync(path.join(dir, `poll${i}.json`), path.join(site, "dev", `poll${i}.json`));

const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json" };
const server = createServer((req, res) => {
  const f = path.join(site, decodeURIComponent(new URL(req.url, "http://x").pathname));
  if (!f.startsWith(site) || !existsSync(f)) return res.writeHead(404).end();
  res.writeHead(200, { "content-type": TYPES[path.extname(f)] ?? "application/octet-stream" });
  createReadStream(f).pipe(res);
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));

const profile = path.resolve(dir, `edge-${Date.now()}`);
mkdirSync(profile, { recursive: true });
const edge = spawn("C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe", ["--headless=new", `--user-data-dir=${profile}`, "--remote-debugging-port=0", "--disable-extensions", "--no-first-run", "--window-size=1600,1000", "about:blank"], { stdio: ["ignore", "ignore", "pipe"] });
const end = () => {
  server.close();
  try {
    execFileSync("taskkill", ["/PID", String(edge.pid), "/T", "/F"], { stdio: "ignore" });
  } catch {
    /* já saiu */
  }
};
process.on("exit", end);
const port = await new Promise((ok, no) => {
  setTimeout(() => no(new Error("o Edge não abriu a porta")), 15000);
  edge.stderr.on("data", (b) => {
    const m = /ws:\/\/127\.0\.0\.1:(\d+)/.exec(String(b));
    if (m) ok(m[1]);
  });
});

async function page(url) {
  const t = await (await fetch(`http://127.0.0.1:${port}/json/new?${encodeURIComponent(url)}`, { method: "PUT" })).json();
  const ws = new WebSocket(t.webSocketDebuggerUrl);
  await new Promise((r) => (ws.onopen = r));
  let n = 0;
  const wait = new Map();
  ws.onmessage = (e) => {
    const m = JSON.parse(e.data);
    if (m.id) wait.get(m.id)?.(m);
  };
  const send = (method, params = {}) => new Promise((ok, no) => {
    wait.set(++n, (m) => (m.error ? no(new Error(`${method}: ${m.error.message}`)) : ok(m.result)));
    ws.send(JSON.stringify({ id: n, method, params }));
  });
  const run = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
    return r.result.value;
  };
  return { send, run, close: () => fetch(`http://127.0.0.1:${port}/json/close/${t.id}`) };
}
const pct = (a, p) => (a.length ? Math.round([...a].sort((x, y) => x - y)[Math.min(a.length - 1, Math.floor(a.length * p))] * 10) / 10 : null);
const out = {};

for (const style of styles.split(",")) {
  const p = await page(`http://127.0.0.1:${server.address().port}/dev/chat-perf.html?style=${style}&n=${count}`);
  await p.send("Performance.enable");
  if (Number(slow) > 1) await p.send("Emulation.setCPUThrottlingRate", { rate: Number(slow) });
  while (!(await p.run(`document.documentElement.dataset.ready === "1"`))) await sleep(100);
  const cost = async (work) => {
    const get = async () => Object.fromEntries((await p.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value]));
    const a = await get();
    await work();
    const b = await get();
    const s = b.Timestamp - a.Timestamp;
    const per = (k) => Math.round(((b[k] - a[k]) * 1000) / s);
    return { tarefa: per("TaskDuration"), script: per("ScriptDuration"), layout: per("LayoutDuration"), estilo: per("RecalcStyleDuration") }; // ms por segundo
  };
  const r = (out[style] = {});
  await p.run("__perf.open(3)"); // aquece o JIT; a primeira do dia está em `primeira`
  r.primeira = await p.run("__perf.open(1)");
  r.outraAba = await p.run("__perf.open(2)");
  r.voltar = await p.run("__perf.open(1)");
  r.redesenhoMs = Math.round((await p.run("__perf.redraws(20)")) * 10) / 10;

  // digitar
  await p.run(`document.querySelector(".bc-input").focus()`);
  for (const ch of "uma frase comum escrita no campo") {
    await p.send("Input.dispatchKeyEvent", { type: "keyDown", key: ch, text: ch });
    await p.send("Input.dispatchKeyEvent", { type: "keyUp", key: ch });
    await sleep(30);
  }
  const keys = await p.run("__perf.keys.splice(0)");
  r.tecla = { p50: pct(keys, 0.5), p95: pct(keys, 0.95), max: pct(keys, 1) };

  // rolar para cima e voltar
  const roll = async (sign) => {
    await p.run("__perf.record(true).length");
    for (let i = 0; i < 60; i++) {
      await p.send("Input.dispatchMouseEvent", { type: "mouseWheel", x: 700, y: 500, deltaX: 0, deltaY: sign * 400 });
      await sleep(12);
    }
    const f = await p.run("__perf.record(false)");
    return { p50: pct(f, 0.5), p95: pct(f, 0.95), max: pct(f, 1), acima50: f.filter((x) => x > 50).length };
  };
  r.rolar = await roll(-1);
  r.descer = await roll(1);
  await p.run(`(() => { const e = document.querySelector(".bc-scroll"); e.scrollTop = e.scrollHeight; })()`);
  await sleep(300);

  // agente trabalhando: mensagem que cresce a cada 700 ms; depois só as animações
  await p.run("__perf.busy(true)");
  await sleep(2500);
  await p.run("__perf.long.splice(0).length");
  r.aoVivo = await cost(async () => {
    for (let i = 0; i < 8; i++) {
      await p.run(`__perf.grow(1, "Mais um **passo** do trabalho em \`src/lib/a.ts\`, com texto novo a cada consulta. ")`);
      await sleep(700);
    }
  });
  r.aoVivo.maior = Math.round(await p.run("Math.max(0, ...__perf.long.splice(0).map((l) => l.ms))"));
  r.soEsperando = await cost(() => sleep(3000));
  await p.close();
}
console.log(JSON.stringify(out, null, 1).replace(/\n\s{3,}/g, " "));
end();
process.exit(0);

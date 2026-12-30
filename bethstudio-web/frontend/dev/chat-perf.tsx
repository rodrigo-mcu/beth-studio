// Medição do chat com conversas enormes (sintéticas). Quem dirige é scripts/chat-perf.mjs, que também diz como rodar.
// ?style=bubbles|fluid|margin|clean  ?n=300 (mensagens que a primeira consulta traz)
import { useState } from "react";
import { createRoot } from "react-dom/client";
import { flushSync } from "react-dom";
import "../src/index.css";
import { ChatView } from "../src/components/ChatView.tsx";
import type { ChatItem, ChatPoll, ChatStyle } from "../src/lib/chat.ts";

const q = new URLSearchParams(location.search);
const style = (q.get("style") as ChatStyle | null) ?? "margin";
const count = Number(q.get("n") ?? 300);

interface Conv {
  body: string; // o que o servidor mandaria na primeira consulta
  rev: number;
  live: ChatItem | null;
}
const convs: Conv[] = [];
let busy = false;
let latency = 20;

const conn = {
  api: async (path: string, body?: { pane: number; epoch?: number; since?: number }): Promise<unknown> => {
    if (path === "/api/chat/close") return {};
    if (path !== "/api/chat/poll" || !body) return { panes: {}, providers: [] };
    const c = convs[body.pane - 1];
    await new Promise((r) => setTimeout(r, latency));
    const full = !body.since || body.epoch !== 1;
    const phase = busy ? "busy" : "ready";
    if (full) return { ...(JSON.parse(c.body) as ChatPoll), rev: c.rev, phase };
    const items = c.live && c.live.rev > body.since! ? [c.live] : [];
    return { state: "ok", session: `s${body.pane}`, epoch: 1, rev: c.rev, reset: false, items, phase, has_older: true, usage: { tokens: 559_000 + c.rev, model: "claude-sonnet-5-6" } };
  },
  getBlob: async () => {
    throw new Error("sem servidor");
  },
  paste: () => true,
  send: () => true,
  upload: async () => ({ text: "" }),
  lastScreenText: () => "",
  onScreen: () => () => undefined,
} as never;

let show: (n: number) => void = () => undefined;
let redraw: () => void = () => undefined;

function Page() {
  const [tab, setTab] = useState(0);
  const [, setN] = useState(0);
  show = (n) => flushSync(() => setTab(n));
  redraw = () => flushSync(() => setN((x) => x + 1));
  return (
    <div style={{ height: "100vh", display: "flex", flexDirection: "column" }}>
      <header style={{ height: 34, flex: "none" }}>aba {tab}</header>
      <div className="relative min-h-0 flex-1">
        {tab > 0 && <ChatView key={tab} styleOverride={style} conn={conn} pane={tab} session={`s${tab}`} mode="chat" waiting={false} readOnly={false} onShowTerminal={() => undefined} className="absolute inset-0" />}
      </div>
    </div>
  );
}

const frame = () => new Promise<number>((r) => requestAnimationFrame(() => setTimeout(() => r(performance.now()), 0)));
const long: { at: number; ms: number }[] = [];
new PerformanceObserver((l) => l.getEntries().forEach((e) => long.push({ at: e.startTime, ms: e.duration }))).observe({ type: "longtask" });

/** Do clique até a conversa estar na tela, e quanto a página ficou presa até sossegar. */
async function open(tab: number) {
  const t0 = performance.now();
  show(tab);
  const ready = () => {
    const s = document.querySelector(".bc-scroll");
    return !!s?.querySelector(".bc-md") && s.scrollHeight > s.clientHeight;
  };
  let seen = 0;
  while (performance.now() - t0 < 20_000) {
    const t = await frame();
    if (ready()) {
      seen = t - t0;
      break;
    }
  }
  await new Promise((r) => setTimeout(r, 1500));
  const mine = long.filter((l) => l.at >= t0 - 1);
  const el = document.querySelector(".bc-scroll")!;
  return {
    visivel: Math.round(seen),
    preso: Math.round(mine.reduce((s, l) => s + l.ms, 0)),
    maior: Math.round(Math.max(0, ...mine.map((l) => l.ms))),
    nos: document.querySelectorAll(".bc-col *").length,
    noFim: el.scrollHeight - el.scrollTop - el.clientHeight < 3,
  };
}

/** Uma mensagem do agente que cresce, como numa resposta ao vivo. */
function grow(pane: number, text: string) {
  const c = convs[pane - 1];
  c.rev++;
  const prev = c.live?.blocks?.[0]?.text ?? "";
  c.live = { id: "vivo", seq: 1e15, kind: "assistant", ts: new Date().toISOString(), rev: c.rev, blocks: [{ kind: "text", text: prev + text }, { kind: "tool", tool: "Bash", brief: `passo ${c.rev}`, input: "{}", pending: true }] };
}

/** Intervalo entre quadros enquanto algo de fora mexe na página. */
let frames: number[] = [];
let recording = false;
function record(on: boolean) {
  if (!on) {
    recording = false;
    return frames;
  }
  frames = [];
  recording = true;
  let last = performance.now();
  const step = (t: number) => {
    frames.push(t - last);
    last = t;
    if (recording) requestAnimationFrame(step);
  };
  requestAnimationFrame(step);
  return [];
}
const keys: number[] = [];
window.addEventListener(
  "keydown",
  (e) => {
    void frame().then((t) => keys.push(t - e.timeStamp));
  },
  true,
);

async function redraws(n: number) {
  const t0 = performance.now();
  for (let i = 0; i < n; i++) redraw();
  return (performance.now() - t0) / n;
}

Object.assign(window, { __perf: { open, grow, record, keys, long, redraws, busy: (v: boolean) => (busy = v), latency: (v: number) => (latency = v) } });

void Promise.all([1, 2, 3].map((i) => fetch(`./poll${i}.json`).then((r) => r.json() as Promise<ChatPoll>))).then((ps) => {
  for (const p of ps) convs.push({ body: JSON.stringify({ ...p, epoch: 1, items: p.items.slice(-count) }), rev: p.rev, live: null });
  createRoot(document.getElementById("root")!).render(<Page />);
  document.documentElement.dataset.ready = "1";
});

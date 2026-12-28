// Servidor de mentira do modo demonstração: responde ao socket (/ws) e à API
// (/api/...) que a página do celular usa, com o conteúdo fixo de content.ts.
// Roda inteiro dentro da página, sem rede. install.ts liga isto ao
// WebSocket e ao fetch do navegador. Testado em tests/phoneDemo.test.ts.

import { demoContent, type DemoChatTurn, type DemoContent, type DemoLang, type DemoPane } from "./content.ts";
import type { AgentCommand, AgentMenu } from "../../lib/agentMenu.ts";

export type Emit = (ev: Record<string, unknown>) => void;

export interface ApiReply {
  status: number;
  body: unknown;
}

interface PaneState {
  pane: DemoPane;
  /** linhas da tela (a última é a do cursor) */
  lines: string[];
  /** texto colado/digitado e ainda sem Enter */
  pending: string;
  /** prompt na última linha (null: tela de agente, a linha de digitar nasce ao digitar) */
  prompt: string | null;
  waiting: boolean;
}

interface ChatItemOut {
  id: string;
  seq: number;
  kind: "user" | "assistant";
  text?: string;
  done: boolean;
  blocks?: { kind: "text" | "tool"; text?: string; tool?: string; brief?: string; result?: string; has_result?: boolean }[];
  rev: number;
}

const COLS = 48;
const ROWS = 30;
/** a conversa em balões é a do terminal do Claude */
const CHAT_PANE = 1;

/** /mcp e /model no terminal do Claude: o menu que vira botões (agent_menu.go). */
const DEMO_MCP: AgentMenu = {
  kind: "menu",
  title: "MCP servers",
  context: ["3 servers"],
  options: [
    { label: "✔ github", detail: "26 tools", group: "User MCPs" },
    { label: "✔ postgres", detail: "4 tools", group: "User MCPs" },
    { label: "✘ figma", detail: "failed", group: "Project MCPs" },
  ],
  selected: 0,
  hint: "↑/↓ to navigate · enter to view · esc to close",
};

const DEMO_MODEL: AgentMenu = {
  kind: "menu",
  title: "Select model",
  options: [
    { label: "Default (recommended)", detail: "Best for everyday, complex tasks", num: 1 },
    { label: "Opus ✔", detail: "For complex work", num: 2 },
    { label: "Sonnet", detail: "Most efficient for simpler tasks", num: 3 },
    { label: "Haiku", detail: "Fastest for quick answers", num: 4 },
  ],
  selected: 1,
  numbered: true,
  hint: "↑/↓ to navigate · enter to save · esc to cancel",
};

const DEMO_COMMANDS: AgentCommand[] = [
  { name: "/mcp", desc: "MCP servers", source: "builtin", send: "now" },
  { name: "/model", desc: "Switch model", source: "builtin", send: "now" },
  { name: "/compact", desc: "Summarize the conversation to free context", source: "builtin", send: "box" },
  { name: "/clear", desc: "Start a new conversation", source: "builtin", send: "box" },
  { name: "/context", desc: "What fills the context", source: "builtin", send: "now" },
  { name: "/review-pr", desc: "Review the open pull request", source: "project", send: "box", hint: "[number]" },
];

/** Tira teclas de controle (setas, Esc, Ctrl+...) do que chega do celular; Backspace apaga. */
export function typedText(prev: string, data: string): { text: string; enter: boolean } {
  let text = prev;
  let enter = false;
  const clean = data.replace(/\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b[@-_]?/g, "");
  for (const ch of clean) {
    if (ch === "\r" || ch === "\n") {
      enter = true;
      break;
    }
    if (ch === "\x7f" || ch === "\b") text = text.slice(0, -1);
    else if (ch === "\x15") text = "";
    else if (ch >= " ") text += ch;
  }
  return { text, enter };
}

export class DemoServer {
  readonly content: DemoContent;
  private panes = new Map<number, PaneState>();
  private sockets = new Set<Emit>();
  private watched = new Map<Emit, number[]>();
  private chat: ChatItemOut[] = [];
  private rev = 0;
  private sentIds = new Set<string>();
  private nextPane = 10;
  private suggestion: string;
  /** menu aberto no terminal do Claude */
  private menu: AgentMenu | null = null;
  private readonly now: () => number;
  private readonly later: (fn: () => void, ms: number) => void;

  constructor(lang: DemoLang, opts?: { now?: () => number; later?: (fn: () => void, ms: number) => void }) {
    this.content = demoContent(lang);
    this.now = opts?.now ?? Date.now;
    this.later = opts?.later ?? ((fn, ms) => void setTimeout(fn, ms));
    for (const p of this.content.panes) {
      const lines = p.screen.split("\n");
      this.panes.set(p.pane_id, { pane: p, lines, pending: "", prompt: p.agent_name ? null : (lines[lines.length - 1] ?? ""), waiting: !!p.waiting });
    }
    this.suggestion = this.content.suggestion;
    for (const t of this.content.chat) this.pushChat(t);
  }

  // ------------------------------------------------------------ socket

  /** Socket aberto: manda o estado como o Go manda ao conectar. */
  open(emit: Emit) {
    this.sockets.add(emit);
    emit({ ev: "status", state: "up", message: "", read_only: false });
    emit({ ev: "pane_agents", agents: this.agentNames(), admin: [] });
    emit({ ev: "list", panes: this.paneInfos() });
    for (const s of this.panes.values()) {
      if (s.waiting) emit({ ev: "agent", pane_id: s.pane.pane_id, waiting: true, reason: "input", detail: s.pane.waiting ?? "" });
    }
  }

  close(emit: Emit) {
    this.sockets.delete(emit);
    this.watched.delete(emit);
  }

  message(emit: Emit, raw: string) {
    let m: Record<string, unknown>;
    try {
      m = JSON.parse(raw) as Record<string, unknown>;
    } catch {
      return;
    }
    const pane = typeof m.pane_id === "number" ? m.pane_id : -1;
    switch (m.op) {
      case "list":
        emit({ ev: "list", panes: this.paneInfos() });
        break;
      case "watch": {
        const ids = Array.isArray(m.pane_ids) ? (m.pane_ids.filter((x) => typeof x === "number") as number[]) : [];
        this.watched.set(emit, ids);
        for (const id of ids) this.sendScreen(emit, id);
        break;
      }
      case "scroll":
      case "resize":
      case "mouse":
        this.sendScreen(emit, pane);
        break;
      case "send":
      case "paste":
        if (pane === CHAT_PANE && this.menu && m.data === "\x1b") {
          this.setMenu(null);
          break;
        }
        this.type(pane, typeof m.data === "string" ? m.data : "");
        break;
      case "menu_pick":
        this.pickMenu(emit, typeof m.data === "string" ? m.data : "", typeof m.kind === "string" ? m.kind : "");
        break;
      case "shells":
        emit({ ev: "shells", shells: this.content.launchers.map((l) => ({ id: l.shell_id, label: l.name })) });
        break;
      case "spawn": {
        const id = this.addPane(typeof m.shell_id === "string" ? m.shell_id : "powershell", "");
        emit({ ev: "spawned", request_id: m.request_id, pane_id: id, tab_id: id, window_id: 1 });
        this.broadcastList();
        break;
      }
      case "kill":
        if (this.panes.delete(pane)) this.broadcast({ ev: "pane_gone", pane_id: pane });
        break;
      case "dismiss_agent":
        this.setWaiting(pane, false);
        break;
    }
  }

  // ------------------------------------------------------------ API

  api(method: string, path: string, body: unknown): ApiReply {
    const b = (body && typeof body === "object" ? body : {}) as Record<string, unknown>;
    const route = path.replace(/^https?:\/\/[^/]+/, "").split("?")[0] ?? "";
    const pane = typeof b.pane_id === "number" ? b.pane_id : -1;
    switch (route) {
      case "/api/phone/me":
        // 404 em localhost: a página entra no modo "local" (sem Sair, sem aviso de PC desligado)
        return { status: 404, body: { error: "demo" } };
      case "/api/term/list":
        return { status: 200, body: { panes: [] } };
      case "/api/phone/names":
        return { status: 200, body: Object.fromEntries([...this.panes.values()].map((s) => [String(s.pane.pane_id), s.pane.name])) };
      case "/api/phone/content":
        return { status: 200, body: { panes: Object.fromEntries([...this.panes.values()].map((s) => [String(s.pane.pane_id), s.lines.join("\n")])) } };
      case "/api/phone/chat/poll":
        return { status: 200, body: this.poll(Number(b.pane), typeof b.session === "string" ? b.session : "", Number(b.since) || 0) };
      case "/api/phone/chat/close":
        return { status: 200, body: {} };
      case "/api/phone/message": {
        // Mesma forma de phone_message.go: texto + Enter uma vez por id.
        if (!this.panes.has(pane)) return { status: 410, body: { ok: false, pasted: false, error: "demo" } };
        const id = String(b.id);
        if (!this.sentIds.has(id)) {
          this.sentIds.add(id);
          if (typeof b.text === "string") this.type(pane, b.text);
          this.type(pane, "\r");
        }
        // as horas da conversa de exemplo são inventadas (poll): recua para a mensagem casar
        return { status: 200, body: { ok: true, pasted: true, at: this.now() - 5 * 60_000 } };
      }
      case "/api/phone/commands":
        return { status: 200, body: { agent: "claude", commands: DEMO_COMMANDS } };
      case "/api/phone/text":
        return { status: 200, body: { text: typeof b.text === "string" ? b.text : "" } };
      case "/api/phone/launchers":
        if (method === "POST") return { status: 403, body: { error: "demo" } };
        return {
          status: 200,
          body: {
            launchers: this.content.launchers.map((l) => ({ ...l })),
            can_edit: false,
            shells: this.content.launchers.map((l) => ({ id: l.shell_id, label: l.name })),
            folders: this.content.launchers.map((l) => ({ path: l.cwd, side: l.shell_id.startsWith("wsl.") ? "wsl" : "windows" })),
          },
        };
      case "/api/phone/launch": {
        const l = this.content.launchers.find((x) => x.id === b.id);
        if (!l) return { status: 404, body: { ok: false, error: "demo" } };
        const id = this.addPane(l.shell_id, l.name, typeof b.cwd === "string" && b.cwd ? b.cwd : l.cwd);
        this.later(() => this.broadcastList(), 0);
        return { status: 200, body: { ok: true, pane_id: id } };
      }
      default:
        return { status: 404, body: { error: "Não disponível na demonstração." } };
    }
  }

  // ------------------------------------------------------------ estado

  paneInfos() {
    return [...this.panes.values()].map(({ pane: p }, i) => ({
      window_id: 1,
      tab_id: p.pane_id,
      pane_id: p.pane_id,
      workspace: "default",
      size: { rows: ROWS, cols: COLS },
      title: p.title,
      cwd: p.cwd,
      cursor_x: 0,
      cursor_y: 0,
      tab_title: p.name,
      window_title: "Beth Studio",
      is_active: i === 0,
      is_zoomed: false,
      kind: p.kind,
      kind_label: p.kind_label,
      distro: p.distro,
      agent: !!p.agent_name,
      agent_name: p.agent_name,
    }));
  }

  private agentNames(): Record<string, string> {
    const out: Record<string, string> = {};
    for (const s of this.panes.values()) if (s.pane.agent_name) out[String(s.pane.pane_id)] = s.pane.agent_name;
    return out;
  }

  screenOf(id: number): string | undefined {
    return this.panes.get(id)?.lines.join("\n");
  }

  private screenEvent(id: number) {
    const s = this.panes.get(id);
    if (!s) return null;
    const lines = s.lines.slice(-ROWS);
    return {
      ev: "screen",
      pane_id: id,
      cols: COLS,
      rows: ROWS,
      cursor_x: (lines[lines.length - 1] ?? "").length,
      cursor_y: lines.length - 1,
      cursor_visible: true,
      text: lines.join("\r\n"),
      offset: 0,
      scrollback: Math.max(0, s.lines.length - ROWS),
    };
  }

  private sendScreen(emit: Emit, id: number) {
    const ev = this.screenEvent(id);
    if (!ev) return;
    emit(ev);
    if (id === CHAT_PANE) {
      emit({ ev: "claude_input", pane_id: id, kind: this.suggestion ? "suggestion" : "empty", text: this.suggestion });
      emit({ ev: "agent_menu", pane_id: id, menu: this.menu });
    }
  }

  private setMenu(menu: AgentMenu | null) {
    this.menu = menu;
    this.refresh(CHAT_PANE);
  }

  private pickMenu(emit: Emit, label: string, kind: string) {
    const m = this.menu;
    const reply = (ok: boolean, error?: string) => emit({ ev: "menu_pick", pane_id: CHAT_PANE, ok, label, ...(error ? { error } : {}) });
    if (!m) return reply(false, "O menu não está mais na tela.");
    if (kind) return reply(true);
    const i = m.options.findIndex((o) => o.label === label);
    if (i < 0) return reply(false, "O menu mudou. Confira as opções e toque de novo.");
    if (m.title === "MCP servers") {
      const name = label.replace(/^\S+\s+/, "");
      this.setMenu({ kind: "menu", title: name, context: ["Status: ✔ connected"], options: ["View tools", "Reconnect", "Disable", "Back"].map((l) => ({ label: l })), selected: 0 });
    } else if (label === "Back") {
      this.setMenu({ ...DEMO_MCP, selected: 0 });
    } else {
      const s = this.panes.get(CHAT_PANE);
      s?.lines.push("", `  ⎿  ${label.replace(/\s*✔$/, "")}`);
      this.setMenu(null);
    }
    reply(true);
  }

  private refresh(id: number) {
    for (const [emit, ids] of this.watched) if (ids.includes(id)) this.sendScreen(emit, id);
  }

  private broadcast(ev: Record<string, unknown>) {
    for (const emit of this.sockets) emit(ev);
  }

  private broadcastList() {
    this.broadcast({ ev: "pane_agents", agents: this.agentNames(), admin: [] });
    this.broadcast({ ev: "list", panes: this.paneInfos() });
  }

  private setWaiting(id: number, waiting: boolean) {
    const s = this.panes.get(id);
    if (!s || s.waiting === waiting) return;
    s.waiting = waiting;
    this.broadcast({ ev: "agent", pane_id: id, waiting, reason: waiting ? "input" : "dismissed", detail: waiting ? (s.pane.waiting ?? "") : "" });
  }

  private addPane(shellId: string, name: string, cwd?: string): number {
    const id = this.nextPane++;
    const l = this.content.launchers.find((x) => x.shell_id === shellId);
    const wsl = shellId.startsWith("wsl.");
    const dir = cwd || l?.cwd || (wsl ? "/home/dev" : "C:\\demo");
    const prompt = wsl ? `dev@pc:${dir.replace(/^\/home\/dev/, "~")}$ ` : `PS ${dir}> `;
    const pane: DemoPane = {
      pane_id: id,
      name: name || l?.name || (wsl ? "Ubuntu" : "PowerShell"),
      kind: wsl ? "wsl" : "powershell",
      kind_label: wsl ? "WSL" : "PowerShell",
      distro: wsl ? "Ubuntu" : undefined,
      cwd: dir,
      title: name || (wsl ? "bash" : "PowerShell"),
      screen: prompt,
    };
    this.panes.set(id, { pane, lines: [prompt], pending: "", prompt, waiting: false });
    return id;
  }

  /** Teclas e textos do celular: aparecem na linha do cursor; Enter responde. */
  private type(id: number, data: string) {
    const s = this.panes.get(id);
    if (!s || !data) return;
    const t = typedText(s.pending, data);
    if (s.prompt === null) {
      if (!t.text && !t.enter) return;
      s.prompt = "> ";
      s.lines.push("", s.prompt);
    }
    s.pending = t.text;
    s.lines[s.lines.length - 1] = s.prompt + s.pending;
    if (t.enter) {
      const line = s.pending.trim();
      s.pending = "";
      if (line) this.answer(s, line);
    }
    this.refresh(id);
  }

  private answer(s: PaneState, line: string) {
    const id = s.pane.pane_id;
    if (s.pane.agent_name) {
      if (id === CHAT_PANE && (line === "/mcp" || line === "/model")) {
        s.prompt = null;
        this.menu = line === "/mcp" ? DEMO_MCP : DEMO_MODEL;
        return;
      }
      s.lines.push("", `● ${this.content.reply(line)}`);
      s.prompt = null;
      if (id === CHAT_PANE) {
        this.suggestion = "";
        this.pushChat({ kind: "user", text: line });
        this.later(() => {
          this.pushChat({ kind: "assistant", blocks: [{ kind: "text", text: this.content.reply(line) }] });
        }, 600);
      }
      this.setWaiting(id, false);
      return;
    }
    s.lines.push(this.content.echo(line), s.prompt ?? "");
  }

  private pushChat(t: DemoChatTurn) {
    this.rev += 1;
    const seq = this.chat.length + 1;
    this.chat.push({
      id: `demo-${seq}`,
      seq,
      kind: t.kind,
      text: t.text,
      done: true,
      blocks: t.blocks?.map((b) => (b.kind === "tool" ? { ...b, has_result: !!b.result } : { ...b })),
      rev: this.rev,
    });
  }

  /** Mesma forma de phone_chat.go: tudo na primeira vez (reset), depois só o que mudou. */
  poll(pane: number, session: string, since: number) {
    const stats = { lines: 0, skipped: 0, read_kb: 0 };
    if (pane !== CHAT_PANE) return { state: "none", epoch: 1, rev: 0, reset: false, items: [], has_older: false, stats };
    const reset = session !== "demo" || since <= 0 || since > this.rev;
    const items = reset ? this.chat : this.chat.filter((i) => i.rev > since);
    return {
      state: "ok",
      session: "demo",
      epoch: 1,
      rev: this.rev,
      reset,
      items: items.map((i) => ({ ...i, ts: new Date(this.now() - (this.chat.length - i.seq) * 60_000).toISOString() })),
      phase: "",
      has_older: false,
      usage: { tokens: 18240, output: 412 },
      stats,
    };
  }
}

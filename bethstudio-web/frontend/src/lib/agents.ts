// "Agente aguardando" (patch 0175) e criacao de terminais (patch 0176):
// funcoes puras testadas em tests/agents.test.ts.

import { wslFromUNC } from "./folderBrowser.ts";
import { stripFileScheme } from "./localFile.ts";
import type { AgentTool } from "./paneIdentity.ts";

export interface AgentEvent {
  ev: "agent";
  pane_id: number;
  waiting: boolean;
  reason: string; // bell | toast | user_var | input | dismissed
  detail?: string;
}

export interface AgentInfo {
  pane: number;
  reason: string;
  detail: string;
  since: number;
}

export type AgentState = Record<number, AgentInfo>;

/** Aplica um evento: waiting:true marca (mantendo o "desde"), false limpa. */
export function applyAgent(state: AgentState, ev: AgentEvent, now = Date.now()): AgentState {
  if (ev.waiting) {
    const prev = state[ev.pane_id];
    return { ...state, [ev.pane_id]: { pane: ev.pane_id, reason: ev.reason, detail: ev.detail ?? "", since: prev?.since ?? now } };
  }
  if (!(ev.pane_id in state)) return state;
  const next = { ...state };
  delete next[ev.pane_id];
  return next;
}

/** Panes aguardando que ainda existem no host, o mais antigo primeiro. */
export function waitingList(state: AgentState, alive?: Set<number>): AgentInfo[] {
  return Object.values(state)
    .filter((a) => !alive || alive.has(a.pane))
    .sort((a, b) => a.since - b.since || a.pane - b.pane);
}

export function reasonLabel(a: AgentInfo): string {
  const r: Record<string, string> = {
    bell: "sino",
    toast: "notificação",
    user_var: "status do agente",
  };
  const base = r[a.reason] ?? a.reason;
  return a.detail ? `${base}: ${a.detail}` : base;
}

/** Fase do chat na lista: rodando (spinner no título), aguardando você, ou pronto. */
export type AgentChatPhase = "none" | "running" | "waiting" | "ready";

// Claude / braille no começo do título; Cursor (com /status-indicators) põe
// emoji + rótulo em qualquer lugar: ⏳ Working, ⌨️ Running shell…
const WORKING_TITLE_START = /^[⠀-⣿◐-◓✢-✽⏺●○·✳✻✶*]+/u;
const WORKING_TITLE_CURSOR =
  /(?:⏳\s*Working|⌨️\s*Running|🧭\s*Planning|📋\s*Queued|\bWorking…|\bWorking\.\.\.)/i;
const WAITING_TITLE_CURSOR = /(?:❓\s*Waiting|🔐\s*Waiting|\bWaiting for you|\bWaiting for confirmation)/i;
const READY_TITLE_CURSOR = /✅\s*Ready/i;
// Cursor TUI: status ao vivo no rodapé (legado "ctrl+c to stop"; UI nova
// "Calling 38.2k tokens" / Thinking… / Generating…). Só o final da tela.
const WORKING_SCREEN =
  /(?:ctrl\+c to stop|\bCalling\s+[\d.,]+\s*k?\s*tokens|\bCalling[.…]+|\bThinking[.…]+|\bGenerating[.…]+|\bEsc to (?:cancel|interrupt|stop))/i;

/** Título com spinner / status de “trabalhando” (Claude ou Cursor). */
export function titleLooksWorking(title: string): boolean {
  const t = title ?? "";
  return WORKING_TITLE_START.test(t.trimStart()) || WORKING_TITLE_CURSOR.test(t);
}

/** Título com status de espera do Cursor (❓ / 🔐), além do mapa de agentes. */
export function titleLooksWaiting(title: string): boolean {
  return WAITING_TITLE_CURSOR.test(title ?? "");
}

/** Tela do terminal indica turno em andamento (Cursor TUI). */
export function screenLooksWorking(screen: string | undefined): boolean {
  if (!screen) return false;
  // Só o final: texto antigo de um turno anterior não conta.
  const tail = screen.length > 2400 ? screen.slice(-2400) : screen;
  return WORKING_SCREEN.test(tail);
}

/** Agente no meio do turno: título e/ou tela. */
export function agentLooksWorking(title: string | undefined, screen?: string): boolean {
  if (titleLooksWorking(title ?? "")) return true;
  if (READY_TITLE_CURSOR.test(title ?? "")) return false;
  return screenLooksWorking(screen);
}

/** Aviso recente de um gancho do Claude ou do Codex. */
export interface HookPhase {
  phase: "running" | "waiting" | "ready";
  at: number;
}

const HOOK_FRESH_MS = 45 * 60 * 1000;
const HOOK_WAITING_MS = 2 * 60 * 60 * 1000;

/** O gancho ainda vale? "rodando" envelhece em 45 min; uma permissão pode ficar 2 h. */
export function freshHook(h: HookPhase | undefined, now = Date.now()): HookPhase["phase"] | null {
  if (!h) return null;
  if (h.phase !== "running" && h.phase !== "waiting" && h.phase !== "ready") return null;
  if (h.at - now > 60_000) return null;
  const age = Math.max(0, now - h.at);
  const win = h.phase === "waiting" ? HOOK_WAITING_MS : HOOK_FRESH_MS;
  return age <= win ? h.phase : null;
}

/** Fase do chat a partir do título, da tela, do nome do agente e do mapa de espera.
 *  Um gancho recente ganha da tela quieta. A tela que mostra espera ou trabalho
 *  ganha de um gancho que disse "pronto". */
export function agentChatPhase(opts: {
  title?: string;
  screen?: string;
  agentName?: string;
  agentFlag?: boolean | string;
  waiting?: boolean;
  hook?: HookPhase;
}): AgentChatPhase {
  const isAgent = !!(opts.agentName || opts.agentFlag);
  if (!isAgent) return "none";
  if (opts.waiting || titleLooksWaiting(opts.title ?? "")) return "waiting";
  const hook = freshHook(opts.hook);
  if (hook === "waiting") return "waiting";
  if (hook === "running") return "running";
  if (agentLooksWorking(opts.title, opts.screen)) return "running";
  return "ready";
}

/** Tira o request_id de um erro da ponte: "spawn x (request r1): ...". */
export function requestIdFromError(message: string): string | null {
  const m = /\(request ([A-Za-z0-9_-]+)\)/.exec(message);
  return m ? m[1] : null;
}

/** Pedidos com resposta assincrona, correlacionados por id. */
// Com o PC muito ocupado o host já levou mais de 40 s para abrir um terminal (2026-12-01) e
// abre um de cada vez. Desistir antes fazia a pessoa pedir de novo e ficar com dois.
export const SPAWN_TIMEOUT_MS = 120_000;

export class Pending<T> {
  private map = new Map<string, { resolve: (v: T) => void; reject: (e: Error) => void; timer: ReturnType<typeof setTimeout> }>();

  add(id: string, timeoutMs: number): Promise<T> {
    return new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.map.delete(id);
        reject(new Error("sem resposta do Beth Studio"));
      }, timeoutMs);
      this.map.set(id, { resolve, reject, timer });
    });
  }

  resolve(id: string, v: T): boolean {
    const p = this.map.get(id);
    if (!p) return false;
    clearTimeout(p.timer);
    this.map.delete(id);
    p.resolve(v);
    return true;
  }

  reject(id: string, e: Error): boolean {
    const p = this.map.get(id);
    if (!p) return false;
    clearTimeout(p.timer);
    this.map.delete(id);
    p.reject(e);
    return true;
  }

  get size() {
    return this.map.size;
  }
}

export type ShellKind = "powershell" | "cmd" | "wsl" | "container" | "gitbash" | "ssh" | "log" | "other";

export function shellKind(id: string): ShellKind {
  if (id === "powershell" || id === "pwsh" || id.startsWith("powershell") || id.startsWith("pwsh")) return "powershell";
  if (id === "cmd") return "cmd";
  if (id.startsWith("wsl")) return "wsl";
  if (id.startsWith("container")) return "container";
  if (id.startsWith("gitbash") || id.startsWith("git")) return "gitbash";
  if (id.startsWith("mobaxterm") || id.startsWith("ssh")) return "ssh";
  if (/(^|\.)(log|debug)(\.|$)/.test(id)) return "log"; // ex. "app.debug"
  return "other";
}

/**
 * Pasta inicial para um shell a partir do cwd (file://host/caminho) do
 * terminal em foco. Windows <-> WSL so' pelas regras conhecidas
 * (C:\x <-> /mnt/c/x); o resto fica vazio (o shell usa a pasta dele).
 */
export function spawnCwd(cwdUri: string, shellId: string): string {
  if (!cwdUri) return "";
  let path = cwdUri;
  if (path.startsWith("file://")) {
    const rest = path.slice(7);
    const i = rest.indexOf("/");
    path = i >= 0 ? rest.slice(i) : "";
    try {
      path = decodeURIComponent(path);
    } catch {
      /* mantem */
    }
  }
  path = path.replace(/\/+$/, "") || path;
  const kind = shellKind(shellId);
  const winDrive = /^\/([A-Za-z]):(\/.*)?$/.exec(path); // /C:/x
  const mnt = /^\/mnt\/([a-z])(\/.*)?$/.exec(path); // /mnt/c/x
  if (kind === "wsl") {
    if (winDrive) return `/mnt/${winDrive[1].toLowerCase()}${winDrive[2] ?? ""}`;
    return path.startsWith("/") ? path : "";
  }
  if (kind === "container") {
    return path.startsWith("/") ? path : "";
  }
  if (kind === "log" || kind === "ssh") return "";
  // macOS/Linux (login/zsh/bash → shellKind "other"): caminho absoluto Unix.
  if (kind === "other") {
    return path.startsWith("/") ? path : "";
  }
  if (winDrive) return `${winDrive[1].toUpperCase()}:${(winDrive[2] ?? "\\").replace(/\//g, "\\")}`;
  if (mnt) return `${mnt[1].toUpperCase()}:${(mnt[2] ?? "\\").replace(/\//g, "\\")}`;
  return "";
}

/** Onde o seletor de pasta deve abrir. Vazio = o SO escolhe. */
export function explorerStart(cwd: string): string {
  const t = cwd.trim();
  if (!t) return "";
  if (/^[A-Za-z]:[\\/]/.test(t) || t.startsWith("\\\\")) return t;
  const m = /^\/mnt\/([a-zA-Z])(\/.*)?$/.exec(t);
  if (m) {
    const rest = (m[2] ?? "").replace(/\//g, "\\");
    return `${m[1].toUpperCase()}:${rest || "\\"}`;
  }
  // macOS/Linux
  if (t.startsWith("/")) return t;
  return "";
}

/** Pasta escolhida no Explorer, no formato que o shell entende. */
export function cwdFromPickedFolder(winPath: string, shellId: string): string {
  const p = winPath.trim();
  if (shellKind(shellId) !== "wsl") return p;
  // Pasta de dentro do Linux (\\wsl.localhost\<distro>\home\...): o shell WSL usa /home/...
  const unc = wslFromUNC(p);
  if (unc) return unc.path;
  const m = /^([A-Za-z]):\\?(.*)$/.exec(p);
  if (!m) return p;
  const rest = m[2].replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
  const asFile = rest ? `/${m[1]}:/${rest}` : `/${m[1]}:/`;
  return spawnCwd(`file://localhost${asFile}`, shellId);
}

export const AGENT_COMMAND: Record<AgentTool, string> = {
  cursor: "cursor-agent",
  claude: "claude",
  codex: "codex",
  grok: "grok",
  gemini: "gemini",
};

/** CWD é argumento da ponte, nunca parte do comando enviado ao terminal. */
export function agentFolder(destination: string, cwd: string, shellId: string): string {
  const basePath = stripFileScheme(cwd).replace(/^\/([A-Za-z]:)/, "$1");
  const target = stripFileScheme(destination).replace(/^\/([A-Za-z]:)/, "$1");
  const windowsPath = /^(?:[A-Za-z]:[\\/]|\\\\)/;
  const wsl = shellKind(shellId) === "wsl";
  const base = wsl ? wslFromUNC(basePath)?.path ?? basePath : basePath;
  if (wsl && windowsPath.test(target)) {
    const unc = wslFromUNC(target);
    if (unc && shellId !== "wsl.default" && unc.distro.toLowerCase() !== shellId.slice(4).toLowerCase()) return "";
    if (!unc && !/^[A-Za-z]:/.test(target)) return "";
    return cwdFromPickedFolder(target, shellId);
  }
  if (target.startsWith("/")) return target;
  if (windowsPath.test(target)) return target.replace(/\//g, "\\");
  if (target === "~" && wsl) return target;
  if (target.startsWith("~")) return "";
  if (base.startsWith("/")) return base.replace(/\/$/, "") + "/" + target;
  if (windowsPath.test(base)) return (base.replace(/[\\/]$/, "") + "\\" + target).replace(/\//g, "\\");
  return "";
}

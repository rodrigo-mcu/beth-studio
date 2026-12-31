import type { PcInput } from "./pcInput";
import type { AgentMenu, MenuPickEvent } from "./agentMenu";
import type { PaneInfo, ScreenEvent, ServerEvent, SettingsEvent, ShellInfo, SocketState, SpawnedEvent, StartTabsEvent, StatusEvent } from "./types";
import { resumeNeedsReconnect, socketIsStale } from "../phone/retry";
import { applyAgent, Pending, requestIdFromError, SPAWN_TIMEOUT_MS, type AgentState } from "./agents";
import { apiBase } from "./remote";
import type { TermDragEvent } from "./termDrop";
import type { HostEvent } from "./hostBanner";
import type { RestoreEvent } from "./restoreBanner";
import type { ResumeOffer } from "./agentResume";
import type { AgentProc } from "./agentProcs";
import type { CpuHog } from "./cpuHogs";
import type { ProcsAlert } from "./idlePanes";
import type { PaneUsage } from "./paneUsage";
import type { CpuLimit } from "./cpuLimit";
import type { RamLimit } from "./ramLimit";
import { withAgentNames } from "./agentNames";
import { reportDiag } from "./diagReport";
import { isUserTyping } from "./quotaResume";
import { typingMeter } from "./typingMeter";
import { noteTyping } from "./typingPriority";

// Conexao WebSocket com o backend Go. Um unico socket por pagina; as telas
// (screen) vao direto para os assinantes de cada pane, sem passar pelo
// estado do React (chegam a cada ~30 ms).

type ScreenListener = (ev: ScreenEvent) => void;
type ClipboardListener = (text: string) => void;

export interface ConnectionSnapshot {
  socket: SocketState;
  status: StatusEvent | null;
  panes: PaneInfo[] | null;
  lastError: string | null;
  settings: SettingsEvent | null;
  /** panes com agente aguardando o usuario (patch 0175) */
  agents: AgentState;
  shells: ShellInfo[] | null;
  /** panes que estao em janela destacada (nativa) */
  termWindows: number[];
  /** estado do host visto pelo supervisor do Studio (null = ainda sem informacao) */
  host: HostEvent | null;
  /** restauracao dos terminais depois de uma queda (null = nenhuma) */
  restore: RestoreEvent | null;
  /** quando a restauracao terminou (ms; 0 = nao terminou) */
  restoreFinishedAt: number;
  /** terminais recriados que tinham uma sessão do Claude (agent_resume.go) */
  resumeOffers: ResumeOffer[];
  /** processos deixados pelos agentes rodando há muito tempo (agent_procs.go) */
  agentProcs: AgentProc[];
  /** processos com consumo alto de CPU há muito tempo (cpu_hogs.go) */
  cpuHogs: CpuHog[];
  /** aviso de processos demais que ainda vale (idle_panes.go; null = nenhum) */
  procsAlert: ProcsAlert | null;
  /** limite de CPU dos terminais (cpu_limit.go; null = ainda sem informação) */
  cpuLimit: CpuLimit | null;
  /** limite de RAM dos terminais (ram_limit.go; null = ainda sem informação) */
  ramLimit: RamLimit | null;
}

function readParams() {
  const q = new URLSearchParams(window.location.search);
  const token = q.get("t") ?? "";
  // `api` so' e' usado no `vite dev` (a UI roda em outra porta). No Studio
  // remoto as rotas ficam em /studio (remote.ts).
  const api = q.get("api") ?? window.location.host + apiBase();
  if (token && !q.get("api")) {
    // Tira o token da barra de endereco; o cookie (HttpOnly) cobre reloads.
    q.delete("t");
    const rest = q.toString();
    window.history.replaceState(null, "", window.location.pathname + (rest ? `?${rest}` : ""));
  }
  return { token, api };
}

export class Connection {
  private ws: WebSocket | null = null;
  private token: string;
  private apiHost: string;
  private backoff = 500;
  private timer: number | undefined;
  private disposed = false;
  /** vigia da conexão: o navegador não avisa quando o socket morre mudo (rede trocou, tela apagou) */
  private lastRx = 0;
  private probeAt = 0;
  private hiddenAt = 0;
  private watchTimer: number | undefined;
  private watched: number[] = [];
  /** Panes de `watched` que a página não mostra (agentes de outras abas). */
  private watchedBg: number[] = [];
  /** Offset de rolagem pedido por pane (reenviado ao reconectar). */
  private offsets = new Map<number, number>();
  private screenListeners = new Map<number, Set<ScreenListener>>();
  private clipboardListeners = new Map<number, Set<ClipboardListener>>();
  private lastScreens = new Map<number, ScreenEvent>();
  // caixa de entrada do Claude por terminal (só o celular recebe: claude_input.go)
  private pcInputListeners = new Map<number, Set<(v: PcInput) => void>>();
  // menu do agente na tela e resultado da escolha (só o celular recebe: agent_menu.go)
  private menuListeners = new Map<number, Set<(m: AgentMenu | null) => void>>();
  private menuPickListeners = new Map<number, Set<(r: MenuPickEvent) => void>>();
  // outra janela do Studio começou a ler ou a gravar (chat_api.go)
  private listeningListeners = new Set<(from: string) => void>();
  private snapshot: ConnectionSnapshot = {
    socket: "connecting",
    status: null,
    panes: null,
    lastError: null,
    settings: null,
    agents: {},
    shells: null,
    termWindows: [],
    host: null,
    restore: null,
    restoreFinishedAt: 0,
    resumeOffers: [],
    agentProcs: [],
    cpuHogs: [],
    procsAlert: null,
    cpuLimit: null,
    ramLimit: null,
  };
  private spawns = new Pending<SpawnedEvent>();
  private watchPaused = false;
  /** agente de cada terminal (pane_agents), juntado em cada lista */
  private paneAgentNames: Record<string, string> = {};
  /** terminais com shell de administrador (vem no pane_agents) */
  private adminPanes: number[] = [];
  private separations = new Pending<number>();
  private errorListeners = new Set<(msg: string) => void>();
  private termDragListeners = new Set<(e: TermDragEvent) => void>();
  private uiOpenListeners = new Set<(what: string) => void>();
  private startTabsListeners = new Set<(ev: StartTabsEvent) => void>();
  /** CPU e memória de cada terminal (pane_usage, a cada 15 s); fora do snapshot para não redesenhar o App inteiro */
  private paneUsageMap: Record<string, PaneUsage> = {};
  private paneUsageListeners = new Set<() => void>();

  /** CPU e memória do terminal (pane_usage.go); undefined = ainda sem leitura. */
  paneUsage(paneId: number): PaneUsage | undefined {
    return this.paneUsageMap[String(paneId)];
  }

  onPaneUsage(fn: () => void) {
    this.paneUsageListeners.add(fn);
    return () => {
      this.paneUsageListeners.delete(fn);
    };
  }

  /** O comando `restaurar abas` pede para pôr de volta abas salvas (restore_ctl.go). */
  onStartTabs(fn: (ev: StartTabsEvent) => void) {
    this.startTabsListeners.add(fn);
    return () => {
      this.startTabsListeners.delete(fn);
    };
  }

  /** A bandeja pede para abrir uma tela do Studio (ex.: o gerenciador de tarefas). */
  onUiOpen(fn: (what: string) => void) {
    this.uiOpenListeners.add(fn);
    return () => {
      this.uiOpenListeners.delete(fn);
    };
  }

  /** Arrasto de uma janela de terminal destacada (posicao ja em pixels do Studio). */
  onTermDrag(fn: (e: TermDragEvent) => void) {
    this.termDragListeners.add(fn);
    return () => {
      this.termDragListeners.delete(fn);
    };
  }

  /** Erros da ponte (para quem precisa reagir, ex. resize recusado). */
  onBridgeError(fn: (msg: string) => void) {
    this.errorListeners.add(fn);
    return () => {
      this.errorListeners.delete(fn);
    };
  }
  private reqSeq = 0;
  private openedAt = 0;
  private listeners = new Set<() => void>();

  constructor() {
    const p = readParams();
    this.token = p.token;
    this.apiHost = p.api;
    this.connect();
    this.watchTimer = window.setInterval(() => this.probe(), 20000);
    window.addEventListener("online", this.wake);
    document.addEventListener("visibilitychange", this.wake);
  }

  /** Voltou a rede ou o app: reconecta já (sem esperar o backoff) ou confere se o socket ainda responde. */
  private wake = () => {
    if (this.disposed) return;
    if (document.visibilityState === "hidden") {
      if (!this.hiddenAt) this.hiddenAt = Date.now();
      return;
    }
    const hiddenAt = this.hiddenAt;
    this.hiddenAt = 0;
    if (!this.ws) return this.reconnectNow();
    // Celular em segundo plano: o sistema congela a página e o socket morre
    // sem aviso (troca de rede, Wi-Fi dormindo). Sondar custaria 8,5 s com a
    // tela em "Conectando…"; se nada chegou enquanto a página estava oculta,
    // abre um socket novo já (os watches são reenviados no onopen).
    if (resumeNeedsReconnect({ hiddenAt, lastRx: this.lastRx, now: Date.now() })) this.dropSocket(this.ws);
    else this.probe();
  };

  /** Manda uma pergunta ao PC; se nada voltar em 8 s, derruba o socket e reconecta. */
  private probe() {
    const ws = this.ws;
    if (this.disposed || !ws || ws.readyState !== WebSocket.OPEN) return;
    if (this.probeAt === 0 || this.lastRx >= this.probeAt) {
      this.probeAt = Date.now();
      this.raw({ op: "list" });
    }
    window.setTimeout(() => {
      if (this.ws !== ws) return;
      if (socketIsStale({ probeAt: this.probeAt, lastRx: this.lastRx, now: Date.now(), graceMs: 8000 })) {
        reportDiag({ kind: "ws_mudo", start: this.probeAt, ms: Date.now() - this.probeAt });
        this.probeAt = 0;
        this.dropSocket(ws);
      }
    }, 8500);
  }

  /** Dá o socket por morto e reconecta já. */
  private dropSocket(ws: WebSocket) {
    if (this.ws !== ws) return;
    this.ws = null;
    ws.onclose = null;
    ws.onmessage = null;
    try {
      ws.close();
    } catch {
      /* já morto */
    }
    this.patch({ socket: "closed" });
    if (!this.disposed) this.reconnectNow();
  }

  private httpProto() {
    return window.location.protocol === "https:" ? "https:" : "http:";
  }

  private wsProto() {
    return window.location.protocol === "https:" ? "wss:" : "ws:";
  }

  // --- estado para o React (useSyncExternalStore) ---
  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  };
  getSnapshot = () => this.snapshot;
  private patch(p: Partial<ConnectionSnapshot>) {
    this.snapshot = { ...this.snapshot, ...p };
    this.listeners.forEach((fn) => fn());
  }

  private connect() {
    if (this.disposed) return;
    this.patch({ socket: "connecting" });
    const url = `${this.wsProto()}//${this.apiHost}/ws` + (this.token ? `?t=${encodeURIComponent(this.token)}` : "");
    const ws = new WebSocket(url);
    this.ws = ws;
    ws.onopen = () => {
      this.backoff = 500;
      this.openedAt = Date.now();
      reportDiag({ kind: "ws_abriu" });
      this.lastRx = Date.now();
      this.probeAt = 0;
      // o Go reenvia o estado atual dos agentes logo apos conectar
      this.patch({ socket: "open", agents: {} });
      this.raw({ op: "list" });
      void this.api<{ panes: number[] }>("/api/term/list")
        .then((r) => this.patch({ termWindows: r.panes ?? [] }))
        .catch(() => {});
      if (this.watched.length && !this.watchPaused) this.raw(this.watchMsg());
      for (const [pane_id, offset] of this.offsets) if (offset > 0) this.raw({ op: "scroll", pane_id, offset });
    };
    ws.onmessage = (m) => {
      const rxAt = typingMeter.on ? performance.now() : 0;
      // a primeira resposta depois da pergunta de 20 em 20 s: demorou?
      if (this.probeAt && this.lastRx < this.probeAt && Date.now() - this.probeAt >= 1000 && document.visibilityState === "visible")
        reportDiag({ kind: "ws_lento", start: this.probeAt, ms: Date.now() - this.probeAt });
      this.lastRx = Date.now();
      let ev: ServerEvent;
      try {
        ev = JSON.parse(m.data as string);
      } catch {
        return;
      }
      switch (ev.ev) {
        case "screen": {
          const s = ev;
          if (rxAt) typingMeter.screen(s.pane_id, (m.data as string).length, rxAt, s);
          this.lastScreens.set(s.pane_id, s);
          this.screenListeners.get(s.pane_id)?.forEach((fn) => fn(s));
          break;
        }
        case "agent_menu":
          this.menuListeners.get(ev.pane_id)?.forEach((fn) => fn(ev.menu ?? null));
          break;
        case "listening":
          this.listeningListeners.forEach((fn) => fn(ev.from));
          break;
        case "menu_pick":
          this.menuPickListeners.get(ev.pane_id)?.forEach((fn) => fn(ev));
          break;
        case "claude_input": {
          const v: PcInput = { kind: ev.kind, text: ev.text ?? "" };
          this.pcInputListeners.get(ev.pane_id)?.forEach((fn) => fn(v));
          break;
        }
        case "clipboard": {
          // Patch 0204: OSC 52 do programa; quem mostra o terminal copia.
          const fns = this.clipboardListeners.get(ev.pane_id);
          const first = fns?.values().next().value;
          if (first) first(ev.text);
          break;
        }
        case "list":
          this.patch({ panes: withAgentNames(ev.panes, this.paneAgentNames, this.adminPanes) });
          break;
        case "pane_agents":
          this.paneAgentNames = ev.agents ?? {};
          this.adminPanes = ev.admin ?? [];
          this.patch({ panes: withAgentNames(this.snapshot.panes, this.paneAgentNames, this.adminPanes) });
          break;
        case "status": {
          // ponte pronta: some qualquer aviso antigo de conexao/ponte
          const stale = ev.state === "up" && /ponte|Beth Studio|conect|indispon/i.test(this.snapshot.lastError ?? "");
          this.patch(stale ? { status: ev, lastError: null } : { status: ev });
          break;
        }
        case "agent":
          this.patch({ agents: applyAgent(this.snapshot.agents, ev) });
          break;
        case "shells":
          this.patch({ shells: ev.shells });
          break;
        case "pane_gone": {
          // Patch 0179: terminal fechado no host. Sai da lista na hora (a
          // folha dele vira "terminal encerrado" com Remover).
          const id = ev.pane_id;
          this.lastScreens.delete(id);
          this.patch({
            panes: this.snapshot.panes ? this.snapshot.panes.filter((p) => p.pane_id !== id) : null,
            agents: applyAgent(this.snapshot.agents, { ev: "agent", pane_id: id, waiting: false, reason: "gone" }),
          });
          break;
        }
        case "error": {
          const rid = requestIdFromError(ev.message);
          if (rid && this.spawns.reject(rid, new Error(ev.message))) break;
          const sep = /^separate:? (?:pane )?(\d+)/.exec(ev.message);
          if (sep && this.separations.reject(sep[1], new Error(ev.message))) break;
          if (/no such pane/i.test(ev.message)) break; // ponte antiga: terminal fechado
          this.errorListeners.forEach((fn) => fn(ev.message));
          // recusa de resize (pane em split no host): o terminal cai sozinho
          // para "Manter tamanho do terminal", sem faixa de erro
          if (/^resize: pane \d+ shares its Beth Studio tab/.test(ev.message)) break;
          this.patch({ lastError: ev.message });
          break;
        }
        case "separated":
          this.separations.resolve(String(ev.pane_id), ev.pane_id);
          break;
        case "spawned":
          if (ev.request_id) this.spawns.resolve(ev.request_id, ev);
          break;
        case "settings":
          this.patch({ settings: ev });
          break;
        case "term_windows":
          this.patch({ termWindows: ev.panes });
          break;
        case "host":
          this.patch({ host: ev });
          break;
        case "restore":
          this.patch({ restore: ev, restoreFinishedAt: ev.stage === "finished" ? Date.now() : 0 });
          break;
        case "agent_resume":
          this.patch({ resumeOffers: ev.offers ?? [] });
          break;
        case "agent_procs":
          this.patch({ agentProcs: ev.items ?? [] });
          break;
        case "cpu_hogs":
          this.patch({ cpuHogs: ev.items ?? [] });
          break;
        case "procs_alert":
          this.patch({ procsAlert: ev.alert ?? null });
          break;
        case "pane_usage":
          this.paneUsageMap = ev.panes ?? {};
          this.paneUsageListeners.forEach((fn) => fn());
          break;
        case "cpu_limit":
          this.patch({ cpuLimit: ev.limit });
          break;
        case "ram_limit":
          this.patch({ ramLimit: ev.limit });
          break;
        case "ui_open":
          if (ev.what === "reload") {
            window.location.reload();
            break;
          }
          this.uiOpenListeners.forEach((fn) => fn(ev.what));
          break;
        case "start_tabs":
          this.startTabsListeners.forEach((fn) => fn(ev));
          break;
        case "term_drag":
          this.termDragListeners.forEach((fn) => fn({ pane: ev.pane, x: ev.x, y: ev.y, end: ev.end, attach: ev.attach }));
          break;
      }
    };
    ws.onclose = (e) => {
      if (this.ws !== ws) return;
      reportDiag({ kind: "ws_caiu", code: e.code, ms: this.openedAt ? Date.now() - this.openedAt : 0 });
      this.openedAt = 0;
      this.ws = null;
      this.patch({ socket: "closed" });
      if (this.disposed) return;
      this.timer = window.setTimeout(() => this.connect(), this.backoff);
      this.backoff = Math.min(this.backoff * 2, 5000);
    };
  }

  dispose() {
    this.disposed = true;
    window.clearTimeout(this.timer);
    window.clearInterval(this.watchTimer);
    window.removeEventListener("online", this.wake);
    document.removeEventListener("visibilitychange", this.wake);
    const ws = this.ws;
    this.ws = null;
    ws?.close();
  }

  private raw(obj: unknown): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return false;
    this.ws.send(JSON.stringify(obj));
    return true;
  }

  /** fetch na API do backend (mesma origem; token no header se houver). */
  /** Envia bytes crus (imagem/arquivo colado) para a API. */
  async upload<T>(path: string, body: Blob, contentType: string, opts?: { signal?: AbortSignal; headers?: Record<string, string> }): Promise<T> {
    const headers: Record<string, string> = { "Content-Type": contentType, ...(opts?.headers ?? {}) };
    if (this.token) headers["X-BethStudio-Token"] = this.token;
    const r = await fetch(`${this.httpProto()}//${this.apiHost}${path}`, { method: "POST", headers, credentials: "include", body, signal: opts?.signal });
    const data = await r.json().catch(() => ({}));
    if (!r.ok) {
      // outros campos do corpo (ex. "kind", classificado pelo Go) vao junto,
      // para quem chamou decidir o que oferecer (tentar de novo, configurar…)
      throw Object.assign(new Error((data as { error?: string }).error || `HTTP ${r.status}`), data);
    }
    return data as T;
  }

  async api<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    const headers: Record<string, string> = {};
    if (this.token) headers["X-BethStudio-Token"] = this.token;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const r = await fetch(`${this.httpProto()}//${this.apiHost}${path}`, {
      method: body === undefined ? "GET" : "POST",
      headers,
      credentials: "include",
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
    const data = await r.json().catch(() => ({}));
    // status e corpo juntos: quem chama distingue, ex., o 409 de conflito do editor de arquivo
    if (!r.ok) throw Object.assign(new Error((data as { error?: string }).error || `HTTP ${r.status}`), { status: r.status, data });
    return data as T;
  }

  /** GET binario (ex. audio de exemplo): corpo e cabecalhos. */
  async getBlob(path: string, signal?: AbortSignal): Promise<{ blob: Blob; headers: Headers }> {
    const headers: Record<string, string> = {};
    if (this.token) headers["X-BethStudio-Token"] = this.token;
    const r = await fetch(`${this.httpProto()}//${this.apiHost}${path}`, { headers, credentials: "include", signal });
    if (!r.ok) {
      // erros amigaveis (ex. /api/local-file) vem como JSON {"error":"..."}
      const data = await r.json().catch(() => null as { error?: string } | null);
      throw new Error(data?.error || `HTTP ${r.status}`);
    }
    return { blob: await r.blob(), headers: r.headers };
  }

  /** POST JSON que devolve um arquivo (ex. o áudio da leitura). */
  async postBlob(path: string, body: unknown, signal?: AbortSignal): Promise<Blob> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    if (this.token) headers["X-BethStudio-Token"] = this.token;
    const r = await fetch(`${this.httpProto()}//${this.apiHost}${path}`, { method: "POST", headers, credentials: "include", body: JSON.stringify(body), signal });
    if (!r.ok) {
      const data = (await r.json().catch(() => ({}))) as { error?: string };
      throw Object.assign(new Error(data.error || `HTTP ${r.status}`), { status: r.status });
    }
    return r.blob();
  }

  /** POST JSON cuja resposta chega aos poucos (NDJSON): devolve o Response. */
  async postStream(path: string, body: unknown, signal?: AbortSignal): Promise<Response> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    if (this.token) headers["X-BethStudio-Token"] = this.token;
    const r = await fetch(`${this.httpProto()}//${this.apiHost}${path}`, { method: "POST", headers, credentials: "include", body: JSON.stringify(body), signal });
    if (!r.ok) {
      const data = await r.json().catch(() => ({}));
      throw new Error((data as { error?: string }).error || `HTTP ${r.status}`);
    }
    return r;
  }

  /** Aplica uma resposta de /api/settings/... ao estado. */
  setSettings(s: SettingsEvent) {
    this.patch({ settings: { ...s, ev: "settings" } });
  }

  reconnectNow() {
    window.clearTimeout(this.timer);
    this.backoff = 500;
    if (!this.ws) this.connect();
  }

  refreshList() {
    this.raw({ op: "list" });
  }

  clearError() {
    this.patch({ lastError: null });
  }

  /**
   * Substitui o conjunto de panes observados desta pagina. `background` (parte
   * de `ids`) são os que a página observa sem mostrar: a ponte os consulta um
   * por vez, devagar, e a tecla do terminal visível não espera por eles.
   */
  setWatched(ids: number[], background: number[] = []) {
    const next = [...new Set(ids)].sort((a, b) => a - b);
    const bg = [...new Set(background)].filter((id) => next.includes(id)).sort((a, b) => a - b);
    if (next.join(",") === this.watched.join(",") && bg.join(",") === this.watchedBg.join(",")) return;
    this.watched = next;
    this.watchedBg = bg;
    for (const id of [...this.lastScreens.keys()]) if (!next.includes(id)) this.lastScreens.delete(id);
    for (const id of [...this.offsets.keys()]) if (!next.includes(id)) this.offsets.delete(id);
    if (!this.watchPaused) this.raw(this.watchMsg());
  }

  private watchMsg() {
    return this.watchedBg.length
      ? { op: "watch", pane_ids: this.watched, background_ids: this.watchedBg }
      : { op: "watch", pane_ids: this.watched };
  }

  /**
   * Studio escondido (bandeja ou minimizado): para de pedir as telas ao host
   * sem esquecer o que observa nem a posição no histórico. A ponte deixa de
   * consultar esses terminais a cada 30 ms; ao voltar, pede tudo de novo.
   */
  setWatchPaused(paused: boolean) {
    if (paused === this.watchPaused) return;
    this.watchPaused = paused;
    this.raw(paused ? { op: "watch", pane_ids: [] } : this.watchMsg());
  }

  /** Pede uma fotografia nova ao bridge, sem escrever no terminal. */
  refreshScreen(paneId: number) {
    if (this.watched.includes(paneId) && !this.watchPaused) this.raw(this.watchMsg());
  }

  /** Texto SGR da ultima tela recebida (so' panes observados). */
  lastScreenText(paneId: number): string | undefined {
    return this.lastScreens.get(paneId)?.text;
  }

  /**
   * Observa o pane até a primeira tela chegar, para a aba saber a ferramenta
   * mesmo sem o terminal estar aberto. Devolve a função que cancela.
   */
  peekScreen(paneId: number, onText: (text: string) => void): () => void {
    const have = this.lastScreens.get(paneId)?.text;
    if (have) {
      onText(have);
      return () => {};
    }
    const stop = this.onScreen(paneId, (s) => {
      onText(s.text);
      stop();
    });
    // em segundo plano: espiar a tela não é mostrar o terminal (a hibernação de agentes
    // acorda o agente de um terminal mostrado; hibernate.go)
    const shown = this.watched.includes(paneId) && !this.watchedBg.includes(paneId);
    this.setWatched([...this.watched, paneId], shown ? this.watchedBg : [...this.watchedBg, paneId]);
    return () => {
      stop();
    };
  }

  onScreen(paneId: number, fn: ScreenListener) {
    let set = this.screenListeners.get(paneId);
    if (!set) {
      set = new Set();
      this.screenListeners.set(paneId, set);
    }
    set.add(fn);
    const last = this.lastScreens.get(paneId);
    if (last) fn(last);
    return () => {
      set.delete(fn);
    };
  }

  /** Caixa de entrada do Claude no PC (sugestão ou rascunho), para o celular. */
  onPcInput(paneId: number, fn: (v: PcInput) => void) {
    let set = this.pcInputListeners.get(paneId);
    if (!set) {
      set = new Set();
      this.pcInputListeners.set(paneId, set);
    }
    set.add(fn);
    // Sem guardar o último: o Go manda de novo cada vez que o celular volta a olhar o
    // terminal, e um estado antigo na tela poderia mandar Enter numa caixa que mudou.
    return () => {
      set.delete(fn);
    };
  }

  /** Menu de escolha do agente na tela do terminal (null = sem menu). Sem guardar o último, como onPcInput. */
  onAgentMenu(paneId: number, fn: (m: AgentMenu | null) => void) {
    return listen(this.menuListeners, paneId, fn);
  }

  onListening(fn: (from: string) => void) {
    this.listeningListeners.add(fn);
    return () => void this.listeningListeners.delete(fn);
  }

  /** Resultado de menuPick / menuScroll. */
  onMenuPick(paneId: number, fn: (r: MenuPickEvent) => void) {
    return listen(this.menuPickListeners, paneId, fn);
  }

  /** Escolhe a opção pelo rótulo: o PC leva o cursor até ela, confere na tela e manda Enter. */
  menuPick(paneId: number, label: string) {
    this.offsets.set(paneId, 0);
    return this.raw({ op: "menu_pick", pane_id: paneId, data: label });
  }

  /** Responde ao pedido de permissão `id`. O PC confere que é ele que está na tela (agent_permission.go). */
  menuAnswer(paneId: number, kind: "allow" | "deny" | "option", id: string, label = "") {
    this.offsets.set(paneId, 0);
    return this.raw({ op: "menu_pick", pane_id: paneId, kind, id, data: label });
  }

  /** Só leva o cursor até a opção, sem confirmar (a de escrever a própria resposta). */
  menuMove(paneId: number, label: string) {
    this.offsets.set(paneId, 0);
    return this.raw({ op: "menu_pick", pane_id: paneId, kind: "move", data: label });
  }

  /** O PC não respondeu a um toque: confere se o socket está vivo e reconecta se não estiver. */
  checkAlive() {
    this.probe();
  }

  /** Rola a lista do menu (mais opções abaixo ou acima). */
  menuScroll(paneId: number, down: boolean) {
    this.offsets.set(paneId, 0);
    return this.raw({ op: "menu_pick", pane_id: paneId, kind: down ? "more_down" : "more_up" });
  }

  /** Patch 0204: o programa do pane pediu para copiar (OSC 52). */
  onClipboard(paneId: number, fn: ClipboardListener) {
    let set = this.clipboardListeners.get(paneId);
    if (!set) {
      set = new Set();
      this.clipboardListeners.set(paneId, set);
    }
    set.add(fn);
    return () => {
      set.delete(fn);
    };
  }

  /** Patch 0204: clique/arraste/roda para um programa que pegou o mouse. */
  mouse(paneId: number, r: import("./termMouse").MouseReport) {
    return this.raw({ op: "mouse", pane_id: paneId, ...r });
  }

  /** Redimensiona o pane NO HOST (so' panes sozinhos na aba do host). */
  resize(paneId: number, cols: number, rows: number) {
    return this.raw({ op: "resize", pane_id: paneId, cols, rows });
  }

  /** Tira o pane do split no host (aba propria na mesma janela; patch 0182). */
  separate(paneId: number): Promise<number> {
    const p = this.separations.add(String(paneId), 15000);
    if (!this.raw({ op: "separate", pane_id: paneId })) this.separations.reject(String(paneId), new Error("sem conexão"));
    return p;
  }

  /** Encerra o processo do terminal (so' via lib/killFlow.ts, apos confirmar). */
  kill(paneId: number) {
    return this.raw({ op: "kill", pane_id: paneId });
  }

  requestShells() {
    return this.raw({ op: "shells" });
  }

  ensureShells(): Promise<ShellInfo[]> {
    if (this.snapshot.shells) return Promise.resolve(this.snapshot.shells);
    return new Promise((resolve, reject) => {
      const cleanup = () => {
        unsubscribe();
        clearTimeout(timer);
      };
      const unsubscribe = this.subscribe(() => {
        const shells = this.snapshot.shells;
        if (!shells) return;
        cleanup();
        resolve(shells);
      });
      const timer = setTimeout(() => {
        cleanup();
        reject(new Error("o host não enviou a lista de shells"));
      }, 5000);
      if (!this.requestShells()) {
        cleanup();
        reject(new Error("sem conexão com o host"));
      }
    });
  }

  /** Terminal de ferramenta no host (SSH salvo / porta serial): a ponte monta
   *  o comando `bethstudio-tool.exe --ssh|--serial <id>`; espera o `spawned`. */
  spawnTool(opts: { kind: "ssh" | "serial"; id: string; window_id?: number }): Promise<SpawnedEvent> {
    const request_id = `w${Date.now().toString(36)}${(this.reqSeq++).toString(36)}`;
    const p = this.spawns.add(request_id, SPAWN_TIMEOUT_MS);
    const req: Record<string, unknown> = { op: "spawn_tool", kind: opts.kind, id: opts.id, request_id };
    if (opts.window_id !== undefined) req.window_id = opts.window_id;
    if (!this.raw(req)) this.spawns.reject(request_id, new Error("sem conexão"));
    return p;
  }

  /** Cria um terminal no host (ponte patch 0176) e espera o `spawned`. */
  spawn(opts: { shell_id: string; window_id?: number; cwd?: string }): Promise<SpawnedEvent> {
    const request_id = `w${Date.now().toString(36)}${(this.reqSeq++).toString(36)}`;
    const p = this.spawns.add(request_id, SPAWN_TIMEOUT_MS);
    const req: Record<string, unknown> = { op: "spawn", shell_id: opts.shell_id, request_id };
    if (opts.window_id !== undefined) req.window_id = opts.window_id;
    if (opts.cwd) req.cwd = opts.cwd;
    if (!this.raw(req)) this.spawns.reject(request_id, new Error("sem conexão"));
    return p;
  }

  /** "Dispensar" o aviso de agente aguardando (so' na interface). */
  dismissAgent(pane: number) {
    this.raw({ op: "dismiss_agent", pane_id: pane });
    this.patch({ agents: applyAgent(this.snapshot.agents, { ev: "agent", pane_id: pane, waiting: false, reason: "dismissed" }) });
  }

  /** Mostra `offset` linhas acima da tela viva (0 = ao vivo). */
  scroll(paneId: number, offset: number) {
    const o = Math.max(0, Math.min(1_000_000, Math.round(offset)));
    this.offsets.set(paneId, o);
    return this.raw({ op: "scroll", pane_id: paneId, offset: o });
  }

  /** Última tecla de verdade mandada a cada pane por esta janela (ms). */
  private typed = new Map<number, number>();
  lastTypedAt(paneId: number): number {
    return this.typed.get(paneId) ?? 0;
  }

  isWatchPaused(): boolean {
    return this.watchPaused;
  }

  /** Bytes crus para o pane (teclado). A ponte volta a rolagem para o fim. */
  send(paneId: number, data: string) {
    if (!data) return false;
    if (isUserTyping(data)) this.typed.set(paneId, Date.now());
    this.offsets.set(paneId, 0);
    const ok = this.raw({ op: "send", pane_id: paneId, data });
    if (ok) {
      noteTyping();
      typingMeter.sent(paneId);
    }
    return ok;
  }

  /** Texto colado (o host aplica bracketed paste se o programa pediu). */
  paste(paneId: number, data: string) {
    if (!data) return false;
    this.typed.set(paneId, Date.now());
    this.offsets.set(paneId, 0);
    return this.raw({ op: "paste", pane_id: paneId, data });
  }
}

function listen<T>(map: Map<number, Set<(v: T) => void>>, paneId: number, fn: (v: T) => void) {
  let set = map.get(paneId);
  if (!set) {
    set = new Set();
    map.set(paneId, set);
  }
  set.add(fn);
  return () => {
    set.delete(fn);
  };
}

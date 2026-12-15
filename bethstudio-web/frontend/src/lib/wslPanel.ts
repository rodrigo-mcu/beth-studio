/**
 * Painel do WSL (Configurações → WSL2, wsl_panel.go): tipos e textos.
 * Sem React, para os testes.
 */

export type WslState = "desligado" | "iniciando" | "ligado" | "travado";
export type WslAction = "start" | "terminate" | "shutdown" | "restart";

export interface WslTerm {
  pane: number;
  distro: string;
  title?: string;
}

export interface WslDistro {
  name: string;
  default?: boolean;
  state: WslState;
  error?: string;
  uptime_sec?: number;
  mem_total?: number;
  mem_avail?: number;
  swap_total?: number;
  swap_free?: number;
  mounts?: { path: string; fs: string; source: string }[];
  zfs?: boolean;
  pools?: { name: string; health: string }[];
  limiter?: {
    installed: boolean;
    active: string;
    enabled: string;
    python_mb?: number;
    general_mb?: number;
    kills?: string[];
  };
  risk?: {
    signals: { kind: "vmbus" | "enobufs" | "oom"; label: string; count: number }[];
    examples?: string[];
    source?: string;
  };
  terminals: WslTerm[];
  init_command?: string;
  init_enabled?: boolean;
}

export interface WslPanelView {
  supported: boolean;
  distros: WslDistro[];
  wsl_terminals: number;
  busy?: { action: WslAction; distro?: string; phase: string; started: string };
  last?: { action: WslAction; distro?: string; ok: boolean; message: string; at: string };
  config_path?: string;
}

export const STATE_LABEL: Record<WslState, string> = {
  desligado: "Desligado",
  iniciando: "Iniciando…",
  ligado: "Ligado",
  travado: "Travado",
};

/** Cor do ponto de estado (classes do tema). */
export const STATE_TONE: Record<WslState, string> = {
  desligado: "bg-text-3",
  iniciando: "bg-status-warn",
  ligado: "bg-status-ok",
  travado: "bg-status-err",
};

const ACTION_TITLE: Record<WslAction, string> = {
  start: "Iniciar",
  terminate: "Parar a distro",
  shutdown: "Desligar o WSL",
  restart: "Reiniciar o WSL",
};

export function actionTitle(a: WslAction): string {
  return ACTION_TITLE[a];
}

export function gib(bytes?: number): string {
  if (!bytes) return "0";
  return (bytes / 2 ** 30).toFixed(1).replace(".", ",");
}

/** "3 h 12 min", "4 min", "40 s", "2 d 5 h". */
export function uptimeText(sec?: number): string {
  if (!sec || sec < 0) return "";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} d ${h} h`;
  if (h > 0) return `${h} h ${m} min`;
  if (m > 0) return `${m} min`;
  return `${Math.floor(sec)} s`;
}

/** "Usada 8,0 de 20,0 GB (12,0 GB livres)". */
export function memText(d: WslDistro): string {
  if (!d.mem_total) return "";
  const used = d.mem_total - (d.mem_avail ?? 0);
  return `Usada ${gib(used)} de ${gib(d.mem_total)} GB (${gib(d.mem_avail)} GB livres)`;
}

export function swapText(d: WslDistro): string {
  if (!d.swap_total) return "sem swap";
  const used = d.swap_total - (d.swap_free ?? 0);
  return `${gib(used)} de ${gib(d.swap_total)} GB em uso`;
}

/** Os terminais WSL que a ação fecha: parar fecha só os da distro; desligar e reiniciar, todos. */
export function closingTerms(v: WslPanelView, action: WslAction, distro: string): WslTerm[] {
  if (action === "start") return [];
  const all = v.distros.flatMap((d) => d.terminals);
  return action === "terminate" ? all.filter((t) => t.distro.toLowerCase() === distro.toLowerCase()) : all;
}

/** As ações que fazem sentido em cada estado. */
export function actionsFor(state: WslState): WslAction[] {
  switch (state) {
    case "desligado":
      return ["start"];
    case "iniciando":
      return [];
    case "ligado":
      return ["restart", "terminate", "shutdown"];
    case "travado":
      return ["restart", "shutdown", "terminate"];
  }
}

/** O texto da confirmação. reopen: o que acontece com os terminais se a caixa "reabrir" estiver marcada. */
export function confirmText(action: WslAction, distro: string, n: number, initCmd?: string): string {
  const uac = initCmd ? ` Depois o Studio roda "${initCmd}" num terminal; o Windows pode pedir permissão de administrador (UAC) para montar os discos.` : "";
  const terms = n === 0 ? "Nenhum terminal WSL do Studio está aberto." : n === 1 ? "1 terminal WSL vai fechar." : `${n} terminais WSL vão fechar.`;
  const work = n > 0 ? " O que estiver rodando neles (agentes, builds, testes) é interrompido." : "";
  switch (action) {
    case "start":
      return `Liga ${distro}.${uac}`;
    case "terminate":
      return `Para a distro ${distro} (wsl --terminate). ${terms}${work}`;
    case "shutdown":
      return `Desliga o WSL inteiro (wsl --shutdown), com todas as distros. ${terms}${work}`;
    case "restart":
      return `Desliga o WSL inteiro e liga ${distro} de novo. ${terms}${work}${uac}`;
  }
}

/** O rótulo da caixa "reabrir" (depende de a ação religar o WSL ou não). */
export function reopenLabel(action: WslAction, n: number): string {
  const what = n === 1 ? "o terminal" : `os ${n} terminais`;
  return action === "restart"
    ? `Reabrir ${what} depois de religar (mesmas pastas, nomes e sessões dos agentes)`
    : `Guardar ${what} para reabrir depois (a faixa da restauração pergunta)`;
}

/** Resumo dos discos: "/mnt/kingston (ext4) · ZFS raiz ONLINE". */
export function disksText(d: WslDistro): string {
  const parts = (d.mounts ?? []).map((m) => `${m.path} (${m.fs})`);
  for (const p of d.pools ?? []) parts.push(`ZFS ${p.name} ${p.health}`);
  if (parts.length > 0) return parts.join(" · ");
  if (d.zfs) return "Nenhum disco montado em /mnt e nenhum pool ZFS importado.";
  return "Nenhum disco montado em /mnt.";
}

/** Os discos parecem faltar: nada montado e há comando de início (que monta). */
export function disksMissing(d: WslDistro): boolean {
  return d.state === "ligado" && !!d.init_enabled && (d.mounts ?? []).length === 0 && (d.pools ?? []).length === 0;
}

export function limiterText(d: WslDistro): string {
  const l = d.limiter;
  if (!l?.installed) return "";
  const st = l.active === "active" ? "rodando" : l.active ? `parado (${l.active})` : "estado desconhecido";
  const lim = l.python_mb || l.general_mb ? ` · python até ${mbText(l.python_mb)}, outros até ${mbText(l.general_mb)}` : "";
  return `${st}${lim}`;
}

function mbText(mb?: number): string {
  if (!mb) return "?";
  return mb >= 1024 && mb % 1024 === 0 ? `${mb / 1024} GB` : `${mb} MB`;
}

/** "Risco de travar: memória fragmentada ×12 · OOM killer ×2" (vazio sem sinais). */
export function riskText(d: WslDistro): string {
  const sig = d.risk?.signals ?? [];
  if (sig.length === 0) return "";
  return sig.map((x) => `${x.label} ×${x.count}`).join(" · ");
}

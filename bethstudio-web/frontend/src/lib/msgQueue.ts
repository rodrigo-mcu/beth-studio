// "Fila de mensagens ao agente" (msg_queue.go): tipos e funções puras da janela,
// testadas em tests/msgQueue.test.ts. Opcional, desligada por padrão.

import { freshHook, screenLooksWorking, titleLooksWaiting, type HookPhase } from "./agents.ts";
import { agentHookFor } from "./agentPhase.ts";
import type { PaneInfo } from "./types.ts";

export type QueuePhase = "running" | "ready" | "waiting" | "unknown";

export interface QueueItem {
  id: string;
  text: string;
  at: number;
}

export interface QueuePaneView {
  key: string;
  phase: string;
  paused: boolean;
  items: QueueItem[];
  /** a última que o Studio mandou ao agente; ausente = nenhuma, ou exe antigo */
  sent?: { id: string; at: number };
}

export interface QueueView {
  enabled: boolean;
  views: Record<string, QueuePaneView>;
}

export interface QueueReport {
  pane: number;
  phase: QueuePhase;
  tool: string;
  kind: string;
  distro: string;
  cwd: string;
}

// Pedido de permissão/aprovação no fim da tela (Claude, Codex, Grok, Cursor).
const PROMPT_TAIL =
  /(?:do you want to (?:proceed|make|create|run|allow|edit|apply)|would you like to (?:run|proceed|apply|make)|\(y\/n\)|\[y\/n\]|\ballow (?:this|once|always)\b|\bapprove\b|\bpermission (?:to|required|request)\b|\b1\.\s*yes\b|press enter to (?:confirm|continue|select)|esc to cancel|yes, and don't ask again)/i;

/** A tela termina num pedido de permissão ou escolha que o agente espera. */
export function screenLooksLikePrompt(screen: string | undefined): boolean {
  if (!screen) return false;
  const tail = screen.length > 1600 ? screen.slice(-1600) : screen;
  return PROMPT_TAIL.test(tail);
}

// Spinner de trabalho no título. O ✳ parado do Claude (e o *) não conta: é o título
// de quando ele espera por você.
const SPINNER_TITLE = /^[⠀-⣿◐-◓✢✶✻✽⏺●○·]+/u;
const CURSOR_TITLE = /(?:⏳\s*Working|⌨️\s*Running|🧭\s*Planning|📋\s*Queued|\bWorking…|\bWorking\.\.\.)/i;

/**
 * Fase para a fila: só "ready" libera o envio. Pedido de permissão ("waiting") e o que não dá
 * para classificar ("unknown") bloqueiam. Claude avisa a espera por hook; os outros agentes só
 * são "ready" com a tela à vista e sem pedido nela.
 */
export function queuePhase(opts: { agentName?: string; title?: string; screen?: string; waiting?: boolean; hook?: HookPhase }): QueuePhase {
  const title = opts.title ?? "";
  if (opts.waiting || titleLooksWaiting(title)) return "waiting";
  if (screenLooksLikePrompt(opts.screen)) return "waiting";
  // Gancho recente: espera e trabalho bloqueiam o envio mesmo com a tela quieta.
  // "Pronto" do gancho não libera sozinho: sem a tela à vista, Codex e Grok
  // continuam desconhecidos, para a fila não digitar num pedido que não vemos.
  const hook = freshHook(opts.hook);
  if (hook === "waiting" || hook === "running") return hook;
  const spinner = SPINNER_TITLE.test(title.trimStart()) || CURSOR_TITLE.test(title);
  if (opts.screen) {
    if (screenLooksWorking(opts.screen) || spinner) return "running";
    return "ready";
  }
  if (spinner) return "running";
  return (opts.agentName ?? "").toLowerCase() === "claude" ? "ready" : "unknown";
}

/** Os terminais com agente e a fase de cada um, para /api/msgqueue/report. */
export function queueReports(
  panes: PaneInfo[],
  waiting: (pane: number) => boolean,
  screen: (pane: number) => string | undefined,
): QueueReport[] {
  const out: QueueReport[] = [];
  for (const p of panes) {
    const name = (p.agent_name ?? p.tool ?? "").toLowerCase();
    if (!name && !p.agent) continue;
    out.push({
      pane: p.pane_id,
      phase: queuePhase({ agentName: name, title: p.title, screen: screen(p.pane_id), waiting: waiting(p.pane_id), hook: agentHookFor(p.pane_id) }),
      tool: name,
      kind: p.kind ?? "",
      distro: p.wsl_distro ?? p.distro ?? "",
      cwd: p.cwd ?? "",
    });
  }
  return out.sort((a, b) => a.pane - b.pane);
}

/** Alt+Enter leva o foco do terminal para a caixa da fila (e de volta). */
export function isQueueShortcut(ev: { key: string; altKey: boolean; ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }): boolean {
  return ev.key === "Enter" && ev.altKey && !ev.ctrlKey && !ev.metaKey && !ev.shiftKey;
}

/** Texto a enfileirar: tira espaços das pontas; vazio = nada. */
export function queueText(raw: string): string {
  return raw.replace(/\s+$/u, "").replace(/^\s*\n/u, "");
}

export function phaseLabel(phase: string): string {
  switch (phase) {
    case "running":
      return "ocupado";
    case "ready":
      return "pronto";
    case "waiting":
      return "aguardando você";
  }
  return "estado desconhecido";
}

/** Resumo de uma linha da faixa recolhida. */
export function queueSummary(v: QueuePaneView | undefined): string {
  const n = v?.items.length ?? 0;
  if (!v || n === 0) return "Fila de mensagens vazia";
  const base = n === 1 ? "1 mensagem na fila" : `${n} mensagens na fila`;
  return v.paused ? `${base} (pausada)` : base;
}

/** Primeira linha, curta, para a lista. */
export function itemPreview(text: string, max = 90): string {
  const first = text.split(/\r?\n/u)[0].trim();
  const more = text.includes("\n") ? " …" : "";
  return first.length > max ? first.slice(0, max - 1) + "…" + more : first + more;
}

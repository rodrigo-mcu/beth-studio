// "Hibernar agentes parados" (hibernate.go): tipos e funções puras da janela,
// testadas em tests/hibernate.test.ts. Opcional, desligado por padrão.

import { screenLooksWorking } from "./agents.ts";
import { queuePhase, screenLooksLikePrompt } from "./msgQueue.ts";
import { stripAnsi } from "./search.ts";
import type { PaneInfo } from "./types.ts";

export interface HibernateSettings {
  on?: boolean;
  minutes?: number;
  no_claude?: boolean;
}

export type HibState = "saindo" | "hibernado" | "voltando" | "nao_hibernou" | "nao_voltou";

export interface HibPaneView {
  state: HibState;
  /** unix ms da última mudança */
  since: number;
  note?: string;
}

/** Diagnóstico (hibernate_diag.go): só números, motivos e nomes de processo. */
export interface HibDiag {
  terminals: number;
  agents: number;
  /** passam nas condições baratas agora */
  ok: number;
  /** contando o tempo parado */
  counting: number;
  oldest_min: number;
  in_hibernation: number;
  /** -1 = nunca */
  report_age_s: number;
  proc_age_s: number;
  /** telas que o Studio leu sozinho (terminais fora dos observados) */
  screen_reads?: number;
  /** filhos ativos que seguraram, por nome de processo */
  kids?: Record<string, number>;
  /** motivos da conferência da conversa gravada */
  deep?: Record<string, number>;
}

export interface HibView {
  settings: HibernateSettings;
  panes: Record<string, HibPaneView>;
  never: number[];
  count: number;
  /** com a opção ligada: terminais por motivo de não hibernar */
  blocks?: Record<string, number>;
  diag?: HibDiag;
}

export interface HibBlockLine {
  reason: string;
  n: number;
  detail?: string;
}

const byCount = (m: Record<string, number>) =>
  Object.entries(m).sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));

/** As linhas de "Por que não hibernou" em Configurações (vazio com a opção desligada). */
export function hibBlockLines(v: HibView): HibBlockLine[] {
  if (!v.settings.on) return [];
  const out: HibBlockLine[] = [];
  for (const [reason, n] of byCount(v.blocks ?? {})) {
    const kids = reason === "filhos ativos" ? byCount(v.diag?.kids ?? {}) : [];
    out.push(kids.length ? { reason, n, detail: kids.map(([k, c]) => `${k} ${c}`).join(" · ") } : { reason, n });
  }
  for (const [reason, n] of byCount(v.diag?.deep ?? {})) out.push({ reason, n, detail: "na conferência da conversa gravada" });
  return out;
}

export interface HibReport {
  pane: number;
  phase: string;
  /** a tela confirma: prompt vazio, sem pedido e sem tarefa em segundo plano */
  idle: boolean;
  /**
   * a janela tinha a tela do terminal (só os observados, MAX_WATCH). Sem ela, o Studio
   * lê a tela sozinho, aos poucos (hibernate_screen.go), com o mesmo critério.
   */
  screen: boolean;
}

export const HIB_EMPTY: HibView = { settings: {}, panes: {}, never: [], count: 0 };

// Linha da caixa de entrada do Claude Code: "> texto" (ou "❯"), às vezes dentro de "│ … │".
const PROMPT_LINE = /^\s*[│|]?\s*[>❯]\s?(.*?)\s*[│|]?\s*$/u;
// Borda da caixa (───, ╭───╮, ╰───╯).
const BORDER_LINE = /^\s*[╭╰┌└]?[─━═]{6,}[╮╯┐┘]?\s*$/u;
// A sugestão que o Claude mostra na caixa vazia.
const PLACEHOLDER = /^Try "[^"]*"\s*$/u;
// Rodapé falando de algo em andamento: tarefa/shell/agente em segundo plano, turno rodando.
const BUSY_FOOTER =
  /(?:background|\b\d+\s+(?:bash\s+)?(?:shells?|tasks?|agents?|subagents?)\b|esc to interrupt|\brunning\b|in progress|\bqueued\b)/i;

/**
 * O texto digitado na caixa de entrada do Claude (null = não achou a caixa: dúvida).
 * Só vale a linha "> …" logo abaixo de uma borda, perto do fim da tela; texto citado na
 * conversa ("> algo") não tem a borda em cima.
 */
export function claudeInputText(screen: string | undefined): { text: string; footer: string } | null {
  if (!screen) return null;
  const lines = screen.replace(/\s+$/u, "").split(/\r?\n/u);
  const from = Math.max(0, lines.length - 24);
  for (let i = lines.length - 1; i > from; i--) {
    const m = PROMPT_LINE.exec(lines[i]);
    if (!m || !BORDER_LINE.test(lines[i - 1])) continue;
    // linhas seguintes até a borda de baixo: continuação do texto digitado
    let text = m[1].trim();
    let j = i + 1;
    for (; j < lines.length && !BORDER_LINE.test(lines[j]); j++) {
      const cont = lines[j].replace(/^\s*[│|]?/u, "").replace(/[│|]?\s*$/u, "").trim();
      if (cont) text += "\n" + cont;
    }
    if (j >= lines.length) return null; // sem a borda de baixo: não é a caixa
    return { text, footer: lines.slice(j + 1).join("\n") };
  }
  return null;
}

/**
 * O texto puro da tela: a ponte manda escapes SGR (cores no começo das linhas), que
 * impediriam achar a borda da caixa. O Go usa o mesmo corte (content.go, plainText).
 */
export function hibScreenPlain(raw: string | undefined): string | undefined {
  return raw ? stripAnsi(raw).replace(/\n+$/u, "") : raw;
}

/** A tela confirma que o Claude está parado, sem nada digitado nem nada em andamento. */
export function hibScreenIdle(screen: string | undefined): boolean {
  if (!screen) return false;
  if (screenLooksLikePrompt(screen) || screenLooksWorking(screen)) return false;
  const box = claudeInputText(screen);
  if (!box) return false;
  if (box.text !== "" && !PLACEHOLDER.test(box.text)) return false;
  return !BUSY_FOOTER.test(box.footer);
}

/**
 * Os terminais com Claude e a fase de cada um, para /api/hibernate/report. O aviso
 * "aguardando você" não entra aqui: o sino de fim de turno também o liga. O pedido de
 * permissão aparece na tela (a caixa de entrada some) e o Studio confere o texto do aviso.
 */
export function hibReports(panes: PaneInfo[], screen: (pane: number) => string | undefined): HibReport[] {
  const out: HibReport[] = [];
  for (const p of panes) {
    const name = (p.agent_name ?? "").toLowerCase();
    if (name !== "claude") continue;
    const s = hibScreenPlain(screen(p.pane_id));
    const phase = queuePhase({ agentName: name, title: p.title, screen: s });
    out.push({ pane: p.pane_id, phase, idle: phase === "ready" && hibScreenIdle(s), screen: !!s });
  }
  return out.sort((a, b) => a.pane - b.pane);
}

const minutesAgo = (since: number, now: number) => Math.max(0, Math.round((now - since) / 60000));

/** O texto da faixa do terminal (null = nada a mostrar). */
export function hibStripText(v: HibPaneView | undefined, now = Date.now()): string | null {
  if (!v) return null;
  switch (v.state) {
    case "saindo":
      return "Hibernando: o Claude está saindo…";
    case "hibernado": {
      const m = minutesAgo(v.since, now);
      return m < 1 ? "Hibernado — volta ao abrir" : `Hibernado há ${m} min — volta ao abrir`;
    }
    case "voltando":
      return "Voltando o Claude… espere ele ficar pronto para digitar.";
    case "nao_hibernou":
      return `Não hibernou: ${v.note || "o Claude não saiu"}.`;
    case "nao_voltou":
      return `O Claude não voltou: ${v.note || "a retomada falhou"}`;
  }
  return null;
}

export function hibIsFailure(v: HibPaneView | undefined): boolean {
  return v?.state === "nao_hibernou" || v?.state === "nao_voltou";
}

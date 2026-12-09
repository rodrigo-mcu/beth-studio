// "Continuar quando o limite renova" (opt-in, desligado por padrão): quando um
// agente (Claude Code ou Codex) parou por limite de cota, espera a hora em que
// a cota volta e digita uma mensagem de continuar naquele terminal. Não troca
// de conta nem contorna limite. Funções puras, testadas em
// tests/quotaResume.test.ts; o gancho fica em quotaResumeHook.ts.
// Design: docs/superpowers/specs/2026-12-09-continuar-apos-limite-design.md

import { queuePhase } from "./msgQueue.ts";
import { detectQuotaStop, type QuotaStop } from "./quotaStop.ts";
import type { LimitEntry } from "./usageLimits.ts";

// --- preferências ------------------------------------------------------------

export interface ResumePrefs {
  on: boolean;
  /** Texto colado no terminal (depois vem Enter). */
  text: string;
  /** Minutos depois da renovação. */
  marginMin: number;
}

export const RESUME_KEY = "bethstudio-web.quota-resume";
export const RESUME_DEFAULT_TEXT = "continue";
const MAX_TEXT = 200;
const MAX_MARGIN = 30;

export function loadResumePrefs(raw: string | null): ResumePrefs {
  let v: Record<string, unknown> = {};
  try {
    const p = JSON.parse(raw ?? "{}");
    if (p && typeof p === "object") v = p;
  } catch {
    /* padrão */
  }
  const text = typeof v.text === "string" ? v.text.replace(/[\r\n\t]+/g, " ").trim().slice(0, MAX_TEXT) : "";
  const m = Number(v.marginMin);
  return {
    on: !!v.on,
    text: text || RESUME_DEFAULT_TEXT,
    marginMin: Number.isFinite(m) ? Math.max(0, Math.min(MAX_MARGIN, Math.round(m))) : 2,
  };
}

// --- hora de volta -----------------------------------------------------------

const MIN = 60_000;
const MAX_AHEAD = 8 * 24 * 60 * MIN;

const UNIT_MS: Record<string, number> = { d: 86_400_000, h: 3_600_000, m: MIN, s: 1000 };
const REL_UNIT = String.raw`(d(?:ays?)?|h(?:(?:ou)?rs?)?|m(?:in(?:ute)?s?)?|s(?:ec(?:ond)?s?)?)\b`;
const REL_PART = new RegExp(String.raw`(\d+)\s*` + REL_UNIT, "gi");
const REL_ALL = new RegExp(String.raw`^(?:in\s+)?(?:\d+\s*` + REL_UNIT + String.raw`\s*,?\s*(?:and\s+)?)+$`, "i");
const MONTHS = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"];

interface Wall {
  y: number;
  mo: number; // 0-11
  d: number;
  h: number;
  mi: number;
}

const fmtCache = new Map<string, Intl.DateTimeFormat>();
function fmt(tz: string): Intl.DateTimeFormat {
  let f = fmtCache.get(tz);
  if (!f) {
    f = new Intl.DateTimeFormat("en-US", {
      timeZone: tz,
      hourCycle: "h23",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    });
    fmtCache.set(tz, f);
  }
  return f;
}

function wallOf(t: number, tz: string): Wall & { s: number } {
  const parts: Record<string, number> = {};
  for (const p of fmt(tz).formatToParts(t)) if (p.type !== "literal") parts[p.type] = Number(p.value);
  return { y: parts.year, mo: parts.month - 1, d: parts.day, h: parts.hour % 24, mi: parts.minute, s: parts.second };
}

/** Instante (ms) em que o relógio de `tz` mostra `w`. */
function zoned(w: Wall, tz: string): number {
  const guess = Date.UTC(w.y, w.mo, w.d, w.h, w.mi);
  const off = (t: number) => {
    const x = wallOf(t, tz);
    return Date.UTC(x.y, x.mo, x.d, x.h, x.mi, x.s) - Math.floor(t / 1000) * 1000;
  };
  const o1 = off(guess);
  const t = guess - o1;
  const o2 = off(t);
  return o2 === o1 ? t : guess - o2;
}

function localTZ(): string {
  try {
    return new Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/**
 * "3pm (America/Sao_Paulo)", "15:00", "Dec 12, 9am", "3:05 PM",
 * "2 hours 13 minutes" → instante em ms. Hora desconhecida ou absurda = null.
 */
export function parseResetAt(when: string | undefined, now: number): number | null {
  let s = (when ?? "").replace(/…$/, "").trim();
  if (!s) return null;
  let tz = localTZ();
  const tzm = /\(\s*([A-Za-z_]+(?:\/[A-Za-z_+-]+)*)\s*\)/.exec(s);
  if (tzm) {
    tz = tzm[1];
    try {
      fmt(tz);
    } catch {
      return null;
    }
    s = (s.slice(0, tzm.index) + s.slice(tzm.index + tzm[0].length)).trim();
  }
  s = s.replace(/^at\s+/i, "").replace(/[.,;]\s*$/, "").trim();

  if (REL_ALL.test(s)) {
    let ms = 0;
    for (const m of s.matchAll(REL_PART)) ms += Number(m[1]) * UNIT_MS[m[2][0].toLowerCase()];
    return ms > 0 && ms <= MAX_AHEAD ? now + ms : null;
  }

  let h: number;
  let mi = 0;
  const ampm = /\b(\d{1,2})(?::(\d{2}))?\s*([ap])\.?\s*m\.?(?![a-z])/i.exec(s);
  const h24 = /\b(\d{1,2}):(\d{2})\b/.exec(s);
  if (ampm) {
    h = Number(ampm[1]);
    mi = ampm[2] ? Number(ampm[2]) : 0;
    if (h < 1 || h > 12) return null;
    h = (h % 12) + (ampm[3].toLowerCase() === "p" ? 12 : 0);
  } else if (h24) {
    h = Number(h24[1]);
    mi = Number(h24[2]);
  } else return null;
  if (h > 23 || mi > 59) return null;

  const today = wallOf(now, tz);
  const dm = /\b(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+(\d{1,2})\b/i.exec(s);
  let t: number;
  if (dm) {
    const mo = MONTHS.indexOf(dm[1].toLowerCase());
    const d = Number(dm[2]);
    if (d < 1 || d > 31) return null;
    t = zoned({ y: today.y, mo, d, h, mi }, tz);
    if (t < now - 86_400_000) t = zoned({ y: today.y + 1, mo, d, h, mi }, tz);
  } else {
    t = zoned({ y: today.y, mo: today.mo, d: today.d, h, mi }, tz);
    if (t <= now) t = zoned({ y: today.y, mo: today.mo, d: today.d + 1, h, mi }, tz);
  }
  if (!Number.isFinite(t) || t < now - 10 * MIN || t > now + MAX_AHEAD) return null;
  return t;
}

/** Provedor do medidor de limites para o agente do terminal. */
export function resumeProvider(agent: string): "claude" | "codex" | null {
  const a = agent.toLowerCase();
  return a === "claude" || a === "codex" ? a : null;
}

/**
 * Hora de renovação pela conta (medidor de limites): só com uma única conta do
 * provedor; vale a janela cheia (≥95%) que renova mais tarde. Em ms, ou null.
 */
export function accountResetAt(entries: LimitEntry[], provider: "claude" | "codex", nowSec: number): number | null {
  const mine = entries.filter((e) => e.provider === provider);
  if (mine.length !== 1) return null;
  let best = 0;
  for (const w of [mine[0].five_hour, mine[0].week]) {
    if (!w || w.expired || w.used_pct < 95 || w.resets_at <= nowSec) continue;
    best = Math.max(best, w.resets_at);
  }
  return best ? best * 1000 : null;
}

// --- tela e teclado ----------------------------------------------------------

/** Dados mandados ao terminal que são teclas de verdade (foco e mouse não contam). */
export function isUserTyping(data: string): boolean {
  const rest = data
    .replace(/\x1b\[[IO]/g, "")
    .replace(/\x1b\[<\d+;\d+;\d+[Mm]/g, "")
    .replace(/\x1b\[M[\s\S]{3}/g, "");
  return rest.length > 0;
}

/** Caracteres visíveis de uma linha SGR, com a marca de esmaecido (SGR 2 / 90). */
function visibleChars(raw: string): { ch: string; dim: boolean }[] {
  const out: { ch: string; dim: boolean }[] = [];
  let faint = false;
  let gray = false;
  const re = /\x1b\[([\d;:]*)m|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[\d;?]*[A-Za-z]|([\s\S])/gu;
  for (const m of raw.matchAll(re)) {
    if (m[2] !== undefined) {
      if (m[2] !== "\r") out.push({ ch: m[2], dim: faint || gray });
      continue;
    }
    if (m[1] === undefined) continue;
    const ps = m[1] === "" ? [0] : m[1].split(/[;:]/).map(Number);
    for (let i = 0; i < ps.length; i++) {
      const p = ps[i];
      if (p === 0) faint = gray = false;
      else if (p === 2) faint = true;
      else if (p === 22) faint = false;
      else if (p === 90) gray = true;
      else if (p === 39 || (p >= 30 && p <= 37) || (p >= 91 && p <= 97)) gray = false;
      else if (p === 38) {
        // 38;5;N (cinzas 240-246 contam como esmaecido) ou 38;2;r;g;b
        if (ps[i + 1] === 5) {
          gray = ps[i + 2] >= 240 && ps[i + 2] <= 246;
          i += 2;
        } else if (ps[i + 1] === 2) {
          gray = false;
          i += 4;
        }
      }
    }
  }
  return out;
}

const INPUT_LINE = /^\s*[│┃|]?\s*[>›❯]\s?/u;

/** Texto digitado na caixa de entrada do agente (sugestão esmaecida não conta). */
export function inputBoxText(screen: string | undefined): string {
  if (!screen) return "";
  const lines = screen.split("\n").filter((l) => l.trim() !== "").slice(-12);
  for (let i = lines.length - 1; i >= 0; i--) {
    const chars = visibleChars(lines[i]);
    const plain = chars.map((c) => c.ch).join("");
    const m = INPUT_LINE.exec(plain);
    if (!m) continue;
    // índice em code units → índice em caracteres
    const start = [...plain.slice(0, m[0].length)].length;
    const typed = chars
      .slice(start)
      .filter((c) => !c.dim)
      .map((c) => c.ch)
      .join("");
    return typed.replace(/\s*[│┃|]\s*$/u, "").trim();
  }
  return "";
}

/** O agente está no meio de um turno (spinner no título ou rodapé de trabalho). */
export function agentRunning(title: string | undefined, screen: string | undefined): boolean {
  return queuePhase({ title, screen }) === "running";
}

// --- estado ------------------------------------------------------------------

export interface ResumePlan {
  pane: number;
  agent: string;
  resetAt: number;
  dueAt: number;
  source: "tela" | "conta";
  createdAt: number;
  /** Assinatura da mensagem de limite (para reconhecê-la ainda na tela depois). */
  sig: string;
}

export type EpisodeMark = "planned" | "none" | "cancelled" | "sent" | "gaveup";

export interface ResumeState {
  /** Panes num episódio de limite (até o agente voltar a trabalhar). */
  episode: Record<number, EpisodeMark>;
  plans: Record<number, ResumePlan>;
  /** Último envio por pane (ms), para não insistir em laço. */
  sentAt: Record<number, number>;
  /** Assinatura da mensagem que motivou o último envio. */
  sentSig: Record<number, string>;
  /** Envio já conferido 3 min depois. */
  followed: Record<number, boolean>;
  lastSendAt: number;
}

export function emptyResumeState(): ResumeState {
  return { episode: {}, plans: {}, sentAt: {}, sentSig: {}, followed: {}, lastSendAt: 0 };
}

export interface ResumeObs {
  pane: number;
  agent: string;
  stop: QuotaStop | null;
  working: boolean;
  /** Hora de renovação da conta (ms), quando o medidor sabe. */
  accountResetAt?: number | null;
}

export type ResumeEvent = { kind: "planned"; plan: ResumePlan } | { kind: "refail"; pane: number };

/** Parou de novo até este tempo depois de um envio = falha seguida: não insiste. */
export const RESUME_REFAIL_MS = 30 * MIN;
/** Intervalo entre envios em terminais diferentes. */
export const RESUME_SPREAD_MS = 10_000;
/** Conferência depois do envio. */
export const RESUME_FOLLOW_MS = 3 * MIN;

function clone(s: ResumeState): ResumeState {
  return {
    episode: { ...s.episode },
    plans: { ...s.plans },
    sentAt: { ...s.sentAt },
    sentSig: { ...s.sentSig },
    followed: { ...s.followed },
    lastSendAt: s.lastSendAt,
  };
}

function stopSig(stop: QuotaStop): string {
  return `${stop.matched}|${stop.resetsAt ?? ""}`.toLowerCase();
}

/** Um passo: novas leituras de tela. Planeja uma vez por episódio. */
export function resumeTrack(state: ResumeState, obs: ResumeObs[], now: number, prefs: ResumePrefs): { state: ResumeState; events: ResumeEvent[] } {
  const s = clone(state);
  const events: ResumeEvent[] = [];
  for (const o of obs) {
    if (o.working) {
      delete s.episode[o.pane];
      delete s.plans[o.pane];
      continue;
    }
    if (!o.stop || !prefs.on || s.episode[o.pane]) continue;
    const agent = resumeProvider(o.agent ?? "");
    if (!agent) continue;
    const last = s.sentAt[o.pane];
    if (last !== undefined && now - last < RESUME_REFAIL_MS) {
      if (stopSig(o.stop) === s.sentSig[o.pane]) {
        // a mesma mensagem de antes, ainda nas últimas linhas depois de um turno curto
        s.episode[o.pane] = "none";
        continue;
      }
      s.episode[o.pane] = "gaveup";
      events.push({ kind: "refail", pane: o.pane });
      continue;
    }
    const fromAccount = o.accountResetAt && o.accountResetAt > now - 10 * MIN ? o.accountResetAt : null;
    const resetAt = fromAccount ?? parseResetAt(o.stop.resetsAt, now);
    if (!resetAt) {
      s.episode[o.pane] = "none";
      continue;
    }
    const plan: ResumePlan = {
      pane: o.pane,
      agent,
      resetAt,
      dueAt: resetAt + prefs.marginMin * MIN,
      source: fromAccount ? "conta" : "tela",
      createdAt: now,
      sig: stopSig(o.stop),
    };
    s.episode[o.pane] = "planned";
    s.plans[o.pane] = plan;
    events.push({ kind: "planned", plan });
  }
  return { state: s, events };
}

/** O próximo pane a continuar agora (o mais antigo vencido), respeitando o intervalo. */
export function resumeDue(state: ResumeState, now: number): number | null {
  if (now - state.lastSendAt < RESUME_SPREAD_MS) return null;
  let best: ResumePlan | null = null;
  for (const p of Object.values(state.plans)) {
    if (p.dueAt > now) continue;
    if (!best || p.dueAt < best.dueAt || (p.dueAt === best.dueAt && p.pane < best.pane)) best = p;
  }
  return best ? best.pane : null;
}

export function resumeSent(state: ResumeState, pane: number, now: number): ResumeState {
  const s = clone(state);
  const plan = s.plans[pane];
  delete s.plans[pane];
  s.episode[pane] = "sent";
  s.sentAt[pane] = now;
  s.sentSig[pane] = plan?.sig ?? "";
  delete s.followed[pane];
  s.lastSendAt = now;
  return s;
}

/** Cancela o plano; vale para o episódio (não planeja de novo até o agente trabalhar). */
export function resumeCancel(state: ResumeState, pane: number): ResumeState {
  const s = clone(state);
  delete s.plans[pane];
  s.episode[pane] = "cancelled";
  return s;
}

/** Tira do estado os panes que não existem mais. */
export function resumePrune(state: ResumeState, alive: Set<number>): ResumeState {
  const s = clone(state);
  for (const rec of [s.episode, s.plans, s.sentAt, s.sentSig, s.followed] as Record<number, unknown>[]) {
    for (const k of Object.keys(rec)) if (!alive.has(Number(k))) delete rec[Number(k)];
  }
  return s;
}

/** Envios de 3 min atrás cujo terminal ainda mostra o limite parado: avisa uma vez. */
export function resumeFollowUp(state: ResumeState, now: number, last: Map<number, ResumeObs>): { state: ResumeState; panes: number[] } {
  const panes: number[] = [];
  let s = state;
  for (const [k, at] of Object.entries(state.sentAt)) {
    const pane = Number(k);
    if (state.followed[pane] || now - at < RESUME_FOLLOW_MS || state.episode[pane] !== "sent") continue;
    if (s === state) s = clone(state);
    s.followed[pane] = true;
    const o = last.get(pane);
    if (o && o.stop && !o.working) panes.push(pane);
  }
  return { state: s, panes };
}

// --- conferência na hora -----------------------------------------------------

export interface ResumeCheckInput {
  plan: ResumePlan;
  /** agent_name atual do pane; undefined = o terminal sumiu. */
  agentName: string | undefined;
  title?: string;
  screen: string | undefined;
  /** A tela chegou depois do pedido feito na hora. */
  fresh: boolean;
  /** O gancho do agente diz que espera resposta. */
  waiting: boolean;
  /** Última tecla digitada neste terminal pelo Studio (ms; 0 = nunca). */
  typedAt: number;
}

/** null = pode continuar; senão o motivo (curto, para o aviso). */
export function resumeCheck(c: ResumeCheckInput): string | null {
  if (c.agentName === undefined) return "o terminal foi fechado";
  if ((c.agentName ?? "").toLowerCase() !== c.plan.agent) return "o agente do terminal mudou";
  if (!c.fresh || !c.screen) return "não consegui ler a tela agora";
  if (c.typedAt > c.plan.createdAt) return "você digitou no terminal";
  const phase = queuePhase({ title: c.title, screen: c.screen, waiting: c.waiting });
  if (phase === "waiting") return "o agente espera uma resposta ou permissão";
  if (phase === "running") return "o agente já voltou a trabalhar";
  if (!detectQuotaStop(c.screen)) return "o aviso de limite não está mais na tela";
  if (inputBoxText(c.screen)) return "há texto digitado na caixa do agente";
  return null;
}

/** "Continua às 15:02" (hora local). */
export function resumeChipText(dueAt: number): string {
  const d = new Date(dueAt);
  return `Continua às ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

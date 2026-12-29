// "Continuar quando o limite renova": preferência, estado compartilhado (selos
// no terminal, na barra lateral e na grade) e o gancho que observa as telas e
// digita a mensagem na hora. A lógica fica em quotaResume.ts (pura, testada).
// Design: docs/superpowers/specs/2026-12-09-continuar-apos-limite-design.md

import { useEffect, useRef, useSyncExternalStore } from "react";
import { onScreenThrottled } from "./typingPriority";
import type { Connection } from "./connection";
import type { AgentState } from "./agents";
import type { PaneInfo } from "./types";
import type { LimitsResp } from "./usageLimits";
import { paneLabel } from "./panes";
import { osNotify } from "./notify";
import { detectQuotaStop } from "./quotaStop";
import {
  accountResetAt,
  agentRunning,
  emptyResumeState,
  loadResumePrefs,
  resumeCancel,
  resumeCheck,
  resumeChipText,
  resumeDue,
  resumeFollowUp,
  resumePrune,
  resumeProvider,
  resumeSent,
  resumeTrack,
  RESUME_KEY,
  type ResumeObs,
  type ResumePlan,
  type ResumePrefs,
  type ResumeState,
} from "./quotaResume";

// --- preferência (compartilhada entre Configurações e o App) -----------------

let prefs: ResumePrefs = (() => {
  try {
    return loadResumePrefs(localStorage.getItem(RESUME_KEY));
  } catch {
    return loadResumePrefs(null);
  }
})();
const prefSubs = new Set<() => void>();
// mudou na janela separada de Configurações
if (typeof window !== "undefined")
  window.addEventListener("storage", (e) => {
    if (e.key !== RESUME_KEY) return;
    prefs = loadResumePrefs(e.newValue);
    prefSubs.forEach((f) => f());
  });

export function setResumePrefs(n: ResumePrefs) {
  prefs = n;
  try {
    localStorage.setItem(RESUME_KEY, JSON.stringify(n));
  } catch {
    /* ignora */
  }
  if (n.on && typeof Notification !== "undefined" && Notification.permission === "default") {
    void Notification.requestPermission().catch(() => undefined);
  }
  prefSubs.forEach((f) => f());
}

export function useResumePrefs(): ResumePrefs {
  return useSyncExternalStore(
    (f) => {
      prefSubs.add(f);
      return () => prefSubs.delete(f);
    },
    () => prefs,
  );
}

// --- planos (selos "Continua às 15:02") --------------------------------------

let plans: Record<number, ResumePlan> = {};
const planSubs = new Set<() => void>();
let cancelImpl: (pane: number) => void = () => undefined;

function publish(next: Record<number, ResumePlan>) {
  const a = Object.keys(plans);
  if (next === plans || (a.length === Object.keys(next).length && a.every((k) => plans[Number(k)] === next[Number(k)]))) return;
  plans = next;
  planSubs.forEach((f) => f());
}

/** Plano de continuar deste terminal, se houver. */
export function useResumePlan(pane: number | undefined): ResumePlan | undefined {
  const all = useSyncExternalStore(
    (f) => {
      planSubs.add(f);
      return () => planSubs.delete(f);
    },
    () => plans,
  );
  return pane === undefined ? undefined : all[pane];
}

/** Cancela a continuação deste terminal (vale até o agente voltar a trabalhar). */
export function cancelResume(pane: number) {
  cancelImpl(pane);
}

export { resumeChipText };

// --- gancho ------------------------------------------------------------------

const TICK_MS = 5000;
const CHECK_MIN_MS = 1500;
const CHECK_MAX_MS = 10_000;
const SAMPLE_EVERY_MS = 60_000;
const SAMPLE_FOR_MS = 4000;
const LIMITS_TTL_MS = 60_000;

interface Checking {
  pane: number;
  at: number;
  /** A observação estava pausada (janela escondida) e foi religada para conferir. */
  woke: boolean;
}

/**
 * Observa a tela dos terminais com agente; quando um Claude/Codex parou por
 * limite e a hora de volta é conhecida, agenda e, na hora, confere a tela de
 * novo e digita o texto escolhido. Só com a opção ligada.
 */
export function useQuotaResume(
  conn: Connection,
  agentPaneIds: number[],
  panes: PaneInfo[] | null,
  agents: AgentState,
  onNotice?: (msg: string) => void,
) {
  const p = useResumePrefs();
  const on = p.on;
  const prefsRef = useRef(p);
  prefsRef.current = p;
  const panesRef = useRef(panes);
  panesRef.current = panes;
  const agentsRef = useRef(agents);
  agentsRef.current = agents;
  const noticeRef = useRef(onNotice);
  noticeRef.current = onNotice;
  const idsRef = useRef(agentPaneIds);
  idsRef.current = agentPaneIds;

  const st = useRef<ResumeState>(emptyResumeState());
  const lastObs = useRef(new Map<number, ResumeObs>());
  const screenAt = useRef(new Map<number, number>());
  const pending = useRef(new Set<number>());
  const limits = useRef<{ at: number; v: LimitsResp | null }>({ at: 0, v: null });
  const checking = useRef<Checking | null>(null);

  const label = (pane: number) => {
    const info = panesRef.current?.find((x) => x.pane_id === pane);
    return info ? paneLabel(info) : `Terminal ${pane}`;
  };
  const notice = (msg: string) => noticeRef.current?.(msg);
  const setState = (s: ResumeState) => {
    st.current = s;
    publish(s.plans);
  };

  // Cancelar pelo selo.
  useEffect(() => {
    cancelImpl = (pane) => {
      if (!st.current.plans[pane]) return;
      setState(resumeCancel(st.current, pane));
      if (checking.current?.pane === pane) checking.current = null;
      notice(`${label(pane)}: continuação cancelada.`);
    };
    return () => {
      cancelImpl = () => undefined;
    };
  }, []);

  // Leitura das telas.
  useEffect(() => {
    if (!on) {
      setState(emptyResumeState());
      lastObs.current = new Map();
      checking.current = null;
      return;
    }
    const alive = new Set(agentPaneIds);
    setState(resumePrune(st.current, alive));
    for (const id of [...lastObs.current.keys()]) if (!alive.has(id)) lastObs.current.delete(id);

    const account = async (provider: "claude" | "codex"): Promise<number | null> => {
      const now = Date.now();
      if (!limits.current.v || now - limits.current.at > LIMITS_TTL_MS) {
        try {
          limits.current = { at: now, v: await conn.api<LimitsResp>("/api/usage-limits") };
        } catch {
          limits.current = { at: now, v: null };
        }
      }
      const v = limits.current.v;
      return v ? accountResetAt(v.entries ?? [], provider, v.now || Math.floor(Date.now() / 1000)) : null;
    };

    const apply = (o: ResumeObs) => {
      const r = resumeTrack(st.current, [o], Date.now(), prefsRef.current);
      setState(r.state);
      for (const ev of r.events) {
        if (ev.kind === "planned") notice(`${label(ev.plan.pane)}: ${resumeChipText(ev.plan.dueAt).toLowerCase()} (limite renova).`);
        else {
          const msg = `${label(ev.pane)} parou por limite de novo logo depois de continuar; não vou continuar sozinho de novo.`;
          notice(msg);
          osNotify("Limite de uso de novo", msg, `bethstudio-resume-${ev.pane}`);
        }
      }
    };

    const lastKey: Record<number, string> = {};
    const stops = agentPaneIds.map((id) =>
      onScreenThrottled(conn, id, (s) => {
        screenAt.current.set(id, Date.now());
        const text = s.text ?? "";
        const tail = text.length > 6000 ? text.slice(-6000) : text;
        const info = panesRef.current?.find((x) => x.pane_id === id);
        const title = info?.title ?? "";
        const key = title + "\u0000" + tail;
        if (lastKey[id] === key) return;
        lastKey[id] = key;
        const o: ResumeObs = { pane: id, agent: info?.agent_name ?? "", stop: detectQuotaStop(tail), working: agentRunning(title, tail) };
        lastObs.current.set(id, o);
        const provider = resumeProvider(o.agent);
        if (o.stop && !o.working && provider && !st.current.episode[id]) {
          // episódio novo: primeiro a hora da conta (medidor de limites)
          if (pending.current.has(id)) return;
          pending.current.add(id);
          void account(provider).then((acc) => {
            pending.current.delete(id);
            const latest = lastObs.current.get(id);
            if (!latest || !latest.stop || latest.working) return;
            apply({ ...latest, accountResetAt: acc });
          });
          return;
        }
        apply(o);
      }),
    );
    return () => stops.forEach((stop) => stop());
  }, [conn, agentPaneIds, on]);

  // Relógio: conferência depois do envio, envio na hora e amostra com a janela escondida.
  useEffect(() => {
    if (!on) return;
    let lastSample = 0;
    let sampleTimer = 0;
    const hidden = () => document.visibilityState === "hidden";

    const finish = (c: Checking) => {
      checking.current = null;
      const plan = st.current.plans[c.pane];
      if (plan) {
        const info = panesRef.current?.find((x) => x.pane_id === c.pane);
        const reason = resumeCheck({
          plan,
          agentName: info ? (info.agent_name ?? "") : undefined,
          title: info?.title,
          screen: conn.lastScreenText(c.pane),
          fresh: (screenAt.current.get(c.pane) ?? 0) >= c.at,
          waiting: !!agentsRef.current[c.pane],
          typedAt: conn.lastTypedAt(c.pane),
        });
        if (reason) {
          setState(resumeCancel(st.current, c.pane));
          notice(`${label(c.pane)}: não continuei (${reason}).`);
        } else {
          const text = prefsRef.current.text;
          const pane = c.pane;
          // colagem (bracketed paste) e Enter um instante depois, como a fila de mensagens
          conn.paste(pane, text);
          window.setTimeout(() => conn.send(pane, "\r"), 300);
          setState(resumeSent(st.current, pane, Date.now()));
          const msg = `${label(pane)}: limite renovado, enviei “${text.length > 40 ? text.slice(0, 40) + "…" : text}”.`;
          notice(msg);
          osNotify("Agente continuou", msg, `bethstudio-resume-${pane}`);
        }
      }
      if (c.woke && hidden()) conn.setWatchPaused(true);
    };

    const tick = () => {
      const now = Date.now();
      const f = resumeFollowUp(st.current, now, lastObs.current);
      if (f.state !== st.current) setState(f.state);
      for (const pane of f.panes) {
        const msg = `${label(pane)} ainda mostra o limite depois de continuar. Não vou tentar de novo.`;
        notice(msg);
        osNotify("Agente não voltou", msg, `bethstudio-resume-${pane}`);
      }

      const c = checking.current;
      if (c) {
        const got = (screenAt.current.get(c.pane) ?? 0) >= c.at;
        if ((got && now - c.at >= CHECK_MIN_MS) || now - c.at >= CHECK_MAX_MS) finish(c);
        return;
      }
      const due = resumeDue(st.current, now);
      if (due !== null) {
        // pede uma tela nova antes de decidir
        const woke = conn.isWatchPaused();
        window.clearTimeout(sampleTimer);
        checking.current = { pane: due, at: now, woke };
        if (woke) conn.setWatchPaused(false);
        else conn.refreshScreen(due);
        return;
      }
      // Janela escondida: as telas não são lidas. Amostra curta de vez em quando
      // para perceber um limite novo (só com a opção ligada e algum agente).
      if (hidden() && conn.isWatchPaused() && idsRef.current.length && now - lastSample >= SAMPLE_EVERY_MS) {
        lastSample = now;
        conn.setWatchPaused(false);
        sampleTimer = window.setTimeout(() => {
          if (hidden() && !checking.current) conn.setWatchPaused(true);
        }, SAMPLE_FOR_MS);
      }
    };
    const t = window.setInterval(tick, TICK_MS);
    return () => {
      window.clearInterval(t);
      window.clearTimeout(sampleTimer);
    };
  }, [conn, on]);
}

import { useEffect, useRef, useState } from "react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { beep, osNotify, type NotifyPrefs } from "@/lib/notify";
import { limitAlerts, limitLevel, limitTitle, type LimitEntry, type LimitsResp, type LimitWindow } from "@/lib/usageLimits";

/**
 * Medidor dos limites das contas Claude e Codex na barra lateral (opt-in em
 * Configurações → "Medidor de limites"). Mostra a janela de 5 h (grande) e a
 * semanal (pequena) de cada conta; a dica traz a fonte, a idade do dado e a
 * hora de renovar. Avisa em 80% e 95%, uma vez por janela. Consulta a cada 30 s
 * (parado com a janela escondida).
 */
const SEEN_KEY = "bethstudio.limitMeter.seen";
const TEXT = { ok: "text-text-1", warn: "text-status-warn", err: "text-status-err" };
const FILL = { ok: "bg-accent", warn: "bg-status-warn", err: "bg-status-err" };

function Bar({ w }: { w?: LimitWindow }) {
  const live = w && !w.expired;
  const pct = live ? Math.max(0, Math.min(100, w.used_pct)) : 0;
  return (
    <span className="h-[3px] w-6 overflow-hidden rounded-full bg-bg-hover">
      {live && <span className={cn("block h-full rounded-full", FILL[limitLevel(pct)])} style={{ width: `${Math.max(4, pct)}%` }} />}
    </span>
  );
}

function Item({ e, now }: { e: LimitEntry; now: number }) {
  const w = e.five_hour ?? e.week;
  const live = w && !w.expired;
  const pct = live ? Math.round(w.used_pct) : null;
  const lv = pct === null ? "ok" : limitLevel(pct);
  const name = e.provider === "claude" ? "Claude" : "Codex";
  return (
    <span className={cn("flex flex-col items-center gap-[3px]", !live && "opacity-60")} title={limitTitle(e, now)} aria-label={limitTitle(e, now).replace(/\n/g, ". ")}>
      <span className="text-[8px] font-semibold uppercase leading-none tracking-wide text-text-3">{name}</span>
      <span className={cn("text-[11px] font-semibold leading-none tabular-nums", pct === null ? "text-text-3" : TEXT[lv])}>
        {pct === null ? "—" : pct}
        {pct !== null && <span className="text-[9px] font-medium text-text-3">%</span>}
      </span>
      <Bar w={e.five_hour} />
      {e.five_hour && <Bar w={e.week} />}
      {!e.exact && <span className="text-[8px] leading-none text-text-3">est.</span>}
    </span>
  );
}

export function LimitMeter({ conn, notify }: { conn: Connection; notify: NotifyPrefs }) {
  const [v, setV] = useState<LimitsResp | null>(null);
  const prefs = useRef(notify);
  prefs.current = notify;
  useEffect(() => {
    let stop = false;
    let t = 0;
    const tick = () => {
      if (stop) return;
      if (document.visibilityState === "hidden") {
        t = window.setTimeout(tick, 30000);
        return;
      }
      conn
        .api<LimitsResp>("/api/usage-limits")
        .then((r) => {
          if (stop) return;
          setV(r);
          let seen: Record<string, number> = {};
          try {
            seen = JSON.parse(localStorage.getItem(SEEN_KEY) ?? "{}");
          } catch {
            /* recomeça */
          }
          const res = limitAlerts(r.entries, seen, r.now);
          try {
            localStorage.setItem(SEEN_KEY, JSON.stringify(res.seen));
          } catch {
            /* ignora */
          }
          if (res.alerts.length && prefs.current.sound) beep();
          if (prefs.current.os) for (const a of res.alerts) osNotify(a.title, a.body, `bethstudio-limit-${a.key}-${a.threshold}`);
        })
        .catch(() => !stop && setV(null))
        .finally(() => {
          if (!stop) t = window.setTimeout(tick, 30000);
        });
    };
    tick();
    return () => {
      stop = true;
      window.clearTimeout(t);
    };
  }, [conn]);
  if (!v || v.entries.length === 0) return null;
  return (
    <div className="flex w-10 shrink-0 flex-col items-center gap-2.5 rounded-md pb-1 pt-2" data-testid="limit-meter">
      <span className="-mt-1 mb-0.5 w-6 border-t border-border" />
      {v.entries.map((e) => (
        <Item key={`${e.provider}/${e.account ?? ""}`} e={e} now={v.now} />
      ))}
    </div>
  );
}

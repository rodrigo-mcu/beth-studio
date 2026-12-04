/**
 * Medidor de limites das contas Claude e Codex (opt-in, desligado por padrão).
 * Os dados vêm de /api/usage-limits (leitura local, sem login). Aqui ficam só
 * as funções puras: faixas de cor, textos e os avisos de 80% e 95%.
 */
export interface LimitWindow {
  used_pct: number;
  window_min?: number;
  resets_at: number; // unix s
  expired?: boolean; // já renovou desde a última leitura
}

export interface LimitEntry {
  provider: "claude" | "codex";
  account?: string;
  plan?: string;
  source: string;
  exact: boolean; // false = estimativa
  at: number; // quando o dado foi gerado (unix s)
  five_hour?: LimitWindow;
  week?: LimitWindow;
}

export interface LimitsResp {
  now: number;
  entries: LimitEntry[];
  notes?: string[];
}

export const LIMIT_ALERTS = [80, 95] as const;

export function limitLevel(pct: number): "ok" | "warn" | "err" {
  return pct >= 90 ? "err" : pct >= 70 ? "warn" : "ok";
}

export function providerName(e: Pick<LimitEntry, "provider" | "account">): string {
  const base = e.provider === "claude" ? "Claude" : "Codex";
  return e.account && e.account !== "default" ? `${base} (${e.account})` : base;
}

/** "renova em 2h14", "renova em 12 min", "renova em 3d 4h"; vazio quando não há horário. */
export function resetText(resetsAt: number, now: number): string {
  if (!resetsAt) return "";
  const s = resetsAt - now;
  if (s <= 0) return "renovou";
  const min = Math.ceil(s / 60);
  if (min < 60) return `renova em ${min} min`;
  const h = Math.floor(min / 60);
  if (h < 24) return `renova em ${h}h${String(min % 60).padStart(2, "0")}`;
  const d = Math.floor(h / 24);
  return `renova em ${d}d ${h % 24}h`;
}

/** "há 12 s", "há 5 min", "há 2 h", "há 3 d". */
export function ageText(at: number, now: number): string {
  const s = Math.max(0, now - at);
  if (s < 90) return `há ${s} s`;
  if (s < 5400) return `há ${Math.round(s / 60)} min`;
  if (s < 129600) return `há ${Math.round(s / 3600)} h`;
  return `há ${Math.round(s / 86400)} d`;
}

function winLine(label: string, w: LimitWindow | undefined, now: number): string {
  if (!w) return `${label}: sem dado`;
  if (w.expired) return `${label}: janela renovada (sem leitura nova)`;
  const r = resetText(w.resets_at, now);
  return `${label}: ${Math.round(w.used_pct)}%${r ? ` — ${r}` : ""}`;
}

/** Dica completa de uma conta, com a fonte, a idade do dado e "estimativa" quando não é exato. */
export function limitTitle(e: LimitEntry, now: number): string {
  const kind = e.exact ? "dado de" : "estimativa a partir de";
  return [
    `${providerName(e)}${e.plan ? ` (${e.plan})` : ""}`,
    winLine("5 horas", e.five_hour, now),
    winLine("Semana", e.week, now),
    `${kind} ${e.source}, atualizado ${ageText(e.at, now)}`,
  ].join("\n");
}

export interface LimitAlert {
  key: string;
  threshold: number;
  title: string;
  body: string;
}

/**
 * Avisos pendentes: uma vez por janela e por faixa (80, 95). `seen` guarda a
 * maior faixa já avisada de cada janela (chave inclui o resets_at: janela nova
 * zera sozinha). Devolve o novo `seen`, sem mexer no recebido.
 */
export function limitAlerts(entries: LimitEntry[], seen: Record<string, number>, now: number): { alerts: LimitAlert[]; seen: Record<string, number> } {
  const next: Record<string, number> = {};
  const alerts: LimitAlert[] = [];
  for (const e of entries) {
    for (const [name, w] of [["5h", e.five_hour], ["semana", e.week]] as const) {
      if (!w || w.expired || w.resets_at <= now) continue;
      const key = `${e.provider}/${e.account ?? ""}/${name}/${w.resets_at}`;
      const done = seen[key] ?? 0;
      next[key] = done;
      const hit = [...LIMIT_ALERTS].reverse().find((t) => w.used_pct >= t);
      if (hit && hit > done) {
        next[key] = hit;
        alerts.push({
          key,
          threshold: hit,
          title: `Limite do ${providerName(e)}: ${Math.round(w.used_pct)}%`,
          body: `Janela de ${name === "5h" ? "5 horas" : "uma semana"} em ${Math.round(w.used_pct)}% — ${resetText(w.resets_at, now)}`,
        });
      }
    }
  }
  return { alerts, seen: next };
}

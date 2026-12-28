import { useCallback, useEffect, useMemo, useState } from "react";
import { FastForward, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { fetchLimit, fetchLimitRun, limitError, limitStateText, limitSummary, splitLimit, startLimitRun, type LimitPane, type LimitRun } from "@/lib/limitStopped";
import { cn } from "@/lib/utils";
import { AppSheet, SettingsBtn, SettingsHint } from "./settings/SettingsUI";

/**
 * "Continuar agentes parados pelo limite" (limit_continue.go). O Studio faz tudo no Go:
 * fechar esta janela não interrompe, e abrir de novo mostra o andamento.
 */
export function LimitStoppedDialog({ conn, labelOf, onClose }: { conn: Connection; labelOf?: (pane: number) => string; onClose: () => void }) {
  const [panes, setPanes] = useState<LimitPane[] | null>(null);
  const [off, setOff] = useState<Set<number>>(new Set()); // desmarcados
  const [run, setRun] = useState<LimitRun | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [starting, setStarting] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    setErr(null);
    fetchLimit(conn)
      .then((r) => {
        setPanes(r.panes);
        setRun(r.run.running ? r.run : null);
      })
      .catch((e: unknown) => setErr(limitError(e)))
      .finally(() => setLoading(false));
  }, [conn]);
  useEffect(load, [load]);

  const running = !!run?.running;
  useEffect(() => {
    if (!running) return;
    const t = window.setInterval(() => {
      fetchLimitRun(conn)
        .then(setRun)
        .catch(() => undefined);
    }, 1000);
    return () => window.clearInterval(t);
  }, [conn, running]);

  const { ready, out, none } = useMemo(() => splitLimit(panes ?? []), [panes]);
  const chosen = ready.filter((p) => !off.has(p.pane)).map((p) => p.pane);
  const name = (p: { pane: number; name: string }) => labelOf?.(p.pane) || p.name || `Terminal ${p.pane}`;

  const start = () => {
    setStarting(true);
    setErr(null);
    startLimitRun(conn, chosen)
      .then(setRun)
      .catch((e: unknown) => setErr(limitError(e)))
      .finally(() => setStarting(false));
  };

  return (
    <AppSheet
      title="Continuar agentes parados pelo limite"
      icon={<FastForward size={15} className="text-accent-text" />}
      onClose={onClose}
      footer={
        <div className="flex items-center justify-end gap-2">
          <SettingsBtn disabled={loading || running} onClick={load}>
            Atualizar lista
          </SettingsBtn>
          {!run && (
            <SettingsBtn tone="accent" disabled={loading || starting || chosen.length === 0} onClick={start}>
              Continuar{chosen.length ? ` (${chosen.length})` : ""}
            </SettingsBtn>
          )}
        </div>
      }
    >
      <div className="space-y-3 text-[13px]">
        {err && <div className="text-status-err">{err}</div>}
        {run ? (
          <>
            <div className="flex items-center gap-2 text-text-1" role="status">
              {running && <Loader2 size={13} className="animate-spin" />}
              {limitSummary(run)}
            </div>
            <ul className="space-y-1">
              {run.items.map((it) => (
                <li key={it.pane} className="flex items-baseline gap-2">
                  <span className="min-w-0 flex-1 truncate text-text-1">
                    {name(it)} <span className="text-[11px] text-text-3">#{it.pane}</span>
                  </span>
                  <span className={cn("max-w-[60%] text-right text-[12px]", it.state === "ok" ? "text-status-ok" : it.state === "fora" ? "text-status-warn" : "text-text-2")}>
                    {limitStateText(it)}
                  </span>
                </li>
              ))}
            </ul>
            {running && <SettingsHint>Um terminal por vez. Pode fechar esta janela: o Studio continua.</SettingsHint>}
          </>
        ) : panes === null ? (
          !err && (
            <div className="flex items-center gap-2 text-text-2">
              <Loader2 size={13} className="animate-spin" /> Lendo as telas…
            </div>
          )
        ) : (
          <>
            <SettingsHint>
              Resolva o limite antes (outra conta ou uso extra). Em cada terminal marcado, o Studio fecha o menu de limite, se estiver aberto, e envia “continue”.
            </SettingsHint>
            {ready.length === 0 && <div className="py-4 text-center text-text-2">Nenhum Claude parado pelo limite agora.</div>}
            <ul className="space-y-1">
              {ready.map((p) => (
                <li key={p.pane}>
                  <label className="flex cursor-pointer items-center gap-2">
                    <input
                      type="checkbox"
                      className="shrink-0"
                      checked={!off.has(p.pane)}
                      onChange={(e) => {
                        const n = new Set(off);
                        if (e.target.checked) n.delete(p.pane);
                        else n.add(p.pane);
                        setOff(n);
                      }}
                    />
                    <span className="min-w-0 flex-1 truncate text-text-1">
                      {name(p)} <span className="text-[11px] text-text-3">#{p.pane}</span>
                    </span>
                    {(p.menu || p.account) && <span className="shrink-0 text-[11px] text-text-3">{p.menu ? "menu de limite aberto" : "pede troca de conta"}</span>}
                  </label>
                </li>
              ))}
            </ul>
            {out.length > 0 && (
              <div>
                <div className="mb-1 text-[12px] font-semibold text-text-2">Ficam de fora</div>
                <ul className="space-y-1">
                  {out.map((p) => (
                    <li key={p.pane} className="flex items-baseline gap-2 text-[12px] text-text-2">
                      <span className="min-w-0 flex-1 truncate">
                        {name(p)} <span className="text-[11px] text-text-3">#{p.pane}</span>
                      </span>
                      <span className="max-w-[60%] text-right text-text-3">{p.why}</span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {none > 0 && (
              <SettingsHint>{none === 1 ? "Outro Claude não está parado pelo limite." : `Outros ${none} Claudes não estão parados pelo limite.`}</SettingsHint>
            )}
          </>
        )}
      </div>
    </AppSheet>
  );
}

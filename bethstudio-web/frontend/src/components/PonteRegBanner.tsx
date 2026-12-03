import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { isRemote } from "@/lib/remote";
import { isPonteRegView, ponteRegKey, ponteRegText, type PonteRegProblem } from "@/lib/ponteRegistro";

/**
 * Faixa: o registro da ponte de agentes no Claude (Windows ou WSL) está
 * estragado (ponte_registro.go confere ao abrir o Studio). Nada é regravado
 * sem clique: "Registrar de novo" guarda uma cópia do .claude.json antes.
 */
export function PonteRegBanner({ conn, onOpen }: { conn: Connection; onOpen: () => void }) {
  const [list, setList] = useState<PonteRegProblem[]>([]);
  const [hidden, setHidden] = useState<string[]>([]);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState("");

  const load = useCallback(() => {
    void conn
      .api<unknown>("/api/ponte/registro")
      .then((v) => {
        if (isPonteRegView(v)) setList(v.enabled ? v.problems : []);
      })
      .catch(() => undefined);
  }, [conn]);

  useEffect(() => {
    if (isRemote()) return;
    // a conferência ao abrir roda uns 20 s depois do Studio subir
    const first = window.setTimeout(load, 45 * 1000);
    const t = window.setInterval(load, 5 * 60 * 1000);
    return () => {
      window.clearTimeout(first);
      window.clearInterval(t);
    };
  }, [load]);

  const shown = list.filter((p) => !hidden.includes(ponteRegKey(p)));
  if (shown.length === 0) return null;

  const repair = (p: PonteRegProblem) => {
    const k = ponteRegKey(p);
    setBusy(k);
    setMsg("");
    void conn
      .api<{ ok: boolean; output?: string; error?: string }>("/api/ponte/setup", { target: p.target, distro: p.distro ?? "", action: "add" })
      .then((r) => {
        setMsg(r.ok ? "Registrado de novo. Abra de novo as sessões do Claude desse lado." : `Não consegui: ${r.error || r.output || "erro"}`);
        load();
      })
      .catch((e: unknown) => setMsg(`Não consegui: ${e instanceof Error ? e.message : String(e)}`))
      .finally(() => setBusy(null));
  };

  return (
    <div role="alert" className="flex shrink-0 items-start gap-3 border-b border-status-warn/40 bg-status-warn/15 px-3 py-1.5 text-[13px] text-text-1">
      <div className="min-w-0 flex-1 space-y-1">
        {shown.map((p) => (
          <div key={ponteRegKey(p)} className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1">{ponteRegText(p)}</span>
            <button
              className="shrink-0 rounded bg-accent px-3 py-1 text-white hover:bg-accent-hover disabled:opacity-50"
              disabled={busy !== null}
              onClick={() => repair(p)}
            >
              {busy === ponteRegKey(p) ? "Registrando…" : "Registrar de novo"}
            </button>
            <button className="shrink-0 rounded px-2 py-1 hover:bg-bg-hover" onClick={() => setHidden((h) => [...h, ponteRegKey(p)])}>
              Agora não
            </button>
          </div>
        ))}
        {msg && <div className="text-[12px] text-text-2">{msg}</div>}
      </div>
      <button className="shrink-0 rounded px-2 py-1 hover:bg-bg-hover" onClick={onOpen}>
        Ver a ponte
      </button>
    </div>
  );
}

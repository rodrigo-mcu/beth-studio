import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Gauge } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { memText, runningFor } from "@/lib/agentProcs";
import { actOnHog, coresText, hogWhere, memLeakText, orphanText, stormText, type CpuHog, type HogAction } from "@/lib/cpuHogs";

const BTN = "shrink-0 rounded bg-bg-hover px-2 py-0.5 text-[12px] text-text-1 hover:bg-border disabled:opacity-50";
const BTN_KILL =
  "shrink-0 rounded bg-status-err/80 px-2 py-0.5 text-[12px] font-semibold text-white hover:bg-status-err disabled:opacity-50";

/**
 * "Consumo alto de CPU" (cpu_hogs.go): um medidor com o número na barra de
 * abas; o clique abre a lista com o processo, o terminal de onde veio e há
 * quanto tempo está alto. Nada é encerrado sem clique.
 */
export function CpuHogsBell({ conn, items }: { conn: Connection; items: CpuHog[] }) {
  const [open, setOpen] = useState(false);
  const [working, setWorking] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  // "Encerrar os órfãos" pede um segundo clique ("Confirmar")
  const [confirm, setConfirm] = useState<string | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ top: number; right: number } | null>(null);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      const t = e.target as Node;
      if (box.current?.contains(t) || pop.current?.contains(t)) return;
      setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);

  useEffect(() => {
    if (items.length === 0) setOpen(false);
  }, [items.length]);

  if (items.length === 0) return null;

  const act = (h: CpuHog, a: HogAction) => {
    setWorking(h.id);
    setErr(null);
    actOnHog(conn, h.id, a)
      .catch((e: unknown) => setErr(`${h.name}: ${e instanceof Error ? e.message : String(e)}`))
      .finally(() => setWorking(null));
  };

  return (
    <div ref={box} className="relative shrink-0 self-center" data-no-drag>
      <button
        className="bt-tab-tool relative text-status-err"
        title={`${items.length} ${items.length === 1 ? "processo usa" : "processos usam"} muita CPU há muito tempo`}
        aria-label="Consumo alto de CPU"
        aria-expanded={open}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={() => {
          const r = box.current?.getBoundingClientRect();
          if (r) setAt({ top: r.bottom + 4, right: Math.max(8, window.innerWidth - r.right) });
          setOpen((v) => !v);
        }}
      >
        <Gauge size={15} strokeWidth={2} />
        <span className="absolute -right-0.5 -top-0.5 min-w-[15px] rounded-full bg-status-err px-1 text-center text-[10px] font-bold leading-[15px] text-white">
          {items.length}
        </span>
      </button>
      {open &&
        at &&
        createPortal(
          <div
            ref={pop}
            className="fixed z-[1000] w-[min(640px,90vw)] rounded-md border border-border-strong bg-bg-card p-3 text-[13px] text-text-1 shadow-xl"
            style={{ top: at.top, right: at.right }}
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="mb-2 font-semibold">Consumo alto de CPU</div>
            <p className="mb-2 text-[12px] text-text-2">
              Estes processos usam muita CPU há bastante tempo e podem deixar o PC e o Studio lentos. Se um terminal está assim sem estar trabalhando,
              feche a aba e abra de novo. Nada é encerrado sem você pedir.
            </p>
            {err && <div className="mb-2 text-status-err">{err}</div>}
            <ul className="max-h-[60vh] space-y-2 overflow-y-auto">
              {items.map((h) => (
                <li key={h.id} className="rounded border border-border bg-bg-panel p-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="min-w-0 flex-1">
                      <b>{h.name}</b>
                      <span className="text-text-2">
                        {" "}
                        {h.kind === "storm" ? (
                          <>
                            {" "}
                            · <b className="text-status-err">muitas cópias</b> · {stormText(h)}
                          </>
                        ) : h.kind === "orphans" ? (
                          <>
                            {" "}
                            · <b className="text-status-err">órfãos acumulando</b> · {orphanText(h)}
                          </>
                        ) : h.kind === "mem" ? (
                          <>
                            {" "}
                            · <b className="text-status-err">memória</b> · {hogWhere(h)} · PID {h.pid} · {memLeakText(h)}
                          </>
                        ) : (
                          <>
                            {" "}
                            · {hogWhere(h)} · PID {h.pid} · {coresText(h.cpu)} {runningFor(h.since)} · {memText(h.mem)}
                          </>
                        )}
                      </span>
                    </span>
                    {h.name.startsWith("bethstudio") && <span className="text-[12px] text-text-2">é o próprio Beth Studio</span>}
                    {h.kind === "storm" && !h.name.startsWith("bethstudio") && (
                      <button
                        className={BTN_KILL}
                        disabled={working === h.id}
                        title="Encerra todas as cópias deste programa"
                        onClick={() => act(h, "kill")}
                      >
                        Encerrar todas
                      </button>
                    )}
                    {h.kind === "orphans" && !h.name.startsWith("bethstudio") && (
                      <button
                        className={BTN_KILL}
                        disabled={working === h.id}
                        title="Encerra só as cópias órfãs deste comando (as que têm quem as abriu vivo ficam)"
                        onClick={() => {
                          if (confirm !== h.id) {
                            setConfirm(h.id);
                            return;
                          }
                          setConfirm(null);
                          act(h, "kill");
                        }}
                      >
                        {confirm === h.id ? `Confirmar: encerrar ${h.count ?? 0}` : "Encerrar os órfãos"}
                      </button>
                    )}
                    {h.kind !== "storm" && h.kind !== "orphans" && (h.side === "windows" || h.kind === "mem") && !h.name.startsWith("bethstudio") && (
                      <button
                        className={BTN_KILL}
                        disabled={working === h.id}
                        title={h.pane !== undefined ? "Encerra só este processo; o terminal pode fechar junto" : "Encerra só este processo"}
                        onClick={() => act(h, "kill")}
                      >
                        Encerrar
                      </button>
                    )}
                    <button className={BTN} disabled={working === h.id} title="Não avisa mais sobre este processo" onClick={() => act(h, "ignore")}>
                      Ignorar
                    </button>
                    <button className={BTN} disabled={working === h.id} onClick={() => act(h, "snooze")}>
                      Lembrar em 1 h
                    </button>
                  </div>
                  {h.cmd && (
                    <div className="mt-0.5 truncate font-mono text-[11px] text-text-3" title={h.cmd}>
                      {h.cmd}
                    </div>
                  )}
                </li>
              ))}
            </ul>
          </div>,
          document.body,
        )}
    </div>
  );
}

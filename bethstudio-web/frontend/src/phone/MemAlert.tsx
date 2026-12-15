import { useState } from "react";
import type { Connection } from "@/lib/connection";
import { hogWhere, memLeakText, orphanText, type CpuHog } from "@/lib/cpuHogs";

/**
 * Celular: fuga de memória no PC (mem_leak.go), com Encerrar, e muitas cópias
 * do mesmo programa (proc_storm.go), com Encerrar todas, e órfãos do mesmo
 * comando acumulando (proc_orphans.go), com Encerrar os órfãos (pede
 * confirmação). Em 2026-11-29 o
 * PC travou duas vezes com o Rodrigo fora do escritório; daqui dá para agir
 * de longe.
 */
export function MemAlert({ conn, items }: { conn: Connection; items: CpuHog[] }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<string | null>(null);
  const leaks = items.filter((h) => h.kind === "mem" && !h.name.startsWith("bethstudio"));
  const storms = items.filter((h) => h.kind === "storm" && !h.name.startsWith("bethstudio"));
  const orphans = items.filter((h) => h.kind === "orphans" && !h.name.startsWith("bethstudio"));
  if (leaks.length === 0 && storms.length === 0 && orphans.length === 0) return null;
  const kill = (h: CpuHog) => {
    setBusy(h.id);
    setErr(null);
    conn
      .api<{ ok: boolean; error?: string }>("/api/phone/hogs/kill", { id: h.id })
      .then((r) => {
        if (!r.ok) setErr(r.error || "Não deu certo.");
      })
      .catch((e: Error) => setErr(e.message))
      .finally(() => setBusy(null));
  };
  return (
    <div className="p-banner p-banner--bad" role="alert">
      {storms.length > 0 && <div>PC: muitas cópias do mesmo programa abrindo sem parar.</div>}
      {storms.map((h) => (
        <div key={h.id} style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 6 }}>
          <span style={{ flex: 1, minWidth: 0 }}>
            Muitas cópias de <b>{h.name}</b> · {hogWhere(h)} · {h.count ?? 0} vivas, {h.new ?? 0} nos últimos 2 min
          </span>
          <button className="p-send" disabled={busy === h.id} onClick={() => kill(h)}>
            {busy === h.id ? "…" : "Encerrar todas"}
          </button>
        </div>
      ))}
      {orphans.length > 0 && <div style={storms.length > 0 ? { marginTop: 8 } : undefined}>PC: processos órfãos acumulando (quem abriu já saiu).</div>}
      {orphans.map((h) => (
        <div key={h.id} style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 6 }}>
          <span style={{ flex: 1, minWidth: 0 }}>{orphanText(h)}</span>
          <button
            className="p-send"
            disabled={busy === h.id}
            onClick={() => {
              if (confirm !== h.id) {
                setConfirm(h.id);
                return;
              }
              setConfirm(null);
              kill(h);
            }}
          >
            {busy === h.id ? "…" : confirm === h.id ? `Confirmar (${h.count ?? 0})` : "Encerrar os órfãos"}
          </button>
        </div>
      ))}
      {leaks.length > 0 && <div style={storms.length + orphans.length > 0 ? { marginTop: 8 } : undefined}>Memória do PC: um processo está crescendo sem parar.</div>}
      {leaks.map((h) => (
        <div key={h.id} style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 6 }}>
          <span style={{ flex: 1, minWidth: 0 }}>
            <b>{h.name}</b> · {hogWhere(h)} · {memLeakText(h)}
          </span>
          <button className="p-send" disabled={busy === h.id} onClick={() => kill(h)}>
            {busy === h.id ? "…" : "Encerrar"}
          </button>
        </div>
      ))}
      {err && <div style={{ marginTop: 6 }}>{err}</div>}
    </div>
  );
}

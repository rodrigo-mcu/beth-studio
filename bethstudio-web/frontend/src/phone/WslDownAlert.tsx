import { useState } from "react";
import type { Connection } from "@/lib/connection";
import type { RestoreEvent } from "@/lib/restoreBanner";
import { wslDownPhoneText } from "@/lib/restoreBanner";

/**
 * Celular: o WSL caiu no PC e os terminais WSL fecharam (wsl_alert.go). O mesmo
 * "Reabrir" da faixa do Studio; fica até alguém responder (aqui ou no PC).
 */
export function WslDownAlert({ conn, restore }: { conn: Connection; restore: RestoreEvent | null }) {
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const text = wslDownPhoneText(restore);
  if (!text || !restore) return null;
  const answer = (action: "reopen" | "discard") => {
    setBusy(true);
    setErr(null);
    conn
      .api<{ ok: boolean; error?: string }>("/api/phone/restore/answer", { distro: restore.distro ?? "", action })
      .then((r) => {
        if (!r.ok) setErr(r.error || "Não deu certo.");
      })
      .catch((e: Error) => setErr(e.message))
      .finally(() => setBusy(false));
  };
  return (
    <div className="p-banner p-banner--bad" role="alert">
      <div>{text}</div>
      <div style={{ display: "flex", gap: 8, marginTop: 6 }}>
        <button className="p-send" disabled={busy} onClick={() => answer("reopen")}>
          {busy ? "…" : "Reabrir"}
        </button>
        <button className="p-send" disabled={busy} onClick={() => answer("discard")}>
          Agora não
        </button>
      </div>
      {err && <div style={{ marginTop: 6 }}>{err}</div>}
    </div>
  );
}

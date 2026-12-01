import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { backupWhen, isBackupsView, type ConfigNotice } from "@/lib/configBackups";
import { isRemote } from "@/lib/remote";

/** Faixa: um arquivo de configuração estava ilegível e o Studio usou uma cópia (ou não havia). */
export function ConfigNoticeBanner({ conn, onOpen }: { conn: Connection; onOpen: () => void }) {
  const [list, setList] = useState<ConfigNotice[]>([]);
  useEffect(() => {
    if (isRemote()) return;
    let alive = true;
    const load = () =>
      void conn
        .api<unknown>("/api/config-backups")
        .then((v) => alive && isBackupsView(v) && setList(v.notices))
        .catch(() => undefined);
    load();
    const t = window.setInterval(load, 10 * 60 * 1000);
    return () => {
      alive = false;
      window.clearInterval(t);
    };
  }, [conn]);
  if (list.length === 0) return null;
  return (
    <div role="alert" className="flex shrink-0 items-start gap-3 border-b border-status-err/40 bg-status-err/15 px-3 py-1.5 text-[13px] text-text-1">
      <div className="max-h-32 min-w-0 flex-1 overflow-y-auto">
        {list.map((n) => (
          <div key={n.at + n.text}>
            {backupWhen(n.at)}: {n.text}
          </div>
        ))}
      </div>
      <button className="shrink-0 rounded px-2 py-1 hover:bg-bg-hover" onClick={onOpen}>
        Ver cópias
      </button>
      <button
        className="shrink-0 rounded bg-accent px-3 py-1 text-white hover:bg-accent-hover"
        onClick={() => {
          setList([]);
          void conn.api("/api/config-backups/dismiss", {}).catch(() => undefined);
        }}
      >
        Entendi
      </button>
    </div>
  );
}

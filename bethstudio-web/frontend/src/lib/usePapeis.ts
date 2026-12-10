import { useEffect, useState } from "react";
import type { Connection } from "./connection";
import { onPapeis, papeisCached, setPapeisCached, type PapeisView } from "./papeis";

let loading: Promise<void> | null = null;

/** Configuração de papéis (papeis.go), lida uma vez e atualizada quando a seção salva. */
export function usePapeis(conn: Connection, skip = false): PapeisView | null {
  const [v, setV] = useState<PapeisView | null>(papeisCached());
  useEffect(() => onPapeis(setV), []);
  useEffect(() => {
    if (skip || papeisCached() || loading) return;
    loading = conn
      .api<PapeisView>("/api/papeis")
      .then((r) => setPapeisCached(r))
      .catch(() => undefined)
      .finally(() => {
        loading = null;
      });
  }, [conn, skip]);
  return v;
}

/** O comando com papel, instruções do repositório e nota; o original se algo falhar. */
export async function papelCommand(conn: Connection, command: string, roleId: string, cwd: string, shellId: string): Promise<string> {
  try {
    const r = await conn.api<{ command: string }>("/api/papeis/comando", { command, role_id: roleId, cwd, shell_id: shellId });
    return r.command || command;
  } catch {
    return command;
  }
}

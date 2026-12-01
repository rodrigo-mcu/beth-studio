import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { backupWhen, canRestore, groupBackups, isBackupsView, restoreBody, restoreQuestion, type BackupsView } from "@/lib/configBackups";
import { formatBytes } from "./TempCleanSection";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

const ROUTE = "/api/config-backups";
const SHORT = 5;

/** Configurações > Cópias das configurações (config_backups.go). Só no PC. */
export function BackupsSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [v, setV] = useState<BackupsView | null>(null);
  const [old, setOld] = useState(false); // Studio sem esta função
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState<string | null>(null);
  const [sensitiveOk, setSensitiveOk] = useState(false);
  const [all, setAll] = useState<string | null>(null);
  const [path, setPath] = useState("");
  const [error, setError] = useState("");

  const apply = useCallback((n: unknown) => {
    if (!isBackupsView(n)) {
      setOld(true);
      return;
    }
    setV(n);
    setPath(n.mirror.path);
  }, []);
  useEffect(() => {
    conn
      .api<unknown>(ROUTE)
      .then(apply)
      .catch((e: Error & { status?: number }) => (e.status === 404 ? setOld(true) : setError(e.message)));
  }, [conn, apply]);

  const run = async (f: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await f();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const saveMirror = (p: string) =>
    run(async () => {
      apply(await conn.api<unknown>(`${ROUTE}/mirror`, { path: p }));
      onMessage(p ? "Pasta extra salva" : "Pasta extra desligada");
    });
  const pick = () =>
    run(async () => {
      const r = await conn.api<{ picked: boolean; path?: string }>("/api/pick-folder", path ? { initial: path } : {});
      if (r.picked && r.path) apply(await conn.api<unknown>(`${ROUTE}/mirror`, { path: r.path }));
    });

  if (old) return <SettingsHint>Atualize o Beth Studio para usar as cópias das configurações.</SettingsHint>;
  if (!v) return <SettingsHint>{error || "Carregando…"}</SettingsHint>;
  const groups = groupBackups(v);
  return (
    <div className="space-y-5">
      <SettingsHint>
        O Studio guarda as 10 últimas versões de cada arquivo e uma por dia durante 30 dias. Antes de restaurar, a versão atual é guardada também.
      </SettingsHint>
      {(error || v.error) && (
        <SettingsPanel className="text-[13px] text-status-err">
          <div role="alert">{error || v.error}</div>
        </SettingsPanel>
      )}
      {groups.length === 0 && <SettingsHint>Ainda não há cópias.</SettingsHint>}
      {groups.map((g) => (
        <div key={g.file}>
          <SettingsSectionLabel>{g.label}</SettingsSectionLabel>
          <SettingsGroup>
            {(all === g.file ? g.versions : g.versions.slice(0, SHORT)).map((x) => (
              <SettingsRow
                key={x.id}
                label={backupWhen(x.at)}
                hint={
                  asking === x.id ? (
                    <span className="block space-y-2 text-text-1">
                      <span className="block">{restoreQuestion(g, x)}</span>
                      {g.note && <span className="block">{g.note}</span>}
                      {g.sensitive && (
                        <span className="flex items-center gap-2">
                          <SettingsSwitch on={sensitiveOk} onChange={setSensitiveOk} label="Entendo que isto troca senhas ou acessos" />
                          Entendo que isto troca senhas ou acessos
                        </span>
                      )}
                    </span>
                  ) : (
                    `${x.summary} · ${formatBytes(x.size)}${x.place === "mirror" ? " · só na pasta extra" : ""}`
                  )
                }
              >
                {asking === x.id ? (
                  <>
                    <SettingsBtn
                      tone="danger"
                      disabled={busy || !canRestore(g, sensitiveOk)}
                      onClick={() =>
                        void run(async () => {
                          const r = await conn.api<{ message: string; view: unknown }>(`${ROUTE}/restore`, restoreBody(g, x, sensitiveOk));
                          setAsking(null);
                          apply(r.view);
                          onMessage(r.message);
                        })
                      }
                    >
                      {g.file === "pane-specs.json" ? "Oferecer" : "Restaurar"}
                    </SettingsBtn>
                    <SettingsBtn disabled={busy} onClick={() => setAsking(null)}>
                      Cancelar
                    </SettingsBtn>
                  </>
                ) : (
                  <SettingsBtn
                    disabled={busy}
                    onClick={() => {
                      setSensitiveOk(false);
                      setAsking(x.id);
                    }}
                  >
                    Restaurar…
                  </SettingsBtn>
                )}
              </SettingsRow>
            ))}
          </SettingsGroup>
          {g.versions.length > SHORT && (
            <div className="mt-2">
              <SettingsBtn onClick={() => setAll(all === g.file ? null : g.file)}>
                {all === g.file ? "Mostrar menos" : `Mostrar todas (${g.versions.length})`}
              </SettingsBtn>
            </div>
          )}
        </div>
      ))}
      <div>
        <SettingsSectionLabel>Segunda cópia em outro disco</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label={v.mirror.path ? <span className="break-all">{v.mirror.path}</span> : "Desligada"}
            hint={
              v.mirror.error ? (
                <span role="alert" className="text-status-err">
                  As cópias nesta pasta pararam: {v.mirror.error}
                </span>
              ) : v.mirror.at ? (
                `Última cópia em ${backupWhen(v.mirror.at)}`
              ) : (
                "Escolha uma pasta de outro disco deste computador."
              )
            }
          >
            <SettingsBtn disabled={busy} onClick={() => void pick()}>
              Escolher…
            </SettingsBtn>
            {v.mirror.path && (
              <SettingsBtn disabled={busy} onClick={() => void saveMirror("")}>
                Desligar
              </SettingsBtn>
            )}
          </SettingsRow>
        </SettingsGroup>
        <div className="mt-2 flex gap-2">
          <input
            value={path}
            placeholder="ou digite o caminho da pasta"
            aria-label="Pasta da segunda cópia"
            className="min-w-0 flex-1 bt-field bg-bg-term px-2 py-1 font-mono text-[12px] text-text-1"
            onChange={(e) => setPath(e.target.value)}
          />
          <SettingsBtn disabled={busy || path.trim() === v.mirror.path} onClick={() => void saveMirror(path.trim())}>
            Salvar
          </SettingsBtn>
        </div>
      </div>
      <SettingsHint>
        Ocupam {formatBytes(v.bytes)} em <span className="break-all font-mono text-[11px]">{v.dir}</span>
      </SettingsHint>
    </div>
  );
}

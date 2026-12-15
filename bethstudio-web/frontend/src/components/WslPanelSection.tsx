import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import {
  STATE_LABEL,
  STATE_TONE,
  actionTitle,
  actionsFor,
  closingTerms,
  confirmText,
  disksMissing,
  disksText,
  limiterText,
  memText,
  reopenLabel,
  riskText,
  swapText,
  uptimeText,
  type WslAction,
  type WslDistro,
  type WslPanelView,
} from "@/lib/wslPanel";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

type Ask = { action: WslAction; distro: string };

/**
 * Configurações → WSL2 (wsl_panel.go): estado de cada distro (desligado,
 * iniciando, ligado, travado) e as ações, só a pedido: iniciar, parar a distro,
 * desligar o WSL e reiniciar. Quem fecha terminais pergunta antes e oferece
 * reabri-los pela restauração do Studio.
 */
export function WslPanelSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [v, setV] = useState<WslPanelView | null>(null);
  const [err, setErr] = useState("");
  const [ask, setAsk] = useState<Ask | null>(null);
  const [reopen, setReopen] = useState(true);
  const [sending, setSending] = useState(false);

  const load = useCallback(
    () =>
      conn
        .api<WslPanelView>("/api/wsl/panel")
        .then((x) => {
          setV(x);
          setErr("");
        })
        .catch((e: Error) => setErr(e.message)),
    [conn],
  );
  const busy = !!v?.busy;
  useEffect(() => {
    void load();
    const t = window.setInterval(() => void load(), busy ? 2000 : 5000);
    return () => window.clearInterval(t);
  }, [load, busy]);

  const act = (a: Ask) => {
    setSending(true);
    conn
      .api<{ message: string }>("/api/wsl/panel/action", { action: a.action, distro: a.distro, reopen })
      .then((r) => onMessage(r.message))
      .catch((e: Error) => setErr(e.message))
      .finally(() => {
        setSending(false);
        setAsk(null);
        void load();
      });
  };

  if (!v) return err ? <SettingsHint className="px-4 pt-4 text-status-err">{err}</SettingsHint> : null;
  if (!v.supported) return <SettingsHint className="px-4 pt-4">O painel do WSL só existe no Windows.</SettingsHint>;
  if (v.distros.length === 0) return <SettingsHint className="px-4 pt-4">Nenhuma distro do WSL instalada neste PC.</SettingsHint>;

  return (
    <div className="space-y-1">
      {v.busy && (
        <SettingsPanel className="mx-4 mt-4 border border-status-warn text-[12px] text-text-1">
          {actionTitle(v.busy.action)}
          {v.busy.distro ? ` (${v.busy.distro})` : ""}: {v.busy.phase}…
        </SettingsPanel>
      )}
      {v.last && !v.busy && (
        <p className={cn("mx-4 mt-4 text-[12px]", v.last.ok ? "text-status-ok" : "text-status-err")}>
          {actionTitle(v.last.action)}
          {v.last.distro ? ` (${v.last.distro})` : ""}: {v.last.message}
        </p>
      )}
      {err && <p className="mx-4 mt-2 text-[12px] text-status-err">{err}</p>}
      {v.distros.map((d) => (
        <DistroCard
          key={d.name}
          d={d}
          view={v}
          disabled={busy || sending}
          ask={ask?.distro === d.name ? ask : null}
          reopen={reopen}
          setReopen={setReopen}
          sending={sending}
          onAsk={(action) => {
            setReopen(true);
            setAsk({ action, distro: d.name });
          }}
          onCancel={() => setAsk(null)}
          onConfirm={() => ask && act(ask)}
        />
      ))}
      <Shortcuts conn={conn} view={v} onMessage={onMessage} reload={load} />
    </div>
  );
}

function DistroCard(p: {
  d: WslDistro;
  view: WslPanelView;
  disabled: boolean;
  ask: Ask | null;
  reopen: boolean;
  setReopen: (b: boolean) => void;
  sending: boolean;
  onAsk: (a: WslAction) => void;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const { d } = p;
  const up = d.state === "ligado";
  const closing = p.ask ? closingTerms(p.view, p.ask.action, d.name) : [];
  const initCmd = d.init_enabled ? d.init_command : undefined;
  const needsInit = p.ask && (p.ask.action === "start" || p.ask.action === "restart");
  return (
    <div className="px-4 pb-2 pt-5">
      <SettingsSectionLabel>
        <span className="inline-flex items-center gap-2">
          <span className={cn("inline-block h-2 w-2 rounded-full", STATE_TONE[d.state])} />
          {d.name}
          {d.default && <span className="font-normal text-text-3">(padrão)</span>}
          <span className="font-normal text-text-2">— {STATE_LABEL[d.state]}</span>
          {up && d.uptime_sec ? <span className="font-normal text-text-3">há {uptimeText(d.uptime_sec)}</span> : null}
        </span>
      </SettingsSectionLabel>
      {d.state === "travado" && (
        <SettingsHint className="mb-2 text-status-err">
          O WSL lista {d.name} como ligada, mas ela não responde{d.error ? `: ${d.error}` : ""}. Reiniciar ou desligar o WSL costuma resolver.
        </SettingsHint>
      )}
      {riskText(d) && (
        <SettingsPanel className="mb-2 border border-status-warn text-[12px] text-text-1">
          <span className="font-medium text-status-warn">Risco de travar</span> (neste boot do WSL): {riskText(d)}. Esses avisos aparecem antes do
          Wsl/Service/E_UNEXPECTED; se o WSL ficar lento ou parar de responder, reinicie-o.
          {(d.risk?.examples ?? []).length > 0 && (
            <span className="mt-1 block font-mono text-[11px] text-text-3">
              {(d.risk?.examples ?? []).map((k, i) => (
                <span key={i} className="block truncate" title={k}>
                  {k}
                </span>
              ))}
            </span>
          )}
        </SettingsPanel>
      )}
      <SettingsGroup>
        {up && <SettingsRow label="Memória" hint={memText(d)} />}
        {up && <SettingsRow label="Swap" hint={swapText(d)} />}
        {up && (
          <SettingsRow
            label="Discos"
            hint={
              <>
                {disksText(d)}
                {disksMissing(d) && <span className="text-status-warn"> O comando de início ({d.init_command}) ainda não montou os discos?</span>}
              </>
            }
          />
        )}
        {up && d.limiter?.installed && (
          <SettingsRow
            label="limite-memoria"
            hint={
              <>
                <span className={d.limiter.active === "active" ? undefined : "text-status-warn"}>{limiterText(d)}</span>
                {(d.limiter.kills ?? []).length > 0 && (
                  <span className="mt-1 block font-mono text-[11px] text-text-3">
                    {[...(d.limiter.kills ?? [])].reverse().map((k, i) => (
                      <span key={i} className="block truncate" title={k}>
                        {k}
                      </span>
                    ))}
                  </span>
                )}
              </>
            }
          />
        )}
        <SettingsRow
          label="Terminais WSL abertos no Studio"
          hint={d.terminals.length === 0 ? "Nenhum." : d.terminals.map((t) => t.title || `#${t.pane}`).join(", ")}
        >
          <span className="text-text-2">{d.terminals.length}</span>
        </SettingsRow>
        <SettingsRow label="Comando de início" hint={initCmd ? `${initCmd} (Configurações → Terminais)` : "Nenhum configurado (Configurações → Terminais)."} />
      </SettingsGroup>
      {p.ask ? (
        <SettingsPanel className="mt-2 space-y-2 border border-status-warn text-[12px] text-text-1">
          <p>{confirmText(p.ask.action, d.name, closing.length, needsInit ? initCmd : undefined)}</p>
          {closing.length > 0 && (
            <label className="flex items-center gap-2">
              <SettingsSwitch on={p.reopen} onChange={p.setReopen} label="Reabrir os terminais" />
              {reopenLabel(p.ask.action, closing.length)}
            </label>
          )}
          <div className="flex gap-2">
            <SettingsBtn tone={p.ask.action === "start" ? "accent" : "danger"} disabled={p.sending} onClick={p.onConfirm}>
              {p.sending ? "Enviando…" : actionTitle(p.ask.action)}
            </SettingsBtn>
            <SettingsBtn disabled={p.sending} onClick={p.onCancel}>
              Cancelar
            </SettingsBtn>
          </div>
        </SettingsPanel>
      ) : (
        <div className="mt-2 flex flex-wrap gap-2">
          {actionsFor(d.state).map((a) => (
            <SettingsBtn key={a} tone={a === "start" ? "accent" : a === "restart" ? "neutral" : "danger"} disabled={p.disabled} onClick={() => p.onAsk(a)}>
              {actionTitle(a)}
            </SettingsBtn>
          ))}
        </div>
      )}
    </div>
  );
}

function Shortcuts({ conn, view, onMessage, reload }: { conn: Connection; view: WslPanelView; onMessage: (m: string) => void; reload: () => void }) {
  const d = view.distros.find((x) => x.state === "ligado" && x.limiter?.installed);
  const [log, setLog] = useState<string | null>(null);
  const [edit, setEdit] = useState(false);
  const [py, setPy] = useState("");
  const [gen, setGen] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const openConfig = () => {
    if (!view.config_path) return;
    conn
      .api("/api/editor/window", { path: view.config_path, edit: true })
      .catch((e: Error) => setMsg({ ok: false, text: `Não abriu o .wslconfig: ${e.message}` }));
  };
  const showLog = () => {
    if (!d) return;
    if (log !== null) return setLog(null);
    conn
      .api<{ text: string }>(`/api/wsl/panel/log?distro=${encodeURIComponent(d.name)}`)
      .then((r) => setLog(r.text || "(vazio)"))
      .catch((e: Error) => setMsg({ ok: false, text: e.message }));
  };
  const startEdit = () => {
    setPy(String(d?.limiter?.python_mb ?? ""));
    setGen(String(d?.limiter?.general_mb ?? ""));
    setEdit(true);
  };
  const saveLimits = () => {
    if (!d) return;
    conn
      .api<{ message: string }>("/api/wsl/panel/limits", { distro: d.name, python_mb: Number(py), general_mb: Number(gen) })
      .then((r) => {
        setMsg({ ok: true, text: r.message });
        onMessage("Salvo");
        setEdit(false);
        reload();
      })
      .catch((e: Error) => setMsg({ ok: false, text: e.message }));
  };

  return (
    <div className="px-4 pb-4 pt-5">
      <SettingsSectionLabel>Atalhos</SettingsSectionLabel>
      <div className="flex flex-wrap gap-2">
        <SettingsBtn disabled={!view.config_path} onClick={openConfig} title={view.config_path}>
          Abrir o .wslconfig
        </SettingsBtn>
        <SettingsBtn disabled={!d} onClick={startEdit} title={d ? `/etc/limite-memoria.conf em ${d.name}` : "Precisa de uma distro ligada com o limite-memoria"}>
          Editar limites do limite-memoria
        </SettingsBtn>
        <SettingsBtn disabled={!d} onClick={showLog}>
          {log !== null ? "Esconder o log" : "Ver o log do limite-memoria"}
        </SettingsBtn>
      </div>
      {edit && d && (
        <SettingsPanel className="mt-2 space-y-2 text-[12px] text-text-1">
          <p>Limites de memória por processo em {d.name}. O serviço reinicia ao gravar; a cópia anterior fica em /etc/limite-memoria.conf.bak-studio.</p>
          <div className="flex flex-wrap items-center gap-3">
            <label className="inline-flex items-center gap-1">
              python
              <input className="w-20 rounded border border-border bg-bg-term px-2 py-0.5 text-right" inputMode="numeric" value={py} onChange={(e) => setPy(e.target.value.replace(/\D/g, ""))} />
              MB
            </label>
            <label className="inline-flex items-center gap-1">
              outros
              <input className="w-20 rounded border border-border bg-bg-term px-2 py-0.5 text-right" inputMode="numeric" value={gen} onChange={(e) => setGen(e.target.value.replace(/\D/g, ""))} />
              MB
            </label>
          </div>
          <div className="flex gap-2">
            <SettingsBtn tone="accent" onClick={saveLimits}>
              Gravar e reiniciar o serviço
            </SettingsBtn>
            <SettingsBtn onClick={() => setEdit(false)}>Cancelar</SettingsBtn>
          </div>
        </SettingsPanel>
      )}
      {log !== null && (
        <pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap rounded border border-border bg-bg-term p-2 font-mono text-[11px] text-text-2">{log}</pre>
      )}
      {msg && <p className={cn("mt-2 text-[12px]", msg.ok ? "text-status-ok" : "text-status-err")}>{msg.text}</p>}
    </div>
  );
}

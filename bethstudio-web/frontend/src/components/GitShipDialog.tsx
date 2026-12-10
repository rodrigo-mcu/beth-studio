import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Bot, ExternalLink, GitPullRequestArrow, Loader2, Wand2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { openExternal } from "@/lib/links";
import { statusLabel, statusMark } from "@/lib/worktree";
import { taskStateSummary, type ShipInfo, type ShipResult } from "@/lib/gitTasks";
import { AppSheet, SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Commit, push e PR com um botão (opção "Tarefas isoladas"): no cartão da
// tarefa (id) ou no painel Mudanças (path, qualquer pasta git).

const field = "w-full rounded border border-border bg-bg-term px-2 py-1 text-[12px] text-text-1 outline-none";

export function GitShipDialog({
  conn,
  target,
  onClose,
  onMessage,
}: {
  conn: Connection;
  target: { id?: string; path?: string };
  onClose: () => void;
  onMessage: (m: string) => void;
}) {
  const [info, setInfo] = useState<ShipInfo | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [msg, setMsg] = useState("");
  const [doCommit, setDoCommit] = useState(true);
  const [doPush, setDoPush] = useState(true);
  const [doPR, setDoPR] = useState(true);
  const [draft, setDraft] = useState(false);
  const [title, setTitle] = useState("");
  const [base, setBase] = useState("");
  const [busy, setBusy] = useState<"ship" | "ask" | null>(null);
  const [waiting, setWaiting] = useState(false);
  const [result, setResult] = useState<ShipResult | null>(null);
  const poll = useRef<number | null>(null);

  const body = { id: target.id, path: target.path };

  useEffect(() => {
    let live = true;
    conn
      .api<ShipInfo>("/api/tasks/ship/info", body)
      .then((i) => {
        if (!live) return;
        setInfo(i);
        setBase(i.base);
        setDoCommit(i.changes.length > 0);
      })
      .catch((e: unknown) => live && setErr(e instanceof Error ? e.message : String(e)));
    return () => {
      live = false;
      if (poll.current) window.clearInterval(poll.current);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conn, target.id, target.path]);

  const askAgent = () => {
    if (!info?.task_id) return;
    setBusy("ask");
    setErr(null);
    conn
      .api("/api/tasks/ask-message", { id: info.task_id })
      .then(() => {
        setWaiting(true);
        const started = Date.now();
        if (poll.current) window.clearInterval(poll.current);
        poll.current = window.setInterval(() => {
          if (Date.now() - started > 180_000) {
            if (poll.current) window.clearInterval(poll.current);
            setWaiting(false);
            setErr("O agente não gravou a mensagem em 3 minutos. Escreva aqui ou use Gerar do diff.");
            return;
          }
          void conn
            .api<{ message: string }>("/api/tasks/agent-message", { id: info.task_id })
            .then((r) => {
              if (!r.message) return;
              if (poll.current) window.clearInterval(poll.current);
              setWaiting(false);
              setMsg(r.message);
            })
            .catch(() => {});
        }, 3000);
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(null));
  };

  const run = () => {
    if (!info) return;
    setBusy("ship");
    setErr(null);
    setResult(null);
    conn
      .api<ShipResult>("/api/tasks/ship", {
        ...body,
        message: msg,
        commit: doCommit && info.changes.length > 0,
        push: doPush,
        pr: doPR,
        title,
        draft,
        base,
      })
      .then((r) => {
        setResult(r);
        onMessage(r.pr_url ? "PR pronto" : r.pushed ? "Enviado" : r.committed ? "Commit feito" : "Pronto");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(null));
  };

  const hasChanges = (info?.changes.length ?? 0) > 0;
  const needsMsg = doCommit && hasChanges;
  const canRun = !!info && !busy && (!needsMsg || msg.trim() !== "") && (needsMsg || doPush || doPR) && info.secrets.length === 0;
  const remoteName = info?.remote ? (info.remote.kind === "github" ? "GitHub" : `Gitea (${info.remote.host})`) : "";

  return (
    <AppSheet
      title={info?.task_name ? `Commit e PR · ${info.task_name}` : "Commit e PR"}
      icon={<GitPullRequestArrow size={15} className="text-accent-text" />}
      onClose={onClose}
      width="lg"
      footer={
        <>
          <div className="flex-1" />
          <SettingsBtn onClick={onClose}>{result ? "Fechar" : "Cancelar"}</SettingsBtn>
          {!result && (
            <SettingsBtn tone="accent" disabled={!canRun} onClick={run}>
              {busy === "ship" && <Loader2 size={13} className="animate-spin" />}
              {[needsMsg && "Commit", doPush && "push", doPR && "PR"].filter(Boolean).join(", ") || "Fazer"}
            </SettingsBtn>
          )}
        </>
      }
    >
      {!info && !err && (
        <div className="flex items-center gap-2 py-2 text-[13px] text-text-2">
          <Loader2 size={14} className="animate-spin" /> Lendo o git…
        </div>
      )}
      {info && (
        <div className="space-y-4 text-[13px]">
          <SettingsHint>
            <span className="font-mono">{info.branch || "(HEAD solto)"}</span> → <span className="font-mono">{base || "?"}</span>
            {remoteName && ` · ${remoteName} ${info.remote!.owner}/${info.remote!.repo}`} · {taskStateSummary(info.state)}
          </SettingsHint>

          <div>
            <SettingsSectionLabel>
              {hasChanges ? `${info.changes.length} arquivo${info.changes.length > 1 ? "s" : ""} mudado${info.changes.length > 1 ? "s" : ""}` : "Nada para commitar"}
            </SettingsSectionLabel>
            {hasChanges && (
              <div className="max-h-40 overflow-auto rounded-md bg-bg-term px-2 py-1 font-mono text-[11px]">
                {info.changes.slice(0, 200).map((c) => (
                  <div key={c.path} className="flex gap-2" title={statusLabel(c.status)}>
                    <span className="w-3 shrink-0 text-text-3">{statusMark(c.status)}</span>
                    <span className="truncate text-text-1">{c.path}</span>
                  </div>
                ))}
                {info.changes.length > 200 && <div className="text-text-3">e mais {info.changes.length - 200}</div>}
              </div>
            )}
          </div>

          {info.secrets.length > 0 && (
            <div className="flex gap-2 rounded-lg bg-status-err/10 px-3 py-2 text-[12px] text-status-err">
              <AlertTriangle size={14} className="mt-0.5 shrink-0" />
              <span>
                Parece segredo e não pode ir para o commit: {info.secrets.join(", ")}. Tire da pasta ou ponha no .gitignore antes.
              </span>
            </div>
          )}

          {hasChanges && (
            <div className="space-y-1.5">
              <SettingsSectionLabel>Mensagem do commit</SettingsSectionLabel>
              <textarea className={`${field} h-24 font-mono`} value={msg} onChange={(e) => setMsg(e.target.value)} placeholder="O que mudou e por quê" />
              <div className="flex flex-wrap gap-2">
                <SettingsBtn onClick={() => setMsg(info.suggested)} title="Monta a mensagem pela lista de arquivos, sem IA">
                  <Wand2 size={13} /> Gerar do diff
                </SettingsBtn>
                {info.agent_pane && info.task_id && (
                  <SettingsBtn disabled={busy !== null || waiting} onClick={askAgent} title="Cola um pedido no terminal do agente da tarefa">
                    {waiting || busy === "ask" ? <Loader2 size={13} className="animate-spin" /> : <Bot size={13} />}
                    {waiting ? "Esperando o agente…" : "O agente escreve"}
                  </SettingsBtn>
                )}
              </div>
            </div>
          )}

          <SettingsGroup>
            {hasChanges && (
              <SettingsRow label="Commit" hint="git add -A e commit. Os ganchos do repositório rodam.">
                <SettingsSwitch on={doCommit} onChange={setDoCommit} label="Commit" />
              </SettingsRow>
            )}
            <SettingsRow label="Push" hint={`git push -u origin ${info.branch || "…"} (nunca com --force)`}>
              <SettingsSwitch on={doPush} onChange={setDoPush} label="Push" />
            </SettingsRow>
            <SettingsRow label="Criar PR" hint={info.remote ? `no ${remoteName}; sem token, mostra o link para criar no site` : "o repositório não tem origin"}>
              <SettingsSwitch on={doPR} onChange={setDoPR} label="Criar PR" disabled={!info.remote} />
            </SettingsRow>
            {doPR && (
              <SettingsRow label="Rascunho (draft)">
                <SettingsSwitch on={draft} onChange={setDraft} label="Rascunho" />
              </SettingsRow>
            )}
          </SettingsGroup>

          {doPR && (
            <div className="flex gap-2">
              <input className={`${field} flex-1`} value={title} onChange={(e) => setTitle(e.target.value)} placeholder="título do PR (vazio = primeira linha da mensagem)" />
              <input className={`${field} w-36 font-mono`} value={base} onChange={(e) => setBase(e.target.value)} placeholder="base" aria-label="Branch base" />
            </div>
          )}

          {result && (
            <div className="space-y-1 rounded-lg bg-bg-card px-3 py-2 text-[12px]">
              {result.committed && <div>Commit {result.committed} feito.</div>}
              {result.pushed && <div>Branch enviada.</div>}
              {result.pr_url && (
                <button type="button" className="inline-flex items-center gap-1 text-accent-text hover:underline" onClick={() => void openExternal(conn, result.pr_url!)}>
                  <ExternalLink size={12} /> {result.pr_existed ? "PR que já existia" : "PR criado"}: {result.pr_url}
                </button>
              )}
              {!result.pr_url && result.compare_url && (
                <button type="button" className="inline-flex items-center gap-1 text-accent-text hover:underline" onClick={() => void openExternal(conn, result.compare_url!)}>
                  <ExternalLink size={12} /> Criar o PR no site
                </button>
              )}
              {result.warnings.map((w) => (
                <div key={w} className="text-status-warn">
                  {w}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
      {err && <div className="mt-3 rounded-lg bg-status-err/10 px-3 py-2 text-[12px] text-status-err">{err}</div>}
    </AppSheet>
  );
}

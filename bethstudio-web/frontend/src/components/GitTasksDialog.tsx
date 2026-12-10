import { useCallback, useEffect, useState } from "react";
import { Archive, FolderGit2, GitBranch, GitPullRequestArrow, Loader2, Plus, RefreshCw, SquareTerminal } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { TASK_AGENTS, archiveRisks, issueNumber, repoSideLabel, taskSlug, taskStateSummary, type GitTask, type TaskGitState, type TasksView } from "@/lib/gitTasks";
import { AppSheet, SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Nova aba > Tarefa isolada: lista das tarefas abertas e o formulário de nova
// tarefa (git worktree + branch beth/… + agente). Só com a opção ligada.

const field = "w-full rounded border border-border bg-bg-term px-2 py-1 text-[12px] text-text-1 outline-none";

type ArchiveAsk = { task: GitTask; state: TaskGitState; deleteBranch: boolean };

export function GitTasksDialog({
  conn,
  onClose,
  onCreated,
  onGoToPane,
  onShip,
  onOpenSettings,
  onMessage,
}: {
  conn: Connection;
  onClose: () => void;
  onCreated: (pane: number, name: string) => void;
  onGoToPane: (pane: number) => void;
  onShip: (taskId: string) => void;
  onOpenSettings: () => void;
  onMessage: (m: string) => void;
}) {
  const [view, setView] = useState<TasksView | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [repoId, setRepoId] = useState("");
  const [name, setName] = useState("");
  const [agent, setAgent] = useState("");
  const [issue, setIssue] = useState("");
  const [prompt, setPrompt] = useState("");
  const [base, setBase] = useState("");
  const [creating, setCreating] = useState(false);
  const [warnings, setWarnings] = useState<string[]>([]);
  const [ask, setAsk] = useState<ArchiveAsk | null>(null);
  const [archiving, setArchiving] = useState<string | null>(null);

  const load = useCallback(() => {
    setLoading(true);
    conn
      .api<TasksView>("/api/tasks")
      .then((v) => {
        setView(v);
        setRepoId((id) => id || v.repos[0]?.id || "");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setLoading(false));
  }, [conn]);
  useEffect(load, [load]);

  const repo = view?.repos.find((r) => r.id === repoId);
  const issueNum = issueNumber(issue);
  const slug = name.trim() ? taskSlug(name) : issueNum ? `issue-${issueNum}-…` : "";

  const create = () => {
    setCreating(true);
    setErr(null);
    setWarnings([]);
    conn
      .api<{ task: GitTask; pane_id: number; warnings: string[] }>("/api/tasks/create", { repo_id: repoId, name, agent, issue, prompt, base })
      .then((r) => {
        if (r.warnings?.length) setWarnings(r.warnings);
        if (r.pane_id) onCreated(r.pane_id, r.task.name);
        onMessage(`Tarefa criada: ${r.task.branch}`);
        setName("");
        setIssue("");
        setPrompt("");
        if (!r.warnings?.length) onClose();
        else load();
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setCreating(false));
  };

  const openTerminal = (t: GitTask) => {
    if (t.state?.pane_open && t.pane) {
      onGoToPane(t.pane);
      return;
    }
    conn
      .api<{ pane_id: number; name: string }>("/api/tasks/open", { id: t.id })
      .then((r) => {
        onCreated(r.pane_id, r.name);
        onClose();
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  };

  // Primeiro sem confirmar: se o que se perde mudou desde que a tela abriu, mostra de novo.
  const archive = async (a: ArchiveAsk) => {
    const t = a.task;
    setArchiving(t.id);
    setErr(null);
    type Resp = { archived: boolean; need_confirm?: boolean; state: TaskGitState; warnings: string[] };
    try {
      let r = await conn.api<Resp>("/api/tasks/archive", { id: t.id, confirm: false, delete_branch: a.deleteBranch });
      if (r.need_confirm) {
        if (archiveRisks(r.state).join("|") !== archiveRisks(a.state).join("|")) {
          setAsk({ ...a, state: r.state });
          setErr("O estado da tarefa mudou: confira o que se perde e confirme de novo.");
          return;
        }
        r = await conn.api<Resp>("/api/tasks/archive", { id: t.id, confirm: true, delete_branch: a.deleteBranch });
      }
      setAsk(null);
      if (r.warnings?.length) setWarnings(r.warnings);
      onMessage(`Tarefa arquivada: ${t.branch}`);
      load();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setArchiving(null);
    }
  };

  const tasks = view?.tasks ?? [];

  return (
    <>
      <AppSheet
        title="Tarefas isoladas"
        icon={<FolderGit2 size={15} className="text-accent-text" />}
        onClose={onClose}
        width="lg"
        footer={
          <>
            <SettingsBtn onClick={onOpenSettings}>Repositórios…</SettingsBtn>
            <SettingsBtn onClick={load} disabled={loading} title="Ler o git de novo">
              <RefreshCw size={13} className={loading ? "animate-spin" : ""} /> Atualizar
            </SettingsBtn>
            <div className="flex-1" />
            <SettingsBtn onClick={onClose}>Fechar</SettingsBtn>
            <SettingsBtn tone="accent" disabled={!repo || creating || (!slug && !issueNum)} onClick={create}>
              {creating ? <Loader2 size={13} className="animate-spin" /> : <Plus size={13} />}
              Criar tarefa
            </SettingsBtn>
          </>
        }
      >
        {!view ? (
          err ? null : (
            <div className="flex items-center gap-2 py-2 text-[13px] text-text-2">
              <Loader2 size={14} className="animate-spin" /> Lendo as tarefas…
            </div>
          )
        ) : (
          <div className="space-y-5 text-[13px]">
            <div className="space-y-2">
              <SettingsSectionLabel>Nova tarefa</SettingsSectionLabel>
              {view.repos.length === 0 ? (
                <SettingsHint>Nenhum repositório configurado. Use Repositórios… para adicionar o primeiro.</SettingsHint>
              ) : (
                <>
                  <div className="flex flex-wrap gap-2">
                    <select className={`${field} !w-56`} value={repoId} onChange={(e) => setRepoId(e.target.value)} aria-label="Repositório">
                      {view.repos.map((r) => (
                        <option key={r.id} value={r.id}>
                          {r.name} · {repoSideLabel(r.shell_id)}
                        </option>
                      ))}
                    </select>
                    <select className={`${field} !w-36`} value={agent} onChange={(e) => setAgent(e.target.value)} aria-label="Agente">
                      <option value="">
                        Padrão ({TASK_AGENTS.find((a) => a.id === repo?.agent)?.label ?? "sem agente"})
                      </option>
                      {TASK_AGENTS.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.label}
                        </option>
                      ))}
                      <option value="none">Só o terminal</option>
                    </select>
                    <input className={`${field} !w-36 font-mono`} value={base} onChange={(e) => setBase(e.target.value)} placeholder={repo?.base || "base: atual"} aria-label="Branch base" />
                  </div>
                  <input className={field} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder="nome da tarefa (ex. Corrigir login)" />
                  <input
                    className={`${field} font-mono`}
                    value={issue}
                    onChange={(e) => setIssue(e.target.value)}
                    placeholder="issue (opcional): link do GitHub/Gitea ou #12 — título e texto vão para o agente"
                  />
                  <textarea className={`${field} h-16`} value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder="primeiro pedido ao agente (opcional)" />
                  {slug && (
                    <SettingsHint>
                      Branch <span className="font-mono">beth/{slug}</span> a partir de <span className="font-mono">{base || repo?.base || "a branch atual"}</span>, pasta{" "}
                      <span className="font-mono">{repo?.worktrees_dir || ".beth-worktrees"}/{slug}</span>.
                    </SettingsHint>
                  )}
                </>
              )}
            </div>

            <div className="space-y-2">
              <SettingsSectionLabel>Tarefas abertas{tasks.length ? ` · ${tasks.length}` : ""}</SettingsSectionLabel>
              {tasks.length === 0 ? (
                <SettingsHint>Nenhuma tarefa aberta.</SettingsHint>
              ) : (
                <SettingsGroup>
                  {tasks.map((t) => (
                    <SettingsRow
                      key={t.id}
                      label={
                        <span className="inline-flex items-center gap-1.5">
                          <GitBranch size={12} className="shrink-0 text-text-3" />
                          {t.name}
                        </span>
                      }
                      hint={
                        <>
                          <span className="font-mono">{t.branch}</span> · {t.repo_name || "?"} · {t.state?.pane_open ? `terminal #${t.pane}` : "sem terminal"} ·{" "}
                          {taskStateSummary(t.state)}
                          {t.issue && ` · issue #${t.issue.number}`}
                        </>
                      }
                    >
                      <SettingsBtn onClick={() => openTerminal(t)} disabled={!t.state?.exists} title={t.state?.pane_open ? "Ir ao terminal" : "Abrir o terminal na pasta da tarefa"}>
                        <SquareTerminal size={13} /> {t.state?.pane_open ? "Ir" : "Abrir"}
                      </SettingsBtn>
                      <SettingsBtn onClick={() => onShip(t.id)} disabled={!t.state?.exists} title="Commit, push e PR">
                        <GitPullRequestArrow size={13} />
                      </SettingsBtn>
                      <SettingsBtn
                        onClick={() => setAsk({ task: t, state: t.state ?? { exists: false, branch: "", upstream: false, ahead: 0, behind: 0, dirty: 0, unpushed: 0, pane_open: false }, deleteBranch: false })}
                        disabled={archiving !== null}
                        title="Arquivar: remove a pasta da tarefa"
                      >
                        {archiving === t.id ? <Loader2 size={13} className="animate-spin" /> : <Archive size={13} />}
                      </SettingsBtn>
                    </SettingsRow>
                  ))}
                </SettingsGroup>
              )}
            </div>
            {warnings.length > 0 && (
              <div className="space-y-1 rounded-lg bg-status-warn/10 px-3 py-2 text-[12px] text-status-warn">
                {warnings.map((w) => (
                  <div key={w}>{w}</div>
                ))}
              </div>
            )}
          </div>
        )}
        {err && <div className="mt-3 rounded-lg bg-status-err/10 px-3 py-2 text-[12px] text-status-err">{err}</div>}
      </AppSheet>
      {ask && (
        <AppSheet
          title={`Arquivar ${ask.task.name}?`}
          icon={<Archive size={15} className="text-accent-text" />}
          onClose={() => setAsk(null)}
          width="sm"
          footer={
            <>
              <div className="flex-1" />
              <SettingsBtn onClick={() => setAsk(null)}>Cancelar</SettingsBtn>
              <SettingsBtn
                tone={archiveRisks(ask.state).length || ask.deleteBranch ? "danger" : "accent"}
                disabled={archiving !== null}
                onClick={() => void archive(ask)}
              >
                {archiving && <Loader2 size={13} className="animate-spin" />}
                Arquivar
              </SettingsBtn>
            </>
          }
        >
          <div className="space-y-3 text-[13px]">
            <SettingsHint>
              Roda o script de limpeza (se houver) e remove a pasta <span className="font-mono">{ask.task.path}</span> (git worktree remove).
            </SettingsHint>
            {archiveRisks(ask.state).length > 0 ? (
              <div className="space-y-1 rounded-lg bg-status-err/10 px-3 py-2 text-[12px] text-status-err">
                <div className="font-semibold">Atenção, isto se perde:</div>
                {archiveRisks(ask.state).map((r) => (
                  <div key={r}>• {r}</div>
                ))}
              </div>
            ) : (
              <SettingsHint>Sem mudanças pendentes nem commits por enviar.</SettingsHint>
            )}
            <SettingsGroup>
              <SettingsRow label={`Apagar também a branch ${ask.task.branch}`}>
                <SettingsSwitch on={ask.deleteBranch} onChange={(v) => setAsk({ ...ask, deleteBranch: v })} label="Apagar a branch" />
              </SettingsRow>
            </SettingsGroup>
          </div>
        </AppSheet>
      )}
    </>
  );
}

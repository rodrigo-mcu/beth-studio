import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { isRemote } from "@/lib/remote";
import { TASK_AGENTS, linesToList, repoSideLabel, type TaskRepo, type TasksView } from "@/lib/gitTasks";
import { announceTasksChanged } from "@/lib/useGitTasks";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Sessões e processos > Tarefas isoladas (git worktree). Desligada por padrão.

const field = "rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px] text-text-1 outline-none";

const emptyRepo = (shell: string): TaskRepo => ({ id: "", name: "", shell_id: shell, path: "", copy: [], setup: "", cleanup: "", agent: "claude", base: "" });

export function GitTasksSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<TasksView | null>(null);
  const [draft, setDraft] = useState<TaskRepo | null>(null);
  const [copyText, setCopyText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const remote = isRemote();

  const load = useCallback(() => {
    conn
      .api<TasksView>("/api/tasks?light=1")
      .then(setView)
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, [conn]);
  useEffect(load, [load]);

  const save = (enabled: boolean, repos: TaskRepo[], msg: string) => {
    setBusy(true);
    setErr(null);
    return conn
      .api<{ enabled: boolean; repos: TaskRepo[] }>("/api/tasks/config", { enabled, repos })
      .then((r) => {
        setView((v) => (v ? { ...v, enabled: r.enabled, repos: r.repos ?? [] } : v));
        announceTasksChanged();
        onMessage(msg);
        return true;
      })
      .catch((e: unknown) => {
        setErr(e instanceof Error ? e.message : String(e));
        return false;
      })
      .finally(() => setBusy(false));
  };

  if (!view) {
    return (
      <>
        <SettingsSectionLabel>Tarefas isoladas (git worktree)</SettingsSectionLabel>
        {err ? <SettingsHint className="text-status-err">{err}</SettingsHint> : <SettingsHint>Carregando…</SettingsHint>}
      </>
    );
  }
  const shells = view.shells ?? [];
  const firstShell = shells.find((s) => s.id.startsWith("wsl."))?.id ?? shells[0]?.id ?? "powershell";

  const edit = (r: TaskRepo) => {
    setDraft({ ...r });
    setCopyText((r.copy ?? []).join("\n"));
  };

  const commitDraft = () => {
    if (!draft) return;
    const item: TaskRepo = { ...draft, copy: linesToList(copyText) };
    const repos = draft.id ? view.repos.map((r) => (r.id === draft.id ? item : r)) : [...view.repos, item];
    void save(view.enabled, repos, "Repositório salvo").then((ok) => ok && setDraft(null));
  };

  return (
    <div className="space-y-2 text-[13px] text-text-1">
      <SettingsSectionLabel>Tarefas isoladas (git worktree)</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Tarefas isoladas em git worktree"
          hint="Nova aba > Tarefa isolada: cada tarefa ganha uma pasta e uma branch beth/… só dela, com o agente já aberto. Também liga Commit e PR no painel Mudanças."
        >
          <SettingsSwitch
            on={view.enabled}
            disabled={busy || remote}
            onChange={(next) => void save(next, view.repos, next ? "Tarefas isoladas ligadas" : "Tarefas isoladas desligadas")}
            label="Tarefas isoladas em git worktree"
          />
        </SettingsRow>
      </SettingsGroup>
      {remote && <SettingsHint>Os repositórios e scripts só se configuram no PC.</SettingsHint>}
      {view.enabled && (
        <>
          <SettingsHint>
            A pasta da tarefa fica em <code className="font-mono">&lt;repo&gt;/.beth-worktrees/&lt;nome&gt;</code> (ignorada só neste clone, pelo{" "}
            <code className="font-mono">.git/info/exclude</code>) ou na pasta que você escolher. Repositório de terminal WSL: o git roda dentro do WSL. Os arquivos
            a copiar só são copiados se o git os ignora (ex. <code className="font-mono">.env</code>). Os scripts rodam na pasta da tarefa: preparação depois de
            criar, limpeza antes de arquivar. Esta lista fica neste PC, não no repositório.
          </SettingsHint>
          {view.repos.length > 0 && (
            <SettingsGroup>
              {view.repos.map((r) => (
                <SettingsRow key={r.id} label={r.name} hint={`${repoSideLabel(r.shell_id)} · ${r.path}`}>
                  <SettingsBtn disabled={busy || remote} onClick={() => edit(r)}>
                    Editar
                  </SettingsBtn>
                  <SettingsBtn
                    disabled={busy || remote}
                    onClick={() => void save(view.enabled, view.repos.filter((x) => x.id !== r.id), "Repositório tirado da lista (as tarefas ficam)")}
                  >
                    Tirar
                  </SettingsBtn>
                </SettingsRow>
              ))}
            </SettingsGroup>
          )}
          {!draft && !remote && (
            <SettingsBtn onClick={() => edit(emptyRepo(firstShell))}>Adicionar repositório…</SettingsBtn>
          )}
          {draft && (
            <SettingsPanel className="space-y-2">
              <div className="flex flex-wrap gap-2">
                <input className={`${field} w-40`} placeholder="nome" value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
                <select className={`${field} w-48`} value={draft.shell_id} onChange={(e) => setDraft({ ...draft, shell_id: e.target.value })} aria-label="Terminal">
                  {shells.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.label}
                    </option>
                  ))}
                </select>
                <select
                  className={`${field} w-32`}
                  value={draft.agent || "none"}
                  onChange={(e) => setDraft({ ...draft, agent: e.target.value === "none" ? "" : e.target.value })}
                  aria-label="Agente padrão"
                >
                  {TASK_AGENTS.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.label}
                    </option>
                  ))}
                  <option value="none">Sem agente</option>
                </select>
              </div>
              <input
                className={`${field} w-full`}
                placeholder={draft.shell_id.startsWith("wsl.") ? "pasta do repositório: /home/…/projeto" : "pasta do repositório: C:\\…\\projeto"}
                spellCheck={false}
                value={draft.path}
                onChange={(e) => setDraft({ ...draft, path: e.target.value })}
              />
              <div className="flex flex-wrap gap-2">
                <input
                  className={`${field} min-w-0 flex-1`}
                  placeholder="pasta das tarefas (vazio = <repo>/.beth-worktrees)"
                  spellCheck={false}
                  value={draft.worktrees_dir ?? ""}
                  onChange={(e) => setDraft({ ...draft, worktrees_dir: e.target.value })}
                />
                <input
                  className={`${field} w-40`}
                  placeholder="base (vazio = atual)"
                  spellCheck={false}
                  value={draft.base ?? ""}
                  onChange={(e) => setDraft({ ...draft, base: e.target.value })}
                />
              </div>
              <textarea
                className={`${field} h-14 w-full`}
                placeholder={"arquivos ignorados a copiar, um por linha (ex. .env)"}
                spellCheck={false}
                value={copyText}
                onChange={(e) => setCopyText(e.target.value)}
              />
              <textarea
                className={`${field} h-14 w-full`}
                placeholder={"script de preparação (opcional), ex. npm install"}
                spellCheck={false}
                value={draft.setup ?? ""}
                onChange={(e) => setDraft({ ...draft, setup: e.target.value })}
              />
              <textarea
                className={`${field} h-14 w-full`}
                placeholder={"script de limpeza ao arquivar (opcional)"}
                spellCheck={false}
                value={draft.cleanup ?? ""}
                onChange={(e) => setDraft({ ...draft, cleanup: e.target.value })}
              />
              <div className="flex gap-2">
                <SettingsBtn tone="accent" disabled={busy || !draft.path.trim()} onClick={commitDraft}>
                  Salvar repositório
                </SettingsBtn>
                <SettingsBtn disabled={busy} onClick={() => setDraft(null)}>
                  Cancelar
                </SettingsBtn>
              </div>
            </SettingsPanel>
          )}
        </>
      )}
      {err && <div className="text-status-err">{err}</div>}
    </div>
  );
}

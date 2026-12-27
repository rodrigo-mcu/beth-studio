import { isRemote } from "@/lib/remote";
import { FolderBrowser } from "./FolderBrowser";
import { useEffect, useState } from "react";
import { AppWindow, Bot, Box, FolderGit2, UserCog, UserRound, ShieldAlert, Cable, FileText, FolderOpen, Globe, Loader2, PanelTop, Server, SquareArrowOutUpRight, SquareTerminal, Terminal, TerminalSquare } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo, ShellInfo } from "@/lib/types";
import { cwdFromPickedFolder, explorerStart, shellKind, spawnCwd, type ShellKind } from "@/lib/agents";
import { paneLabel } from "@/lib/panes";
import { isMacOS } from "@/lib/windowFrame";
import { displayName, isAgentTool, type AgentTool } from "@/lib/paneIdentity";
import { ToolIcon } from "./ToolIcon";
import { showPapelPicker } from "@/lib/papeis";
import { papelCommand, usePapeis } from "@/lib/usePapeis";
import { useClaudeAccountTerminalPref } from "@/lib/claudeAccountsPref";
import type { ClaudeAccountsResp, ClaudeStoredAccount } from "@/lib/claudeAccounts";
import type { ToolKind } from "./SshScreen";
import {
  AppSheet,
  SettingsBtn,
  SettingsChoice,
  SettingsGroup,
  SettingsHint,
  SettingsRow,
  SettingsSectionLabel,
  SettingsSwitch,
} from "./settings/SettingsUI";

export const SHELL_ICON: Record<ShellKind, typeof Terminal> = {
  powershell: TerminalSquare,
  cmd: SquareTerminal,
  wsl: Terminal,
  container: Box,
  gitbash: Terminal,
  ssh: Globe,
  log: FileText,
  other: Terminal,
};

export const KIND_LABEL: Record<ShellKind, string> = {
  powershell: "PowerShell",
  cmd: "Prompt de comando",
  wsl: "WSL / Linux",
  container: "Apple Container",
  gitbash: "Git Bash",
  ssh: "Remoto",
  log: "Log",
  other: "Terminal",
};

export interface InstalledAgent {
  id: string;
  name: string;
  command: string;
  path: string;
}

export type SpawnCreatedOpts = {
  detach?: boolean;
  agentCmd?: string;
  agentName?: string;
};

interface Props {
  conn: Connection;
  shells: ShellInfo[] | null;
  focused: PaneInfo | undefined;
  readOnly: boolean;
  onEmptyTab: () => void;
  /** abre a página de início (restaurar abas) mesmo com abas abertas */
  onStartPage?: () => void;
  /** abre a aba Início (estatísticas e o que está rodando) */
  onHome?: () => void;
  onCreated: (pane: number, tabName: string, opts?: SpawnCreatedOpts) => void;
  onOpenTools: (kind: ToolKind) => void;
  /** "Tarefa isolada…" (só com a opção ligada em Configurações) */
  onOpenGitTasks?: () => void;
  onClose: () => void;
}

/** "Novo terminal": escolhe o shell e cria o terminal no host (patch 0176). */
export function NewTerminalDialog({ conn, shells, focused, readOnly, onEmptyTab, onStartPage, onHome, onCreated, onOpenTools, onOpenGitTasks, onClose }: Props) {
  const [shell, setShell] = useState<ShellInfo | null>(null);
  const [cwd, setCwd] = useState("");
  const [cwdTouched, setCwdTouched] = useState(false);
  // Sempre dá para abrir como guia nesta janela — não depende de ter terminal em foco.
  const [where, setWhere] = useState<"focused" | "new">("focused");
  const [name, setName] = useState("");
  const [nameTouched, setNameTouched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const [inPage, setInPage] = useState(false);
  // "Como administrador" (admin_shell_windows.go): só PowerShell e cmd, no PC com Windows.
  const [admin, setAdmin] = useState(false);
  const canAdmin = !!shell && !isRemote() && !isMacOS() && (shellKind(shell.id) === "powershell" || shell.id === "cmd");
  const asAdmin = admin && canAdmin;
  const [error, setError] = useState<string | null>(null);
  const [agents, setAgents] = useState<InstalledAgent[] | null>(null);
  const [agent, setAgent] = useState<InstalledAgent | null>(null);
  // Papéis de agentes (papeis.go): só com a chave ligada em Configurações.
  const papeis = usePapeis(conn, readOnly);
  const [role, setRole] = useState("");
  const pickRole = showPapelPicker(papeis, agent?.command);
  // "Abrir o Claude com uma conta guardada" (opção em Provedores de IA, desligada por padrão)
  const acctPref = useClaudeAccountTerminalPref();
  const canAcct = acctPref && !readOnly && !!shell && !asAdmin && !isRemote() && !isMacOS() && agent?.id === "claude" && (shellKind(shell.id) === "powershell" || shell.id === "cmd");
  const [claudeAccts, setClaudeAccts] = useState<ClaudeStoredAccount[] | null>(null);
  const [claudeAcct, setClaudeAcct] = useState("");
  useEffect(() => {
    if (!canAcct || claudeAccts !== null) return;
    conn
      .api<ClaudeAccountsResp>("/api/claude-accounts")
      .then((r) => setClaudeAccts(r.accounts))
      .catch(() => setClaudeAccts([]));
  }, [canAcct, claudeAccts, conn]);
  const useAcct = canAcct && claudeAcct !== "" && !!claudeAccts?.some((a) => a.id === claudeAcct);

  useEffect(() => {
    if (!readOnly) conn.requestShells();
  }, [conn, readOnly]);

  useEffect(() => {
    if (readOnly) return;
    conn
      .api<{ agents: InstalledAgent[] }>("/api/agents/installed")
      .then((r) => setAgents(r.agents ?? []))
      .catch(() => setAgents([]));
  }, [conn, readOnly]);

  const pick = (s: ShellInfo) => {
    setShell(s);
    if (!nameTouched && !agent) setName(s.label);
    if (!cwdTouched) setCwd(focused ? spawnCwd(focused.cwd, s.id) : "");
  };

  const pickAgent = (a: InstalledAgent | null) => {
    setAgent(a);
    if (a && !nameTouched) setName(a.name);
    if (!a && shell && !nameTouched) setName(shell.label);
  };

  const browse = () => {
    if (!shell || picking) return;
    if (isRemote()) {
      setInPage(true);
      return;
    }
    setPicking(true);
    setError(null);
    const initial = explorerStart(cwd);
    const shellId = shell.id;
    conn
      .api<{ picked: boolean; path?: string }>("/api/pick-folder", initial ? { initial } : {})
      .then((r) => {
        if (r.picked && r.path) {
          setCwd(cwdFromPickedFolder(r.path, shellId));
          setCwdTouched(true);
        }
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setPicking(false));
  };

  const create = async () => {
    if (!shell) return;
    setBusy(true);
    setError(null);
    let adminCmd: string | undefined;
    if (asAdmin) {
      try {
        adminCmd = (await conn.api<{ cmd: string }>(`/api/admin-shell?shell=${encodeURIComponent(shell.id)}`)).cmd;
      } catch (e) {
        setBusy(false);
        setError((e as Error).message);
        return;
      }
    }
    let agentCmd = agent?.command;
    if (useAcct) {
      try {
        agentCmd = (await conn.api<{ cmd: string }>(`/api/claude-accounts/terminal?id=${encodeURIComponent(claudeAcct)}&shell=${encodeURIComponent(shell.id)}`)).cmd;
      } catch (e) {
        setBusy(false);
        setError((e as Error).message);
        return;
      }
    } else if (agentCmd && !adminCmd && papeis?.enabled) agentCmd = await papelCommand(conn, agentCmd, pickRole ? role : "", cwd.trim(), shell.id);
    // Janela nova: nasce na mux do foco (se houver) e o Studio abre a janela destacada.
    const windowId = focused?.window_id;
    conn
      .spawn({
        shell_id: shell.id,
        window_id: where === "focused" || where === "new" ? windowId : undefined,
        cwd: cwd.trim() || undefined,
      })
      .then((ev) => {
        const tab =
          nameTouched && name.trim() && name.trim() !== shell.label
            ? name.trim()
            : adminCmd
              ? `${shell.label} (administrador)`
              : agent
                ? agent.name
                : "";
        onCreated(ev.pane_id, tab, {
          detach: where === "new",
          agentCmd: adminCmd ?? agentCmd,
          agentName: adminCmd ? undefined : agent?.name,
        });
        onClose();
      })
      .catch((e: Error) => {
        setBusy(false);
        setError(e.message);
      });
  };

  return (
    <>
      <AppSheet
        title="Nova aba"
        icon={<TerminalSquare size={15} className="text-accent-text" />}
        onClose={onClose}
        width="md"
        footer={
          <>
            <SettingsBtn
              onClick={() => {
                onEmptyTab();
                onClose();
              }}
              title="Cria uma aba do web sem terminal"
            >
              Aba vazia
            </SettingsBtn>
            {onStartPage && (
              <SettingsBtn
                onClick={() => {
                  onStartPage();
                  onClose();
                }}
                title="Restaura abas de antes e abre terminais soltos, sem fechar as abas de agora"
              >
                Página de início / restaurar abas
              </SettingsBtn>
            )}
            {onHome && (
              <SettingsBtn
                onClick={() => {
                  onHome();
                  onClose();
                }}
                title="Aba Início: o PC, o WSL, terminais, agentes, avisos e uso de IA"
              >
                Início
              </SettingsBtn>
            )}
            <div className="flex-1" />
            <SettingsBtn onClick={onClose}>Cancelar</SettingsBtn>
            {!readOnly && (
              <SettingsBtn tone="accent" disabled={!shell || busy} onClick={() => void create()}>
                {busy && <Loader2 size={13} className="animate-spin" />}
                {agent ? `Abrir ${agent.name}` : "Criar terminal"}
              </SettingsBtn>
            )}
          </>
        }
      >
        {readOnly ? (
          <SettingsHint>Modo somente leitura: criar terminais está desligado.</SettingsHint>
        ) : (
          <div className="space-y-5">
            <div>
              <SettingsSectionLabel>Novo terminal no Beth Studio</SettingsSectionLabel>
              {!shells && (
                <div className="flex items-center gap-2 py-2 text-[13px] text-text-2">
                  <Loader2 size={14} className="animate-spin" /> Buscando tipos de terminal…
                </div>
              )}
              <div className="bt-settings-choice-grid">
                {(shells ?? []).map((s) => {
                  const k = shellKind(s.id);
                  const Icon = SHELL_ICON[k];
                  return (
                    <SettingsChoice
                      key={s.id}
                      on={shell?.id === s.id}
                      onClick={() => pick(s)}
                      icon={<Icon size={16} />}
                      title={s.label}
                      sub={KIND_LABEL[k]}
                    />
                  );
                })}
                <SettingsChoice
                  on={false}
                  onClick={() => {
                    onClose();
                    onOpenTools("ssh");
                  }}
                  icon={<Server size={16} />}
                  title="SSH…"
                  sub="Host remoto / SFTP"
                />
                <SettingsChoice
                  on={false}
                  onClick={() => {
                    onClose();
                    onOpenTools("serial");
                  }}
                  icon={<Cable size={16} />}
                  title="Serial…"
                  sub="Porta COM"
                />
                {onOpenGitTasks && (
                  <SettingsChoice
                    on={false}
                    onClick={() => {
                      onClose();
                      onOpenGitTasks();
                    }}
                    icon={<FolderGit2 size={16} />}
                    title="Tarefa isolada…"
                    sub="git worktree + agente"
                  />
                )}
              </div>
            </div>

            {canAdmin && (
              <div>
                <SettingsSectionLabel>
                  <span className="inline-flex items-center gap-1.5">
                    <ShieldAlert size={13} /> Administrador
                  </span>
                </SettingsSectionLabel>
                <SettingsGroup>
                  <SettingsRow
                    label="Abrir como administrador"
                    hint="O Windows pede a permissão (UAC). Só este terminal fica com privilégio de administrador; o Beth Studio continua sem. Ao sair do shell, a aba fecha."
                  >
                    <SettingsSwitch on={admin} onChange={setAdmin} label="Abrir como administrador" />
                  </SettingsRow>
                </SettingsGroup>
              </div>
            )}

            {shell && !asAdmin && agents && agents.length > 0 && (
              <div>
                <SettingsSectionLabel>
                  <span className="inline-flex items-center gap-1.5">
                    <Bot size={13} /> Agente (opcional)
                  </span>
                </SettingsSectionLabel>
                <div className="bt-settings-choice-grid">
                  <SettingsChoice
                    on={agent === null}
                    onClick={() => pickAgent(null)}
                    icon={<Terminal size={16} />}
                    title="Só o terminal"
                    sub="sem iniciar agente"
                  />
                  {agents.map((a) => {
                    const tool = isAgentTool(a.id) ? (a.id as AgentTool) : null;
                    return (
                      <SettingsChoice
                        key={a.id}
                        on={agent?.id === a.id}
                        onClick={() => pickAgent(a)}
                        icon={tool ? <ToolIcon tool={tool} size={16} /> : <Bot size={16} />}
                        title={tool ? displayName(tool) : a.name}
                        sub={a.command}
                      />
                    );
                  })}
                </div>
              </div>
            )}

            {canAcct && claudeAccts && claudeAccts.length > 0 && (
              <div>
                <SettingsSectionLabel>
                  <span className="inline-flex items-center gap-1.5">
                    <UserRound size={13} /> Conta do Claude
                  </span>
                </SettingsSectionLabel>
                <div className="bt-settings-choice-grid">
                  <SettingsChoice on={claudeAcct === ""} onClick={() => setClaudeAcct("")} icon={<UserRound size={16} />} title="Login deste PC" sub="a conta do Claude Code" />
                  {claudeAccts.map((a) => (
                    <SettingsChoice key={a.id} on={claudeAcct === a.id} onClick={() => setClaudeAcct(a.id)} icon={<UserRound size={16} />} title={a.nick} sub="guardada no Studio" />
                  ))}
                </div>
              </div>
            )}

            {shell && !asAdmin && !useAcct && pickRole && papeis && (
              <div>
                <SettingsSectionLabel>
                  <span className="inline-flex items-center gap-1.5">
                    <UserCog size={13} /> Papel (opcional)
                  </span>
                </SettingsSectionLabel>
                <div className="bt-settings-choice-grid">
                  <SettingsChoice on={role === ""} onClick={() => setRole("")} icon={<Bot size={16} />} title="Sem papel" sub="só as instruções do repositório" />
                  {papeis.papeis.map((p) => (
                    <SettingsChoice
                      key={p.id}
                      on={role === p.id}
                      onClick={() => setRole(p.id)}
                      icon={<UserCog size={16} />}
                      title={p.name}
                      sub={p.instructions.length > 60 ? p.instructions.slice(0, 57) + "…" : p.instructions}
                    />
                  ))}
                </div>
              </div>
            )}

            {shell && agents === null && (
              <div className="flex items-center gap-2 py-1 text-[12px] text-text-2">
                <Loader2 size={13} className="animate-spin" /> Procurando agentes instalados…
              </div>
            )}

            {shell && (
              <>
                <div>
                  <SettingsSectionLabel>
                    <span className="inline-flex items-center gap-1.5">
                      <FolderOpen size={13} /> Pasta inicial
                    </span>
                  </SettingsSectionLabel>
                  <SettingsGroup>
                    <div className="flex gap-2 px-3 py-2.5">
                      <input
                        value={cwd}
                        maxLength={1024}
                        onChange={(e) => {
                          setCwd(e.target.value);
                          setCwdTouched(true);
                        }}
                        placeholder={
                          shellKind(shell.id) === "wsl" || shellKind(shell.id) === "container"
                            ? "/home/…"
                            : isMacOS()
                              ? "/Users/…"
                              : "C:\\…"
                        }
                        className="h-8 min-w-0 flex-1 bt-field bg-bg-term px-2 font-mono text-[12px] text-text-1 outline-none"
                      />
                      <SettingsBtn title="Escolher a pasta" disabled={picking} onClick={browse}>
                        {picking ? <Loader2 size={13} className="animate-spin" /> : <FolderOpen size={13} />}
                        Procurar…
                      </SettingsBtn>
                    </div>
                  </SettingsGroup>
                </div>

                <div>
                  <SettingsSectionLabel>
                    <span className="inline-flex items-center gap-1.5">
                      <AppWindow size={13} /> Onde abrir
                    </span>
                  </SettingsSectionLabel>
                  <SettingsHint>
                    Escolha se o terminal entra como guia nesta janela ou numa janela só dele.
                  </SettingsHint>
                  <div className="bt-settings-choice-grid bt-settings-choice-grid--where">
                    <SettingsChoice
                      on={where === "focused"}
                      onClick={() => setWhere("focused")}
                      icon={<PanelTop size={18} strokeWidth={1.75} />}
                      title="Nova guia"
                      sub={
                        focused
                          ? `nesta janela · junto de “${paneLabel(focused)}”`
                          : "nesta janela do Studio"
                      }
                    />
                    <SettingsChoice
                      on={where === "new"}
                      onClick={() => setWhere("new")}
                      icon={<SquareArrowOutUpRight size={18} strokeWidth={1.75} />}
                      title="Janela separada"
                      sub="abre fora, destacada do Studio"
                    />
                  </div>
                </div>

                <div>
                  <SettingsSectionLabel>Nome da aba</SettingsSectionLabel>
                  <SettingsGroup>
                    <SettingsRow label="Título no web">
                      <input
                        value={name}
                        maxLength={60}
                        onChange={(e) => {
                          setName(e.target.value);
                          setNameTouched(true);
                        }}
                        className="h-8 w-44 bt-field bg-bg-term px-2 text-[13px] text-text-1 outline-none"
                      />
                    </SettingsRow>
                  </SettingsGroup>
                </div>
              </>
            )}

            {error && <div className="rounded-lg bg-status-err/10 px-3 py-2 text-[12px] text-status-err">Não foi possível criar: {error}</div>}
          </div>
        )}
      </AppSheet>
      {inPage && shell && (
        <FolderBrowser
          conn={conn}
          mode="folder"
          initial={explorerStart(cwd)}
          onClose={() => setInPage(false)}
          onPick={(p) => {
            setCwd(cwdFromPickedFolder(p, shell.id));
            setCwdTouched(true);
            setInPage(false);
          }}
        />
      )}
    </>
  );
}

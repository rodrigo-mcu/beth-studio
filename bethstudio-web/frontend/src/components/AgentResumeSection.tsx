import { useCallback, useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { SideBadge, stateAfter, type SideState } from "./SideStatus";
import type { AgentResumeView, ResumeMode } from "@/lib/agentResume";
import type { AgentProcSettings } from "@/lib/agentProcs";
import { isMacOS } from "@/lib/windowFrame";
import {
  SettingsBtn,
  SettingsChoice,
  SettingsGroup,
  SettingsHint,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
  SettingsSwitch,
} from "./settings/SettingsUI";

// Configurações > Retomar sessões (agent_resume.go).

interface SetupResult {
  ok: boolean;
  output: string;
  error?: string;
}

const MODES: { id: ResumeMode; label: string; hint: string }[] = [
  { id: "ask", label: "Perguntar", hint: "Depois da restauração, uma faixa mostra os terminais que tinham Claude, com Retomar." },
  { id: "auto", label: "Retomar sozinho", hint: "As sessões que estavam abertas voltam sozinhas; as que você tinha encerrado ficam na faixa." },
  { id: "off", label: "Não oferecer", hint: "Os terminais voltam sem o Claude, como antes." },
];

function HookCard(p: { title: string; state: SideState; busy: boolean; result: SetupResult | null; onRun: (a: "add" | "remove" | "check") => void; children?: React.ReactNode }) {
  return (
    <SettingsPanel className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex-1 text-[13px] font-semibold text-text-1">{p.title}</div>
        <SideBadge state={p.state} />
        {p.children}
      </div>
      <div className="flex flex-wrap gap-2">
        <SettingsBtn tone="accent" disabled={p.busy} onClick={() => p.onRun("add")}>
          {p.busy ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
          Ligar
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("check")}>
          Verificar
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("remove")}>
          Desligar
        </SettingsBtn>
      </div>
      {p.result && (
        <div className={cn("whitespace-pre-wrap break-words rounded bg-bg-term p-2 font-mono text-[11px]", p.result.ok ? "text-status-ok" : "text-text-2")}>
          {p.result.error ? <span className="text-status-err">{p.result.error}</span> : p.result.output}
        </div>
      )}
    </SettingsPanel>
  );
}

function FaseSection({ conn, distro, distros }: { conn: Connection; distro: string; distros: string[] }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [results, setResults] = useState<Record<string, SetupResult>>({});
  const [st, setSt] = useState<Record<string, SideState>>({});

  const run = (tool: "claude" | "codex", target: "windows" | "wsl", action: "add" | "remove" | "check") => {
    const key = `${tool}:${target}${target === "wsl" ? ":" + distro : ""}`;
    if (action !== "check") setBusy(key);
    if (action === "check") setSt((m) => ({ ...m, [key]: "checking" }));
    conn
      .api<SetupResult>("/api/agent-phase/setup", { tool, target, distro, action })
      .then((r) => {
        if (action !== "check") setResults((m) => ({ ...m, [key]: r }));
        setSt((m) => ({ ...m, [key]: stateAfter(action, r.ok, r.error) }));
      })
      .catch((e: unknown) => {
        const error = e instanceof Error ? e.message : String(e);
        setResults((m) => ({ ...m, [key]: { ok: false, output: "", error } }));
        setSt((m) => ({ ...m, [key]: "error" }));
      })
      .finally(() => setBusy(null));
  };

  useEffect(() => {
    let gone = false;
    const check = (tool: "claude" | "codex", target: "windows" | "wsl") => {
      const key = `${tool}:${target}${target === "wsl" ? ":" + distro : ""}`;
      setSt((m) => ({ ...m, [key]: "checking" }));
      conn
        .api<SetupResult>("/api/agent-phase/setup", { tool, target, distro, action: "check" })
        .then((r) => {
          if (!gone) setSt((m) => ({ ...m, [key]: stateAfter("check", r.ok, r.error) }));
        })
        .catch(() => {
          if (!gone) setSt((m) => ({ ...m, [key]: "error" }));
        });
    };
    (["claude", "codex"] as const).forEach((tool) => check(tool, "windows"));
    if (!isMacOS() && distro) {
      conn
        .api<{ running: string[] }>("/api/wsl/running")
        .then((r) => {
          if (gone) return;
          if (!r.running.includes(distro)) {
            (["claude", "codex"] as const).forEach((tool) => setSt((m) => ({ ...m, [`${tool}:wsl:${distro}`]: "stopped" })));
            return;
          }
          (["claude", "codex"] as const).forEach((tool) => check(tool, "wsl"));
        })
        .catch(() => undefined);
    }
    return () => {
      gone = true;
    };
  }, [conn, distro]);

  const card = (tool: "claude" | "codex", title: string, target: "windows" | "wsl") => {
    const key = `${tool}:${target}${target === "wsl" ? ":" + distro : ""}`;
    return <HookCard title={title} state={st[key] ?? null} busy={busy === key} result={results[key] ?? null} onRun={(a) => run(tool, target, a)} />;
  };

  return (
    <div className="space-y-2">
      <SettingsSectionLabel>Estado do agente pelo gancho</SettingsSectionLabel>
      <SettingsHint>
        Ligado, o Claude e o Codex avisam se estão trabalhando, esperando você ou prontos. A fila, a pausa e a lista lateral usam esse aviso quando ele é recente. Sem
        aviso, continua valendo o que aparece na tela. Nada é gravado até você ligar, e vale para as sessões abertas depois. O Codex pede para confiar no gancho na
        primeira vez (/hooks).
      </SettingsHint>
      {isMacOS() ? (
        <>
          {card("claude", "Claude no macOS", "windows")}
          {card("codex", "Codex no macOS", "windows")}
        </>
      ) : (
        <>
          {card("claude", "Claude no Windows", "windows")}
          {card("codex", "Codex no Windows", "windows")}
          {distros.length > 0 ? (
            <>
              {card("claude", "Claude no WSL", "wsl")}
              {card("codex", "Codex no WSL", "wsl")}
            </>
          ) : (
            <SettingsHint>Nenhuma distro do WSL encontrada.</SettingsHint>
          )}
        </>
      )}
    </div>
  );
}

export function AgentResumeSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<AgentResumeView | null>(null);
  const [command, setCommand] = useState("");
  const [distro, setDistro] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [results, setResults] = useState<Record<string, SetupResult>>({});
  const [st, setSt] = useState<Record<string, SideState>>({});
  const [err, setErr] = useState<string | null>(null);
  const [procs, setProcs] = useState<AgentProcSettings | null>(null);
  const [minutes, setMinutes] = useState("30");
  const [bigMB, setBigMB] = useState("200");

  useEffect(() => {
    conn
      .api<{ settings: AgentProcSettings }>("/api/agent-procs")
      .then((r) => {
        setProcs(r.settings);
        setMinutes(String(r.settings.minutes));
      })
      .catch(() => undefined);
  }, [conn]);

  const saveProcs = (next: AgentProcSettings) => {
    setErr(null);
    conn
      .api<{ settings: AgentProcSettings }>("/api/agent-procs/settings", next)
      .then((r) => {
        setProcs(r.settings);
        setMinutes(String(r.settings.minutes));
        onMessage("Salvo");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  };

  const load = useCallback(() => {
    conn
      .api<AgentResumeView>("/api/agent-resume")
      .then((v) => {
        setView(v);
        setCommand(v.settings.command);
        setBigMB(String(v.settings.big_session_mb ?? 200));
        setDistro((d) => d || v.distros[0] || "");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, [conn]);
  useEffect(load, [load]);

  const save = (
    mode: ResumeMode,
    cmd: string,
    wslAuto = view?.settings.wsl_auto ?? false,
    bigSessionMB = view?.settings.big_session_mb,
    accountCopy = view?.settings.account_copy ?? false,
    accountKeep = view?.settings.account_keep ?? false,
  ) => {
    setErr(null);
    conn
      .api<{ settings: AgentResumeView["settings"] }>("/api/agent-resume/settings", {
        mode,
        command: cmd,
        wsl_auto: wslAuto,
        big_session_mb: bigSessionMB,
        account_copy: accountCopy,
        account_keep: accountKeep,
      })
      .then((r) => {
        setView((v) => (v ? { ...v, settings: r.settings } : v));
        setCommand(r.settings.command);
        setBigMB(String(r.settings.big_session_mb ?? 200));
        onMessage("Salvo");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  };

  const setup = (target: "windows" | "wsl", action: "add" | "remove" | "check") => {
    const key = target === "wsl" ? `wsl:${distro}` : "windows";
    setBusy(key);
    conn
      .api<SetupResult>("/api/agent-resume/setup", { target, distro, action })
      .then((r) => {
        setResults((m) => ({ ...m, [key]: r }));
        setSt((m) => ({ ...m, [key]: stateAfter(action, r.ok, r.error) }));
      })
      .catch((e: unknown) => {
        setResults((m) => ({ ...m, [key]: { ok: false, output: "", error: e instanceof Error ? e.message : String(e) } }));
        setSt((m) => ({ ...m, [key]: "error" }));
      })
      .finally(() => setBusy(null));
  };

  // Ao abrir (e ao trocar a distro): confere sozinho. WSL só se já estiver rodando.
  const loaded = !!view;
  useEffect(() => {
    if (!loaded) return;
    let gone = false;
    const check = (key: string, target: "windows" | "wsl") => {
      setSt((m) => ({ ...m, [key]: "checking" }));
      conn
        .api<SetupResult>("/api/agent-resume/setup", { target, distro, action: "check" })
        .then((r) => {
          if (!gone) setSt((m) => ({ ...m, [key]: stateAfter("check", r.ok, r.error) }));
        })
        .catch(() => {
          if (!gone) setSt((m) => ({ ...m, [key]: "error" }));
        });
    };
    check("windows", "windows");
    if (distro) {
      const key = "wsl:" + distro;
      conn
        .api<{ running: string[] }>("/api/wsl/running")
        .then((r) => {
          if (gone) return;
          if (r.running.includes(distro)) check(key, "wsl");
          else setSt((m) => ({ ...m, [key]: "stopped" }));
        })
        .catch(() => undefined);
    }
    return () => {
      gone = true;
    };
  }, [conn, loaded, distro]);

  if (!view) {
    return <SettingsHint>{err ?? "Carregando…"}</SettingsHint>;
  }
  const mode = view.settings.mode;
  const wslKey = `wsl:${distro}`;

  return (
    <div className="space-y-5 text-[13px] text-text-1">
      <div className="space-y-1.5">
        <SettingsHint>
          Quando o host reinicia (queda, <b>Encerrar tudo</b>, troca de versão, reboot), o Studio recria os terminais nas mesmas pastas. Com isto ligado, ele também
          sabe qual sessão do Claude Code estava em cada terminal e digita <code className="font-mono">claude --resume &lt;id&gt;</code> no terminal certo: a conversa
          volta com o histórico.
        </SettingsHint>
        <SettingsHint>
          Ligue o registro abaixo onde você usa o Claude. Vale para as sessões do Claude abertas depois de ligar
          {isMacOS() ? "." : "; no WSL, só em terminais abertos depois que o host foi atualizado."}
        </SettingsHint>
      </div>

      <div className="space-y-2">
        <SettingsSectionLabel>1. Registrar as sessões</SettingsSectionLabel>
        {isMacOS() ? (
          <HookCard title="macOS" state={st.windows ?? null} busy={busy === "windows"} result={results.windows ?? null} onRun={(a) => setup("windows", a)} />
        ) : (
          <>
            <HookCard title="Windows" state={st.windows ?? null} busy={busy === "windows"} result={results.windows ?? null} onRun={(a) => setup("windows", a)} />
            {view.distros.length > 0 ? (
              <HookCard title="WSL" state={st[wslKey] ?? null} busy={busy === wslKey} result={results[wslKey] ?? null} onRun={(a) => setup("wsl", a)}>
                {view.distros.length > 1 && (
                  <select className="rounded border border-border bg-bg-panel px-2 py-1 text-[12px]" value={distro} onChange={(e) => setDistro(e.target.value)}>
                    {view.distros.map((d) => (
                      <option key={d} value={d}>
                        {d}
                      </option>
                    ))}
                  </select>
                )}
              </HookCard>
            ) : (
              <SettingsHint>Nenhuma distro do WSL encontrada.</SettingsHint>
            )}
          </>
        )}
        <SettingsHint>
          Grava um hook (SessionStart e SessionEnd) no settings.json do Claude, com cópia de segurança. O hook só anota o id da sessão e o terminal; não lê a conversa.
        </SettingsHint>
      </div>

      <FaseSection conn={conn} distro={distro} distros={view?.distros ?? []} />

      <div>
        <SettingsSectionLabel>2. Depois da restauração</SettingsSectionLabel>
        <div className="bt-settings-choice-grid">
          {MODES.map((m) => (
            <SettingsChoice key={m.id} on={mode === m.id} onClick={() => save(m.id, command)} title={m.label} sub={m.hint} />
          ))}
        </div>
        <SettingsGroup className="mt-2">
          <SettingsRow
            label="Se o WSL cair, reabrir sozinho"
            hint="Quando o WSL cai e o Studio continua aberto, os terminais WSL fecham juntos. Desligado, o Studio pergunta numa faixa se reabre; ligado, reabre sozinho nas mesmas pastas, roda o init do WSL se faltar disco e retoma as sessões."
          >
            <SettingsSwitch
              on={!!view?.settings.wsl_auto}
              onChange={(on) => save(mode, command, on)}
              label="Se o WSL cair, reabrir sozinho"
            />
          </SettingsRow>
          <SettingsRow
            label="Ao retomar, aceitar copiar a conversa para a conta logada"
            hint="Depois de trocar a conta do Claude Code, retomar uma conversa da conta antiga pergunta se ela vai para a conta logada, e a retomada fica parada até alguém responder. Ligado, nos terminais que o Studio acabou de retomar (até 2 minutos depois), ele escolhe Copy to … and continue e depois Continue, conferindo o cursor na tela antes de cada Enter. A conversa e os arquivos que o Claude leu passam a ser vistos pela conta logada. Se o cursor não chegar à opção, nada é confirmado e o Studio avisa. Na tela nova do Claude, que pergunta se a conversa continua na conta em uso, escolhe só Continue, sem gravar nada."
          >
            <SettingsSwitch
              on={!!view?.settings.account_copy}
              onChange={(on) => save(mode, command, view?.settings.wsl_auto ?? false, view?.settings.big_session_mb, on)}
              label="Ao retomar, aceitar copiar a conversa para a conta logada"
            />
          </SettingsRow>
          <SettingsRow
            label="Ao trocar de conta, continuar e não perguntar mais"
            hint="Vale para qualquer terminal com Claude. Quando ele pergunta se a conversa continua na conta em uso, o Studio escolhe Continue, and don't ask again. O histórico da conversa passa a ser usado na conta nova, e os administradores da organização dela podem conseguir ler. As tarefas agendadas da conversa também voltam a rodar. A escolha fica gravada no Claude: desligar aqui não a desfaz. Se a conta em uso for uma chave de API, cobrada por consumo, o Studio não responde e avisa."
          >
            <SettingsSwitch
              on={!!view?.settings.account_keep}
              onChange={(on) =>
                save(mode, command, view?.settings.wsl_auto ?? false, view?.settings.big_session_mb, view?.settings.account_copy ?? false, on)
              }
              label="Ao trocar de conta, continuar e não perguntar mais"
            />
          </SettingsRow>
        </SettingsGroup>
      </div>

      <div>
        <SettingsSectionLabel>3. Comando de retomar</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow label="Comando">
            <input
              className="min-w-0 flex-1 rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px]"
              value={command}
              spellCheck={false}
              onChange={(e) => setCommand(e.target.value)}
            />
            <SettingsBtn disabled={command === view.settings.command} onClick={() => save(mode, command)}>
              Salvar
            </SettingsBtn>
            <SettingsBtn onClick={() => save(mode, view.default_command)}>Padrão</SettingsBtn>
          </SettingsRow>
        </SettingsGroup>
        <SettingsHint className="mt-2">
          <code className="font-mono">{"{id}"}</code> vira o id da sessão. Ex.: <code className="font-mono">claude --dangerously-skip-permissions --resume {"{id}"}</code>
        </SettingsHint>
      </div>
      <div>
        <SettingsSectionLabel>4. Conversa grande</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow label="Avisar quando a conversa passar de" hint="Padrão: 200 MB">
            <input
              className="w-20 rounded border border-border bg-bg-term px-2 py-1 text-right font-mono text-[12px]"
              inputMode="numeric"
              aria-label="Limite da conversa em MB"
              value={bigMB}
              onChange={(e) => setBigMB(e.target.value.replace(/\D/g, ""))}
              onBlur={() => {
                const n = Number(bigMB);
                if (n && n !== view.settings.big_session_mb) save(mode, view.settings.command, view.settings.wsl_auto ?? false, n);
                else setBigMB(String(view.settings.big_session_mb ?? 200));
              }}
            />
            <span className="text-text-3">MB</span>
          </SettingsRow>
          <SettingsRow label="Não retomar sozinho acima de" hint="Fixo; vale para a retomada automática, a pausa e Retomar todas">
            <span className="font-mono text-[12px]">{view.resume_big_mb ?? 300}</span>
            <span className="text-text-3">MB</span>
          </SettingsRow>
        </SettingsGroup>
        <SettingsHint className="mt-2">
          O /compact do Claude resume o contexto, mas o arquivo da sessão continua crescendo, e cada{" "}
          <code className="font-mono">claude --resume</code> lê o arquivo inteiro. Passado o limite, o indicador do terminal fica amarelo, com o
          tamanho e o número de compactações, e oferece <b>Nova sessão com handoff</b>: o Claude grava onde parou num arquivo HANDOFF na pasta
          do projeto, o Studio digita <code className="font-mono">/clear</code> e a sessão nova continua pelo arquivo. São dois limites: o aviso
          (ajustável) chega antes, para dar tempo de trocar de sessão; o segundo (fixo) protege a memória do PC, e a sessão acima dele fica na
          faixa de retomada com o tamanho, para retomar só pelo botão dela.
        </SettingsHint>
      </div>
      {procs && (
        <div>
          <SettingsSectionLabel>Processos deixados pelos agentes</SettingsSectionLabel>
          <SettingsHint className="mb-2">
            {isMacOS()
              ? "No Windows o Studio avisa sobre processos deixados pelos agentes (servidor de desenvolvimento, build, script). Neste Mac a lista ainda não roda."
              : "A cada minuto o Studio procura, no Windows e nas distros do WSL que já estão rodando, os processos que um agente abriu por comando (servidor de desenvolvimento, build, script) e que continuam rodando. Passado o tempo abaixo, avisa na bandeja e mostra uma faixa com Encerrar, Ignorar e Lembrar em 1 h. Nunca encerra sozinho. Os servidores MCP do Claude ficam de fora."}
          </SettingsHint>
          <SettingsGroup>
            <SettingsRow
              label="Avisar sobre processos rodando"
              hint={
                <span className="inline-flex items-center gap-1">
                  há mais de
                  <input
                    className="w-16 rounded border border-border bg-bg-term px-2 py-0.5 text-right"
                    inputMode="numeric"
                    value={minutes}
                    disabled={procs.off}
                    onChange={(e) => setMinutes(e.target.value.replace(/\D/g, ""))}
                    onBlur={() => {
                      const n = Number(minutes);
                      if (n && n !== procs.minutes) saveProcs({ ...procs, minutes: n });
                      else setMinutes(String(procs.minutes));
                    }}
                  />
                  min
                </span>
              }
            >
              <SettingsSwitch on={!procs.off} onChange={(on) => saveProcs({ ...procs, off: !on })} label="Avisar sobre processos" />
            </SettingsRow>
            <SettingsRow
              label="Encerrar sozinho as sobras de agente"
              hint="O que um agente abriu e continuou rodando depois que ele saiu (navegador de automação, servidor MCP, node, tail) é encerrado depois de 15 min, com registro no host-life.log. Agente aberto nunca é tocado."
            >
              <SettingsSwitch
                on={!procs.off && !procs.keep_orphans}
                disabled={procs.off}
                onChange={(on) => saveProcs({ ...procs, keep_orphans: !on })}
                label="Encerrar sozinho as sobras de agente"
              />
            </SettingsRow>
          </SettingsGroup>
        </div>
      )}
      {err && <div className="text-status-err">{err}</div>}
    </div>
  );
}

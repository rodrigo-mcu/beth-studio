import { useCallback, useEffect, useState } from "react";
import { Copy, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { PONTE_CMD_OFF, ponteCmdPath, type PonteCmdView } from "@/lib/ponteCmd";
import { SideBadge, stateAfter, type SideState } from "./SideStatus";
import { AdvancedBox, StatusCard } from "./settings/StatusCard";
import { ponteCountsText, ponteHeadline, ponteLocalSides, ponteNeedsSetup, type PonteSide } from "@/lib/ponteView";
import {
  isPonteDiagView,
  ponteDiagFixAll,
  ponteDiagFixLabel,
  ponteDiagFixRequest,
  ponteDiagFolder,
  ponteDiagProblems,
  ponteDiagTone,
  ponteDiagWho,
  type PonteDiagItem,
  type PonteDiagView,
} from "@/lib/ponteDiag";
import {
  SettingsBtn,
  SettingsGroup,
  SettingsHint,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
  SettingsSwitch,
} from "./settings/SettingsUI";

// Configurações > Ponte de agentes (ponte.go / ponte_mcp.go / ponte_mac.go):
// os agentes deste computador. No topo o estado e Ligar/Desligar; o passo a
// passo só quando falta registrar; o resto em "Avançado". A ponte entre PCs
// tem página própria (PonteRedeSection).

interface PonteAgent {
  id: string;
  name: string;
  /** rede = agente de outro PC (ponte entre PCs) */
  side: PonteSide;
  /** agente de outro PC: o nome daquele PC */
  pc?: string;
  cwd: string;
  /** ferramenta: claude, codex, cursor, grok, muse, opencode, terminal... */
  tool?: string;
  /** na ponte agora; false = ausente conhecido (recebe na caixa) */
  online?: boolean;
  /** mensagens guardadas na caixa */
  stored?: number;
  /** visto pela última vez (unix ms) */
  seen?: number;
}

interface PonteTool {
  id: string;
  label: string;
  files: string[];
}

interface PonteView {
  enabled: boolean;
  /** aviso na aba Início: mensagem lida, sem resposta, destino esperando você (ponte_destino.go) */
  aviso_sem_resposta?: boolean;
  /** "leia a ponte" sozinho, e os ids dos agentes fora dele */
  leia?: boolean;
  leia_fora?: string[];
  agents: PonteAgent[];
  tool_path: string;
  distros: string[];
  commands: { windows: string; wsl: string; windows_push: string; wsl_push: string; mac?: string; linux?: string };
  /** windows | darwin | linux: a tela mostra só os lados que existem aqui */
  platform?: string;
  /** o servidor MCP de dentro do .app (ponte_mac.go) */
  mac_tool_path?: string;
  /** agentes do WSL pelo servidor Linux (ponte_wsl_listen.go) */
  wsl_linux?: boolean;
  wsl_linux_path?: string;
  wsl_url?: string;
  wsl_error?: string;
  /** outras ferramentas (Codex, Grok, Cursor, Muse Code, OpenCode): ponte_tools.go */
  tools?: PonteTool[];
  manual?: Record<string, { windows: string; wsl: string }>;
  snippets?: { windows: string; wsl: string };
}

interface SetupResult {
  ok: boolean;
  output: string;
  error?: string;
  /** Verificar do Claude: o registro gravado está estragado (ponte_registro.go) */
  problem?: string;
}

function CommandBox({ cmd, onMessage }: { cmd: string; onMessage: (m: string) => void }) {
  return (
    <div className="flex items-start gap-2 rounded-md border border-border bg-bg-term px-2.5 py-1.5">
      <code className="min-w-0 flex-1 select-all whitespace-pre-wrap break-all font-mono text-[12px] text-text-1">{cmd}</code>
      <button
        type="button"
        className="shrink-0 rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
        title="Copiar o comando"
        onClick={() => void copyText(cmd).then((ok) => onMessage(ok ? "Comando copiado" : "Não consegui copiar"))}
      >
        <Copy size={13} />
      </button>
    </div>
  );
}

/** "Ouvir sozinho": liga/desliga o hook que acorda a sessão do Claude parada. */
function ListenCard(p: {
  title: string;
  state: SideState;
  busy: boolean;
  result: SetupResult | null;
  onRun: (action: "hook-add" | "hook-remove" | "hook-check") => void;
  children?: React.ReactNode;
}) {
  return (
    <SettingsPanel className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex-1 text-[13px] font-semibold text-text-1">{p.title}</div>
        <SideBadge state={p.state} />
        {p.children}
      </div>
      <div className="flex flex-wrap gap-2">
        <SettingsBtn tone="accent" disabled={p.busy} onClick={() => p.onRun("hook-add")}>
          {p.busy ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
          Ligar
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("hook-check")}>
          Verificar
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("hook-remove")}>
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

function SideCard(p: {
  title: string;
  state: SideState;
  where: string;
  cmd: string;
  busy: boolean;
  result: SetupResult | null;
  /** registro estragado achado pelo Verificar (ao abrir ou no clique) */
  problem?: string;
  onRun: (action: "add" | "check" | "remove") => void;
  onMessage: (m: string) => void;
  children?: React.ReactNode;
}) {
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
          Registrar automaticamente
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("check")}>
          Verificar
        </SettingsBtn>
        <SettingsBtn disabled={p.busy} onClick={() => p.onRun("remove")}>
          Remover
        </SettingsBtn>
      </div>
      {p.problem && (
        <div role="alert" className="flex flex-wrap items-center gap-2 rounded border border-status-warn/40 bg-status-warn/10 p-2 text-[12px] text-text-1">
          <span className="min-w-0 flex-1">
            O registro gravado no Claude deste lado está estragado: {p.problem}. Os agentes deste lado não entram na ponte. “Registrar de novo” guarda uma
            cópia do <code>.claude.json</code> antes.
          </span>
          <SettingsBtn tone="accent" disabled={p.busy} onClick={() => p.onRun("add")}>
            Registrar de novo
          </SettingsBtn>
        </div>
      )}
      {p.result && !p.result.problem && (
        <div className={cn("whitespace-pre-wrap break-words rounded bg-bg-term p-2 font-mono text-[11px]", p.result.ok ? "text-status-ok" : "text-status-err")}>
          {p.result.error ? p.result.error + (p.result.output ? "\n" : "") : ""}
          {p.result.output || (p.result.ok ? "ok" : "")}
        </div>
      )}
      <details className="text-[12px] text-text-2">
        <summary className="cursor-pointer text-text-1">Prefere fazer à mão? Cole este comando {p.where}</summary>
        <div className="mt-2">
          <CommandBox cmd={p.cmd} onMessage={p.onMessage} />
        </div>
      </details>
    </SettingsPanel>
  );
}

type LocalSide = "windows" | "wsl" | "mac";

const SIDE_TITLE: Record<LocalSide, string> = { windows: "Claude no Windows", wsl: "Claude no WSL", mac: "Claude neste Mac" };
const SIDE_WHERE: Record<LocalSide, string> = { windows: "no PowerShell ou no Prompt de Comando", wsl: "no terminal do WSL", mac: "no Terminal" };

export function PonteSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<PonteView | null>(null);
  const [err, setErr] = useState("");
  const [distro, setDistro] = useState("");
  const [busy, setBusy] = useState<LocalSide | null>(null);
  const [res, setRes] = useState<Partial<Record<LocalSide, SetupResult | null>>>({});
  // estado sempre visível de cada cartão (registro e "ouvir sozinho"), conferido ao abrir
  const [st, setSt] = useState<Record<string, SideState>>({});
  const setState = (k: string, s: SideState) => setSt((m) => ({ ...m, [k]: s }));
  // registro estragado por lado ("windows" | "wsl" | "mac")
  const [prob, setProb] = useState<Record<string, string>>({});
  const afterReg = (target: string, action: string, r: SetupResult) => {
    if (action === "check" && r.problem) {
      setProb((m) => ({ ...m, [target]: r.problem! }));
      setState("reg:" + target, "broken");
      return;
    }
    if (action === "check" || (action === "add" && r.ok)) setProb((m) => ({ ...m, [target]: "" }));
    setState("reg:" + target, stateAfter(action, r.ok, r.error));
  };

  const load = useCallback(() => {
    conn
      .api<PonteView>("/api/ponte")
      .then((v) => {
        setView(v);
        setErr("");
        setDistro((d) => d || v.distros[0] || "");
      })
      .catch((e) => setErr((e as Error).message));
  }, [conn]);

  useEffect(() => {
    load();
    const t = window.setInterval(load, 3000); // lista ao vivo de quem está na ponte
    return () => window.clearInterval(t);
  }, [load]);

  const toggle = (enabled: boolean) => {
    void conn
      .api("/api/ponte/enable", { enabled })
      .then(() => {
        onMessage(enabled ? "Ponte de agentes ligada" : "Ponte de agentes desligada");
        load();
      })
      .catch((e) => onMessage(`Não consegui mudar a ponte: ${(e as Error).message}`));
  };

  const toggleAviso = (on: boolean) => {
    void conn
      .api("/api/ponte/aviso-sem-resposta", { on })
      .then(() => {
        onMessage(on ? "Aviso de mensagem sem resposta ligado" : "Aviso de mensagem sem resposta desligado");
        load();
      })
      .catch((e) => onMessage(`Não consegui mudar o aviso: ${(e as Error).message}`));
  };

  const toggleLeia = (on: boolean, id = "") => {
    void conn
      .api("/api/ponte/leia", { id, on })
      .then(load)
      .catch((e) => onMessage(`Não consegui mudar o "leia a ponte": ${(e as Error).message}`));
  };

  const run = (target: LocalSide, action: "add" | "check" | "remove") => {
    setBusy(target);
    setRes((r) => ({ ...r, [target]: null }));
    void conn
      .api<SetupResult>("/api/ponte/setup", { target, distro, action })
      .then((r) => {
        setRes((x) => ({ ...x, [target]: r }));
        afterReg(target, action, r);
      })
      .catch((e) => {
        setRes((x) => ({ ...x, [target]: { ok: false, output: "", error: (e as Error).message } }));
        setState("reg:" + target, "error");
      })
      .finally(() => setBusy(null));
  };

  const [busyHook, setBusyHook] = useState<LocalSide | null>(null);
  const [resHook, setResHook] = useState<Partial<Record<LocalSide, SetupResult | null>>>({});
  const runHook = (target: LocalSide, action: "hook-add" | "hook-check" | "hook-remove") => {
    setBusyHook(target);
    setResHook((r) => ({ ...r, [target]: null }));
    void conn
      .api<SetupResult>("/api/ponte/setup", { target, distro, action })
      .then((r) => {
        setResHook((x) => ({ ...x, [target]: r }));
        setState("hook:" + target, stateAfter(action, r.ok, r.error));
      })
      .catch((e) => {
        setResHook((x) => ({ ...x, [target]: { ok: false, output: "", error: (e as Error).message } }));
        setState("hook:" + target, "error");
      })
      .finally(() => setBusyHook(null));
  };

  // Ao abrir (e ao trocar a distro): confere sozinho, sem mostrar a saída. No
  // WSL só se a distro já estiver rodando: abrir as Configurações não liga o WSL.
  const enabled = view?.enabled ?? false;
  const platform = view?.platform || "windows";
  useEffect(() => {
    if (!enabled) return;
    let gone = false;
    const check = (key: string, target: LocalSide, action: string) => {
      setState(key, "checking");
      conn
        .api<SetupResult>("/api/ponte/setup", { target, distro, action })
        .then((r) => {
          if (gone) return;
          if (key.startsWith("reg:")) afterReg(target, action, r);
          else setState(key, stateAfter(action, r.ok, r.error));
        })
        .catch(() => {
          if (!gone) setState(key, "error");
        });
    };
    if (platform === "darwin") {
      check("reg:mac", "mac", "check");
      check("hook:mac", "mac", "hook-check");
      return () => {
        gone = true;
      };
    }
    if (platform !== "windows") return;
    check("reg:windows", "windows", "check");
    check("hook:windows", "windows", "hook-check");
    if (distro) {
      conn
        .api<{ running: string[] }>("/api/wsl/running")
        .then((r) => {
          if (gone) return;
          if (r.running.includes(distro)) {
            check("reg:wsl", "wsl", "check");
            check("hook:wsl", "wsl", "hook-check");
          } else {
            setState("reg:wsl", "stopped");
            setState("hook:wsl", "stopped");
          }
        })
        .catch(() => undefined);
    }
    return () => {
      gone = true;
    };
  }, [conn, enabled, distro, platform]);

  if (!view) {
    return <SettingsHint>{err ? `Não consegui carregar: ${err}` : "Carregando…"}</SettingsHint>;
  }

  const online = view.agents.filter((a) => a.online !== false);
  const absent = view.agents.filter((a) => a.online === false);
  const sides = ponteLocalSides(platform, view.distros);
  const needs = ponteNeedsSetup(st, sides);
  const counts = ponteCountsText(view.agents);
  const leiaAgents = online.filter((a) => a.side !== "rede" && a.id.startsWith("cc-"));
  const leiaOff = leiaAgents.filter((a) => view.leia_fora?.includes(a.id)).length;

  const distroPicker =
    view.distros.length > 1 ? (
      <select className="h-7 bt-field bg-bg-term px-2 text-[12px] text-text-1" value={distro} onChange={(e) => setDistro(e.target.value)}>
        {view.distros.map((d) => (
          <option key={d} value={d}>
            {d}
          </option>
        ))}
      </select>
    ) : view.distros.length === 1 ? (
      <span className="text-[12px] text-text-3">{view.distros[0]}</span>
    ) : null;

  const regCards = (
    <div className="space-y-2">
      {platform === "windows" && !view.tool_path && (
        <p className="text-[12px] text-status-warn">Não achei o bethstudio-tool.exe ao lado do Studio: o registro automático não vai funcionar nesta instalação.</p>
      )}
      {platform === "darwin" && !view.mac_tool_path && (
        <p className="text-[12px] text-status-warn">Não achei o bethstudio-tool dentro do Beth Studio.app: gere o app de novo (pack-bethstudio-macos.sh).</p>
      )}
      {sides.map((s) => (
        <SideCard
          key={s}
          title={SIDE_TITLE[s]}
          state={st["reg:" + s] ?? null}
          where={SIDE_WHERE[s]}
          cmd={view.commands[s] ?? ""}
          busy={busy === s}
          result={res[s] ?? null}
          problem={prob[s]}
          onRun={(a) => run(s, a)}
          onMessage={onMessage}
        >
          {s === "wsl" ? distroPicker : null}
        </SideCard>
      ))}
      {platform === "windows" && view.distros.length === 0 && <SettingsHint>Nenhuma distro do WSL encontrada neste computador.</SettingsHint>}
    </div>
  );

  const example =
    platform === "darwin"
      ? "“fala com o agente mac-api: …” (o nome que aparece na lista)"
      : platform === "linux"
        ? "“fala com o agente wsl-api: …” (o nome que aparece na lista)"
        : "no Windows: “fala com o agente no WSL: …”; no WSL: “pergunta ao agente do Windows: …”";

  return (
    <div className="space-y-5 text-[13px]">
      <StatusCard
        tone={view.enabled ? "ok" : "off"}
        title={ponteHeadline(view.enabled, online.length)}
        detail={
          view.enabled
            ? counts || "Abra o Claude (com a ponte registrada) num terminal."
            : "Deixa os agentes deste computador (Claude Code, Codex, Cursor…) conversarem entre si pelo Studio."
        }
        action={
          <SettingsBtn tone={view.enabled ? undefined : "accent"} onClick={() => toggle(!view.enabled)}>
            {view.enabled ? "Desligar" : "Ligar"}
          </SettingsBtn>
        }
      />

      {view.enabled && (
        <>
          {platform === "windows" && <PonteDiagCard conn={conn} onMessage={onMessage} onFixed={load} />}

          {needs && (
            <div className="space-y-2">
              <SettingsSectionLabel>Falta configurar</SettingsSectionLabel>
              <ol className="list-decimal space-y-2 pl-5 text-[12px] text-text-2">
                <li>
                  Registre a ponte no Claude {sides.length > 1 ? "de cada lado" : "deste computador"} (uma vez só):
                  <div className="mt-2">{regCards}</div>
                </li>
                <li>Feche e abra de novo as sessões do Claude: as abertas antes do registro não veem a ponte.</li>
              </ol>
            </div>
          )}

          {platform === "linux" && (
            <div className="space-y-2">
              <SettingsSectionLabel>Registro no Claude Code</SettingsSectionLabel>
              <SettingsHint>
                No Linux o registro é feito pelo instalador (<code>install-bethstudio-linux.sh --ponte</code>) ou à mão, no terminal:
              </SettingsHint>
              {view.commands.linux && <CommandBox cmd={view.commands.linux} onMessage={onMessage} />}
            </div>
          )}

          <div>
            <SettingsSectionLabel>
              Na ponte agora <span className="font-normal text-text-3">({online.length})</span>
            </SettingsSectionLabel>
            {online.length === 0 ? (
              <SettingsHint>Ninguém ainda. Abra o Claude (com a ponte registrada) num terminal.</SettingsHint>
            ) : (
              <SettingsGroup>
                {online.map((a) => (
                  <AgentRow key={a.id} a={a} />
                ))}
              </SettingsGroup>
            )}
            {absent.length > 0 && (
              <details className="mt-2 text-[12px] text-text-2">
                <summary className="cursor-pointer text-text-1">Fora da ponte ({absent.length}): recebem quando voltarem</summary>
                <SettingsGroup className="mt-2">
                  {absent.map((a) => (
                    <AgentRow key={a.id} a={a} />
                  ))}
                </SettingsGroup>
              </details>
            )}
          </div>

          <div>
            <SettingsSectionLabel>Como usar</SettingsSectionLabel>
            <ul className="list-disc space-y-1 pl-5 text-[12px] text-text-2">
              <li>Diga ao agente: {example}. Ele manda e espera a resposta.</li>
              <li>O que chega pela ponte vem de outro agente, não de você: não autoriza apagar, commit, push nem deploy.</li>
              <li>Agentes de outro PC da rede: Configurações › Ponte entre PCs.</li>
            </ul>
          </div>

          <AdvancedBox>
            {!needs && sides.length > 0 && (
              <div className="space-y-2">
                <SettingsSectionLabel>Registro no Claude Code</SettingsSectionLabel>
                {regCards}
              </div>
            )}

            {sides.length > 0 && (
              <div className="space-y-2">
                <SettingsSectionLabel>Ouvir sozinho (recomendado)</SettingsSectionLabel>
                <SettingsHint>
                  O Claude parado acorda sozinho quando chega mensagem, lê e responde. O Studio põe dois avisos (<code>SessionStart</code> e <code>Stop</code>) no
                  arquivo de configurações do Claude, guarda uma cópia e “Desligar” desfaz. Vale para sessões abertas depois. Sem isto, diga ao outro agente “fica
                  ouvindo a ponte”.
                </SettingsHint>
                {sides.map((s) => (
                  <ListenCard
                    key={s}
                    title={SIDE_TITLE[s]}
                    state={st["hook:" + s] ?? null}
                    busy={busyHook === s}
                    result={resHook[s] ?? null}
                    onRun={(a) => runHook(s, a)}
                  >
                    {s === "wsl" ? distroPicker : null}
                  </ListenCard>
                ))}
              </div>
            )}

            {platform === "windows" && view.distros.length > 0 && view.wsl_linux_path && (
              <WSLLinuxCard conn={conn} view={view} distro={distro || view.distros[0]} onDone={load} />
            )}

            <div>
              <SettingsSectionLabel>Avisos</SettingsSectionLabel>
              <SettingsGroup>
                <SettingsRow
                  label="Avisar quando um agente leu e não respondeu"
                  hint="Aviso na aba Início quando um agente leu uma mensagem há mais de 10 minutos, não respondeu e está esperando você."
                >
                  <SettingsSwitch on={!!view.aviso_sem_resposta} onChange={toggleAviso} label="Avisar quando um agente leu e não respondeu" />
                </SettingsRow>
                <SettingsRow
                  label="Escrever “leia a ponte” sozinho"
                  hint="Quando um agente Claude parado tem mensagem sem ler há 2 minutos, o Studio escreve “leia a ponte” no terminal dele. Só com a caixa de texto vazia e sem pergunta na tela. No máximo 3 vezes; depois, um aviso na aba Início."
                >
                  <SettingsSwitch on={view.leia !== false} onChange={(on) => toggleLeia(on)} label="Escrever leia a ponte sozinho" />
                </SettingsRow>
                {view.leia !== false && leiaAgents.length > 0 && (
                  <details className="px-3 pb-3 text-[12px] text-text-2">
                    <summary className="cursor-pointer text-text-1">Escolher os agentes{leiaOff > 0 ? ` (${leiaOff} fora)` : ""}</summary>
                    {leiaAgents.map((a) => (
                      <SettingsRow key={a.id} label={<span className="font-mono">{a.name}</span>}>
                        <SettingsSwitch on={!view.leia_fora?.includes(a.id)} onChange={(on) => toggleLeia(on, a.id)} label={`Escrever leia a ponte em ${a.name}`} />
                      </SettingsRow>
                    ))}
                  </details>
                )}
              </SettingsGroup>
            </div>

            <PonteCmdSettings conn={conn} onMessage={onMessage} />

            {platform === "windows" && view.tools && view.tools.length > 0 && (
              <div className="space-y-2">
                <SettingsSectionLabel>Outros agentes (Codex, Grok, Cursor, Muse Code, OpenCode)</SettingsSectionLabel>
                <SettingsHint>
                  Ganham as ferramentas <code>ponte_…</code> e, ao abrir, um aviso com o nome na ponte e as mensagens guardadas. “Registrar” mexe só nos arquivos
                  listados e guarda uma cópia; “Remover” tira só a entrada da ponte.
                </SettingsHint>
                {view.tools.map((t) => (
                  <ToolCard key={t.id} conn={conn} tool={t} distros={view.distros} distro={distro} manual={view.manual?.[t.id]} onMessage={onMessage} />
                ))}
                {view.snippets && (
                  <details className="text-[12px] text-text-2">
                    <summary className="cursor-pointer text-text-1">Sem MCP, pelo terminal: trecho para o AGENTS.md do projeto</summary>
                    <div className="mt-2 space-y-2">
                      <p>No Windows:</p>
                      <CommandBox cmd={view.snippets.windows} onMessage={onMessage} />
                      {view.distros.length > 0 && (
                        <>
                          <p>No WSL:</p>
                          <CommandBox cmd={view.snippets.wsl} onMessage={onMessage} />
                        </>
                      )}
                    </div>
                  </details>
                )}
              </div>
            )}

            <div className="space-y-2">
              <SettingsSectionLabel>Mensagem chegar sozinha (experimental)</SettingsSectionLabel>
              <SettingsHint>
                O recurso “channels” do Claude Code (prévia) entrega a mensagem direto na sessão. Abra o Claude com o comando abaixo; a cada início ele mostra um
                aviso (escolha “I am using this for local development”) e precisa de login no claude.ai ou chave da API.
              </SettingsHint>
              <CommandBox cmd={view.commands.windows_push} onMessage={onMessage} />
            </div>
          </AdvancedBox>
        </>
      )}
    </div>
  );
}

function seenText(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const sameDay = d.toDateString() === new Date().toDateString();
  const hm = d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
  return sameDay ? `visto às ${hm}` : `visto em ${d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" })} ${hm}`;
}

function AgentRow({ a }: { a: PonteAgent }) {
  const off = a.online === false;
  const extra = [a.tool && a.tool !== "mcp" ? a.tool : "", off ? seenText(a.seen) : "", a.stored ? `${a.stored} guardada${a.stored > 1 ? "s" : ""}` : ""]
    .filter(Boolean)
    .join(" · ");
  return (
    <SettingsRow
      label={
        <span className={cn("flex items-center gap-2", off && "opacity-70")}>
          <span className={cn("rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase", a.side === "wsl" || a.side === "mac" ? "bg-status-ok/15 text-status-ok" : "bg-accent-soft text-accent-text")}>
            {a.side === "rede" ? "outro PC" : a.side}
          </span>
          <span className="font-mono">{a.name}</span>
          {extra && <span className="text-[11px] text-text-3">{extra}</span>}
        </span>
      }
      hint={<span className="truncate" title={a.cwd}>{a.cwd}</span>}
    />
  );
}

/**
 * Diagnóstico (ponte v2, ponte_diag.go): quantos agentes dos terminais estão
 * na ponte e, para cada um fora, o porquê e o botão que resolve. Só
 * informação e os mesmos botões que já existem nos cartões abaixo.
 */
function PonteDiagCard({ conn, onMessage, onFixed }: { conn: Connection; onMessage: (m: string) => void; onFixed: () => void }) {
  const [diag, setDiag] = useState<PonteDiagView | null>(null);
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [progress, setProgress] = useState("");
  const fetchDiag = useCallback(
    (full: boolean) => {
      if (full) setChecking(true);
      return conn
        .api<unknown>(full ? "/api/ponte/diagnostico?full=1" : "/api/ponte/diagnostico")
        .then((v) => {
          if (isPonteDiagView(v)) setDiag(v);
        })
        .catch(() => undefined)
        .finally(() => {
          if (full) setChecking(false);
        });
    },
    [conn],
  );
  useEffect(() => {
    void fetchDiag(false);
    const t = window.setInterval(() => void fetchDiag(false), 10000);
    return () => window.clearInterval(t);
  }, [fetchDiag]);
  if (!diag) return null;
  const problems = ponteDiagProblems(diag);
  const allSteps = ponteDiagFixAll(diag);
  // "Registrar tudo": os registros da lista, um de cada vez (cada um mexe num arquivo do usuário, com cópia)
  const fixAll = async () => {
    setBusy("all");
    let done = 0;
    const failed: string[] = [];
    for (const [i, s] of allSteps.entries()) {
      setProgress(`${s.label} (${i + 1} de ${allSteps.length})…`);
      try {
        if (s.hookIfOn) {
          const c = await conn.api<{ ok: boolean }>(s.path, { ...s.body, action: "hook-check" });
          if (!c.ok) continue;
        }
        const r = await conn.api<{ ok: boolean; output?: string; message?: string; error?: string }>(s.path, s.body);
        if (r.ok) done++;
        else failed.push(`${s.label}: ${r.error || r.message || "erro"}`);
      } catch (e) {
        failed.push(`${s.label}: ${(e as Error).message}`);
      }
    }
    setProgress("");
    setBusy(null);
    onMessage(
      failed.length
        ? `Registrei ${done}; não deu em ${failed.length}: ${failed.join("; ")}`
        : `Pronto: ${done} registro(s). Agora reabra as sessões dos agentes (no Claude: /mcp e reconectar beth-ponte).`,
    );
    onFixed();
    await fetchDiag(true);
  };
  const tone = ponteDiagTone(diag);
  const fix = (it: PonteDiagItem) => {
    const req = ponteDiagFixRequest(it);
    if (!req) return;
    const key = `${it.side}|${it.distro ?? ""}|${it.tool}|${it.fix}`;
    setBusy(key);
    void conn
      .api<{ ok: boolean; output?: string; message?: string; error?: string }>(req.path, req.body)
      .then((r) => {
        onMessage(r.ok ? `${ponteDiagWho(it)}: pronto. Reabra a sessão do agente.` : `Não deu: ${r.error || r.message || r.output || "erro"}`);
        onFixed();
        return fetchDiag(true);
      })
      .catch((e) => onMessage(`Não deu: ${(e as Error).message}`))
      .finally(() => setBusy(null));
  };
  return (
    <SettingsPanel className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div
          className={cn(
            "flex-1 text-[13px] font-semibold",
            tone === "ok" ? "text-status-ok" : tone === "warn" ? "text-status-warn" : "text-text-2",
          )}
        >
          {diag.summary}
        </div>
        {allSteps.length > 0 && (
          <SettingsBtn tone="accent" disabled={busy !== null} onClick={() => void fixAll()}>
            {busy === "all" ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
            Registrar tudo
          </SettingsBtn>
        )}
        <SettingsBtn disabled={checking} onClick={() => void fetchDiag(true)}>
          {checking ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
          Verificar de novo
        </SettingsBtn>
      </div>
      {progress && <p className="text-[12px] text-text-2">Registrando: {progress}</p>}
      {(diag.notes ?? []).map((n) => (
        <p key={n} className="text-[12px] text-status-warn">
          {n}
        </p>
      ))}
      {problems.length > 0 && (
        <details open={problems.length <= 3} className="text-[12px]">
          <summary className="cursor-pointer text-text-1">
            {problems.length === 1 ? "1 agente para ver" : `${problems.length} agentes para ver`}
          </summary>
        <ul className="mt-2 space-y-1.5">
          {problems.map((it) => {
            const label = ponteDiagFixLabel(it);
            const key = `${it.side}|${it.distro ?? ""}|${it.tool}|${it.fix}`;
            const folder = ponteDiagFolder(it.cwd);
            return (
              <li key={`${it.side}|${it.distro ?? ""}|${it.pane}|${it.pid ?? 0}`} className="flex flex-wrap items-center gap-2 text-[12px]">
                <span className={cn("min-w-0 flex-1", it.ok ? "text-text-2" : "text-text-1")}>
                  <strong>{ponteDiagWho(it)}</strong>
                  {it.name ? <span className="font-mono"> {it.name}</span> : null}
                  {folder ? <span className="text-text-3"> — {folder}</span> : null}: {it.reason}
                </span>
                {label && (
                  <SettingsBtn tone={it.ok ? undefined : "accent"} disabled={busy !== null} onClick={() => fix(it)}>
                    {busy === key ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
                    {label}
                  </SettingsBtn>
                )}
              </li>
            );
          })}
        </ul>
        </details>
      )}
      <p className="text-[11px] text-text-3">
        Também no terminal: <code>bethstudio-tool.exe ponte diagnostico</code> (no WSL: <code>~/.local/bin/bethstudio-ponte ponte diagnostico</code>).
      </p>
    </SettingsPanel>
  );
}

/** Registrar a ponte no Codex, no Grok ou no Cursor, de um lado (Windows ou WSL). */
function ToolCard(p: {
  conn: Connection;
  tool: PonteTool;
  distros: string[];
  distro: string;
  manual?: { windows: string; wsl: string };
  onMessage: (m: string) => void;
}) {
  const [target, setTarget] = useState<"windows" | "wsl">("windows");
  const [busy, setBusy] = useState(false);
  const [state, setState] = useState<SideState>(null);
  const [result, setResult] = useState<SetupResult | null>(null);
  const run = (action: "add" | "check" | "remove") => {
    setBusy(true);
    setResult(null);
    void p.conn
      .api<SetupResult>("/api/ponte/setup", { tool: p.tool.id, target, distro: p.distro, action })
      .then((r) => {
        setResult(r);
        setState(stateAfter(action, r.ok, r.error));
      })
      .catch((e) => {
        setResult({ ok: false, output: "", error: (e as Error).message });
        setState("error");
      })
      .finally(() => setBusy(false));
  };
  return (
    <SettingsPanel className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex-1 text-[13px] font-semibold text-text-1">{p.tool.label}</div>
        <SideBadge state={state} />
        {p.distros.length > 0 && (
          <select
            className="h-7 bt-field bg-bg-term px-2 text-[12px] text-text-1"
            value={target}
            onChange={(e) => {
              setTarget(e.target.value as "windows" | "wsl");
              setState(null);
              setResult(null);
            }}
          >
            <option value="windows">Windows</option>
            <option value="wsl">WSL ({p.distro})</option>
          </select>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        <SettingsBtn tone="accent" disabled={busy} onClick={() => run("add")}>
          {busy ? <Loader2 size={12} className="mr-1 inline animate-spin" /> : null}
          Registrar
        </SettingsBtn>
        <SettingsBtn disabled={busy} onClick={() => run("check")}>
          Verificar
        </SettingsBtn>
        <SettingsBtn disabled={busy} onClick={() => run("remove")}>
          Remover
        </SettingsBtn>
      </div>
      <p className="text-[11px] text-text-3">Arquivos: {p.tool.files.map((f) => "~/" + f).join(", ")}</p>
      {result && (
        <div className={cn("whitespace-pre-wrap break-words rounded bg-bg-term p-2 font-mono text-[11px]", result.ok ? "text-status-ok" : "text-text-2")}>
          {result.error ? <span className="text-status-err">{result.error}</span> : result.output}
        </div>
      )}
      {p.manual && (
        <details className="text-[12px] text-text-2">
          <summary className="cursor-pointer text-text-1">Prefere fazer à mão? A configuração para colar</summary>
          <div className="mt-2">
            <CommandBox cmd={target === "wsl" ? p.manual.wsl : p.manual.windows} onMessage={p.onMessage} />
          </div>
        </details>
      )}
    </SettingsPanel>
  );
}

/**
 * Agentes do WSL pela ponte Linux: um servidor MCP Linux fala com o Studio
 * pela placa do WSL, sem um bethstudio-tool.exe do Windows (e o console e o
 * wslhost dele) por agente. Precisa de uma regra de entrada no firewall.
 */
function WSLLinuxCard({ conn, view, distro, onDone }: { conn: Connection; view: PonteView; distro: string; onDone: () => void }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const act = (action: string) => {
    setBusy(action);
    setMsg(null);
    conn
      .api<{ ok: boolean; message: string }>("/api/ponte/wsl-linux", { action, distro })
      .then((r) => setMsg({ ok: r.ok, text: r.message }))
      .catch((e: Error) => setMsg({ ok: false, text: e.message }))
      .finally(() => {
        setBusy(null);
        onDone();
      });
  };
  return (
    <div className="space-y-2">
      <SettingsSectionLabel>Agentes do WSL pelo Linux (menos processos no Windows)</SettingsSectionLabel>
      <SettingsHint>
        Hoje cada Claude do WSL roda a ponte como programa do Windows, e cada um leva um processo, um console e um <code>wslhost</code> a mais no Windows. Ligando
        aqui, a ponte do WSL roda dentro do Linux e fala com o Studio pela placa de rede do WSL (porta 47920, só a rede do WSL, com o token do Studio). Precisa de
        uma regra no firewall do Windows, criada uma vez com permissão de administrador. Vale para as sessões abertas depois de ligar.
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow
          label={view.wsl_linux ? "Ligado" : "Desligado"}
          hint={view.wsl_error ? <span className="text-status-err">{view.wsl_error}</span> : view.wsl_url ? `Ouvindo em ${view.wsl_url}` : undefined}
        >
          <div className="flex flex-wrap gap-2">
            <SettingsBtn disabled={!!busy} onClick={() => act("firewall")}>
              {busy === "firewall" ? "Aguardando o Windows…" : "Liberar no firewall"}
            </SettingsBtn>
            <SettingsBtn disabled={!!busy} onClick={() => act("check")}>
              {busy === "check" ? "Testando…" : "Testar"}
            </SettingsBtn>
            {view.wsl_linux ? (
              <SettingsBtn disabled={!!busy} onClick={() => act("off")}>
                Desligar
              </SettingsBtn>
            ) : (
              <SettingsBtn tone="accent" disabled={!!busy} onClick={() => act("on")}>
                {busy === "on" ? "Ligando…" : "Ligar"}
              </SettingsBtn>
            )}
          </div>
        </SettingsRow>
      </SettingsGroup>
      {msg && <p className={cn("text-[12px]", msg.ok ? "text-status-ok" : "text-status-err")}>{msg.text}</p>}
    </div>
  );
}

// Abrir e comandar agentes (ponte_comanda.go): três opções, todas desligadas por padrão.
function PonteCmdSettings({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [v, setV] = useState<PonteCmdView>(PONTE_CMD_OFF);
  useEffect(() => {
    let live = true;
    conn
      .api<PonteCmdView>(ponteCmdPath())
      .then((r) => live && setV(r))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [conn]);
  const set = async (patch: Partial<Record<"comandar" | "qualquer" | "encadear", boolean>>, msg: string) => {
    try {
      setV(await conn.api<PonteCmdView>("/api/ponte/comandar", patch));
      onMessage(msg);
    } catch (e) {
      onMessage((e as Error).message || "Não consegui salvar");
    }
  };
  return (
    <div>
      <SettingsSectionLabel>Abrir e comandar agentes</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Abrir e comandar agentes"
          hint="Um agente abre outro (Claude, Codex…) num terminal novo, lê a tela dele, escreve nele, espera ele ficar pronto e o fecha. Também liga “Pedir revisão” e “Ajudar a resolver conflitos” no painel Mudanças."
        >
          <SettingsSwitch
            on={v.comandar}
            onChange={(on) => void set({ comandar: on }, on ? "Abrir e comandar agentes ligado" : "Abrir e comandar agentes desligado")}
            label="Abrir e comandar agentes"
          />
        </SettingsRow>
        {v.comandar && (
          <>
            <SettingsRow
              label="Permitir comandar qualquer agente"
              hint="Sem esta opção, um agente só lê, escreve e espera os agentes que ele mesmo abriu. Fechar vale sempre só para esses."
            >
              <SettingsSwitch
                on={v.qualquer}
                onChange={(on) => void set({ qualquer: on }, on ? "Comandar qualquer agente ligado" : "Comandar qualquer agente desligado")}
                label="Permitir comandar qualquer agente"
              />
            </SettingsRow>
            <SettingsRow label="Agente aberto pode abrir outro" hint="Sem esta opção, um agente aberto pela ponte não abre outro. Ligada, permite um nível a mais.">
              <SettingsSwitch
                on={v.encadear}
                onChange={(on) => void set({ encadear: on }, on ? "Agente aberto pode abrir outro" : "Agente aberto não abre outro")}
                label="Agente aberto pode abrir outro"
              />
            </SettingsRow>
          </>
        )}
      </SettingsGroup>
      <SettingsHint>
        Ferramentas novas na ponte: <code>ponte_abrir_agente</code>, <code>ponte_ler_tela</code>, <code>ponte_escrever_agente</code>,{" "}
        <code>ponte_esperar_estado</code> e <code>ponte_fechar_agente</code> (no terminal: <code>ponte abrir | tela | escrever | esperar-estado | fechar</code>).
        Aparecem nas sessões abertas depois de ligar. No máximo 4 agentes abertos por agente; terminais seus nunca são fechados pela ponte. Cada ação vai para o
        events.log, sem o texto. O cartão do terminal mostra “aberto por …”.
        {v.agents.length > 0 && ` Abertos agora: ${v.agents.map((a) => `#${a.pane} ${a.name} (por ${a.owner_name})`).join(", ")}.`}
      </SettingsHint>
    </div>
  );
}

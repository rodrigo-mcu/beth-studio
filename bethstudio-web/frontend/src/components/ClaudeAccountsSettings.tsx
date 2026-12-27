import { useCallback, useEffect, useState } from "react";
import { Copy, ExternalLink, Loader2, Pencil, Plus, RefreshCw, Trash2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { ageText } from "@/lib/usageLimits";
import { hiddenText, pctText, windowLevel, windowRenew, type AiHiddenProfile } from "@/lib/aiAccounts";
import {
  cleanCode,
  codeLooksValid,
  loginActive,
  loginCanRetry,
  loginStepText,
  nickError,
  statusText,
  type ClaudeAccountsResp,
  type ClaudeStoredAccount,
} from "@/lib/claudeAccounts";
import { saveAiAccountsPref, useAiAccountsPref } from "@/lib/aiAccountsPref";
import { saveClaudeAccountTerminalPref, useClaudeAccountTerminalPref } from "@/lib/claudeAccountsPref";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

/**
 * Configurações › Contas de IA: as contas Claude logadas no Studio (adicionar com
 * o login do próprio Claude, apelido, remover) e o uso de cada uma.
 */

const TEXT = { ok: "text-text-1", warn: "text-status-warn", err: "text-status-err", none: "text-text-3" } as const;
const INPUT = "min-w-0 flex-1 rounded border border-border bg-bg-term px-2 py-1 text-[12.5px]";

function UsageCells({ a, now }: { a: ClaudeStoredAccount; now: number }) {
  const u = a.usage;
  if (!u) {
    return <span className="text-[11.5px] text-text-3">{a.pending ? "lendo o uso…" : a.error || "uso ainda não lido"}</span>;
  }
  const [five, week] = [u.windows.find((w) => w.key === "5h"), u.windows.find((w) => w.key === "semana")];
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11.5px]">
      {[["5 h", five] as const, ["Semana", week] as const].map(([k, w]) => (
        <span key={k} title={w ? windowRenew(w, now) : undefined}>
          <span className="text-text-3">{k} </span>
          <span className={cn("font-semibold tabular-nums", TEXT[windowLevel(w)])}>{pctText(w)}</span>
        </span>
      ))}
      {statusText(u) && <span className={cn("rounded px-1.5 text-[10.5px]", u.status === "exhausted" ? "bg-status-err/15 text-status-err" : "bg-status-warn/15 text-status-warn")}>{statusText(u)}</span>}
      <span className="text-text-3">lido {ageText(u.at, now)}</span>
      {a.error && <span className="text-text-3">· {a.error}</span>}
    </span>
  );
}

function AccountRow({
  a,
  now,
  all,
  onChanged,
  onMessage,
  conn,
}: {
  a: ClaudeStoredAccount;
  now: number;
  all: ClaudeStoredAccount[];
  onChanged: (r: ClaudeAccountsResp) => void;
  onMessage: (m: string) => void;
  conn: Connection;
}) {
  const [editing, setEditing] = useState(false);
  const [nick, setNick] = useState(a.nick);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const err = editing ? nickError(nick, all, a.id) : null;
  const call = (path: string, body: unknown, ok?: string) => {
    setBusy(true);
    conn
      .api<ClaudeAccountsResp>(path, body)
      .then((r) => {
        onChanged(r);
        if (ok) onMessage(ok);
      })
      .catch((e: Error) => onMessage(e.message))
      .finally(() => setBusy(false));
  };
  return (
    <SettingsRow
      label={
        editing ? (
          <span className="flex items-center gap-2">
            <input className={INPUT} value={nick} maxLength={40} autoFocus onChange={(e) => setNick(e.target.value)} aria-label="Apelido" />
          </span>
        ) : (
          a.nick
        )
      }
      hint={editing ? err || "Só muda o nome que aparece no Studio." : <UsageCells a={a} now={now} />}
    >
      {editing ? (
        <>
          <SettingsBtn
            tone="accent"
            disabled={!!err || busy || nick.trim() === a.nick}
            onClick={() => {
              setEditing(false);
              call("/api/claude-accounts/rename", { id: a.id, nick: nick.trim() });
            }}
          >
            Salvar
          </SettingsBtn>
          <SettingsBtn
            onClick={() => {
              setEditing(false);
              setNick(a.nick);
            }}
          >
            Cancelar
          </SettingsBtn>
        </>
      ) : confirm ? (
        <>
          <SettingsBtn tone="danger" disabled={busy} onClick={() => call("/api/claude-accounts/remove", { id: a.id }, `Conta "${a.nick}" removida do Studio.`)}>
            Remover mesmo
          </SettingsBtn>
          <SettingsBtn onClick={() => setConfirm(false)}>Não</SettingsBtn>
        </>
      ) : (
        <>
          <SettingsBtn title="Ler o uso desta conta agora" disabled={busy || a.pending} onClick={() => call("/api/claude-accounts/refresh", { id: a.id })}>
            <RefreshCw size={12} className={cn(a.pending && "animate-spin motion-reduce:animate-none")} />
          </SettingsBtn>
          <SettingsBtn title="Mudar o apelido" onClick={() => setEditing(true)}>
            <Pencil size={12} />
          </SettingsBtn>
          <SettingsBtn title="Remover a conta e apagar o token do cofre" tone="danger" onClick={() => setConfirm(true)}>
            <Trash2 size={12} />
          </SettingsBtn>
        </>
      )}
    </SettingsRow>
  );
}

/** O passo a passo de "Adicionar conta". */
function AddAccount({
  conn,
  v,
  onChanged,
  onMessage,
}: {
  conn: Connection;
  v: ClaudeAccountsResp;
  onChanged: () => void;
  onMessage: (m: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [nick, setNick] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const l = v.login;
  const active = loginActive(l);
  const finished = l && !active && (l.state === "done" || l.state === "error");
  const run = (path: string, body: unknown) => {
    setBusy(true);
    setErr(null);
    return conn
      .api(path, body)
      .then(() => onChanged())
      .catch((e: Error) => setErr(e.message))
      .finally(() => setBusy(false));
  };

  if (active && l) {
    return (
      <SettingsGroup>
        <SettingsRow label={`Adicionando "${l.nick}"`} hint={loginStepText(l, v.now)}>
          {l.state !== "link" && <Loader2 size={14} className="animate-spin text-text-2 motion-reduce:animate-none" />}
          <SettingsBtn disabled={busy} onClick={() => void run("/api/claude-accounts/login/cancel", {})}>
            Cancelar
          </SettingsBtn>
        </SettingsRow>
        {l.state === "link" && l.url && (
          <>
            <SettingsRow
              label="1. Abra o link de autorização"
              hint="Ele abre no navegador padrão deste PC. A conta autorizada é a que estiver logada em claude.ai nesse navegador: confira antes de autorizar."
            >
              <SettingsBtn tone="accent" onClick={() => void conn.api("/api/claude-accounts/login/open", {}).catch((e: Error) => setErr(e.message))}>
                <ExternalLink size={12} className="mr-1 inline" />
                Abrir no navegador
              </SettingsBtn>
              <SettingsBtn title="Copiar o link" onClick={() => void copyText(l.url!).then((ok) => onMessage(ok ? "Link copiado" : "Não consegui copiar"))}>
                <Copy size={12} />
              </SettingsBtn>
            </SettingsRow>
            <SettingsRow label="2. Cole o código" hint="Depois de autorizar, a página mostra um código. Cole aqui; ele vai só para o Claude que está fazendo o login.">
              <input
                className={cn(INPUT, "font-mono")}
                value={code}
                spellCheck={false}
                autoComplete="off"
                placeholder="código"
                aria-label="Código de autorização"
                onChange={(e) => setCode(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && codeLooksValid(code)) void run("/api/claude-accounts/login/code", { code: cleanCode(code) }).then(() => setCode(""));
                }}
              />
              <SettingsBtn
                tone="accent"
                disabled={busy || !codeLooksValid(code)}
                onClick={() => void run("/api/claude-accounts/login/code", { code: cleanCode(code) }).then(() => setCode(""))}
              >
                Concluir
              </SettingsBtn>
            </SettingsRow>
          </>
        )}
        {err && <SettingsRow label={<span className="text-status-err">{err}</span>} />}
      </SettingsGroup>
    );
  }

  const nickErr = nick ? nickError(nick, v.accounts) : null;
  return (
    <>
      {finished && l && (
        <SettingsHint className={cn("mb-2", l.state === "error" && "text-status-err")}>{loginStepText(l, v.now)}</SettingsHint>
      )}
      {finished && l && l.tail && l.tail.length > 0 && (
        <pre className="mb-2 max-h-40 overflow-auto whitespace-pre-wrap rounded border border-border bg-bg-panel p-2 font-mono text-[11px] text-text-2" aria-label="Últimas linhas do Claude">
          {l.tail.join("\n")}
        </pre>
      )}
      {finished && loginCanRetry(l) && (
        <div className="mb-2">
          <SettingsBtn tone="accent" disabled={busy || !v.has_claude} onClick={() => void run("/api/claude-accounts/login", { nick: l!.nick })}>
            Tentar de novo
          </SettingsBtn>
          {err && !open && <span className="ml-2 text-[12px] text-status-err">{err}</span>}
        </div>
      )}
      {!open ? (
        <SettingsBtn tone="accent" disabled={!v.has_claude} onClick={() => setOpen(true)} title={v.has_claude ? undefined : "O comando claude não foi encontrado neste PC"}>
          <Plus size={12} className="mr-1 inline" />
          Adicionar conta Claude
        </SettingsBtn>
      ) : (
        <SettingsGroup>
          <SettingsRow
            label="Apelido da conta"
            hint={
              nickErr ||
              "Antes de continuar, entre em claude.ai no navegador com a conta que quer adicionar (o navegador pode abrir sozinho e, já logado, concluir o login sem pedir código). O Studio roda o login do próprio Claude Code numa pasta temporária, apagada no fim."
            }
          >
            <input
              className={INPUT}
              value={nick}
              maxLength={40}
              autoFocus
              placeholder="ex.: trabalho"
              aria-label="Apelido da conta"
              onChange={(e) => setNick(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && nick && !nickErr) void run("/api/claude-accounts/login", { nick: nick.trim() }).then(() => setNick(""));
              }}
            />
            <SettingsBtn tone="accent" disabled={busy || !nick || !!nickErr} onClick={() => void run("/api/claude-accounts/login", { nick: nick.trim() }).then(() => setNick(""))}>
              Começar
            </SettingsBtn>
            <SettingsBtn onClick={() => setOpen(false)}>Fechar</SettingsBtn>
          </SettingsRow>
          {err && <SettingsRow label={<span className="text-status-err">{err}</span>} />}
        </SettingsGroup>
      )}
    </>
  );
}

/** Perfis detectados que a pessoa tirou da lista de Contas de IA (nada foi apagado). */
function HiddenProfiles({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [list, setList] = useState<AiHiddenProfile[] | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    conn
      .api<{ hidden: AiHiddenProfile[] }>("/api/ai-accounts/hidden")
      .then((r) => setList(r.hidden))
      .catch(() => setList([]));
  }, [conn]);
  if (!list || list.length === 0) return null;
  const show = (h: AiHiddenProfile) => {
    setBusy(true);
    conn
      .api<{ hidden: AiHiddenProfile[] }>("/api/ai-accounts/unhide", { id: h.id })
      .then((r) => {
        setList(r.hidden);
        onMessage(`${h.label} volta a aparecer em Contas de IA.`);
      })
      .catch((e: Error) => onMessage(e.message))
      .finally(() => setBusy(false));
  };
  return (
    <div>
      <SettingsSectionLabel>Perfis ocultos</SettingsSectionLabel>
      <SettingsGroup>
        {list.map((h) => (
          <SettingsRow key={h.id} label={hiddenText(h)} hint="Tirado da lista de Contas de IA. Nada do perfil foi apagado.">
            <SettingsBtn disabled={busy} onClick={() => show(h)}>
              Mostrar de novo
            </SettingsBtn>
          </SettingsRow>
        ))}
      </SettingsGroup>
    </div>
  );
}

export function ClaudeAccountsSettings({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [v, setV] = useState<ClaudeAccountsResp | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const sidebarOn = useAiAccountsPref();
  const terminalOn = useClaudeAccountTerminalPref();
  const load = useCallback(
    (probe: boolean) =>
      conn
        .api<ClaudeAccountsResp>(`/api/claude-accounts${probe ? "?probe=1" : ""}`)
        .then((r) => {
          setV(r);
          setErr(null);
        })
        .catch((e: Error) => setErr(e.message)),
    [conn],
  );
  useEffect(() => {
    void load(true);
  }, [load]);
  // enquanto há login ou leitura em andamento, relê a cada 1,5 s
  const busy = !!v && (loginActive(v.login) || v.accounts.some((a) => a.pending));
  useEffect(() => {
    if (!busy) return;
    const t = window.setTimeout(() => void load(false), 1500);
    return () => window.clearTimeout(t);
  }, [busy, v, load]);

  if (err && !v) return <SettingsHint className="text-status-err">Não consegui ler as contas: {err}</SettingsHint>;
  if (!v) return <SettingsHint>Carregando…</SettingsHint>;
  return (
    <div className="flex flex-col gap-5">
      <div>
        <SettingsSectionLabel>Contas Claude guardadas no Studio</SettingsSectionLabel>
        {v.accounts.length > 0 ? (
          <SettingsGroup>
            {v.accounts.map((a) => (
              <AccountRow key={a.id} a={a} now={v.now} all={v.accounts} conn={conn} onChanged={setV} onMessage={onMessage} />
            ))}
          </SettingsGroup>
        ) : (
          <SettingsHint>Nenhuma conta guardada. A conta em que o Claude Code deste PC está logado já aparece na lateral sem precisar adicionar.</SettingsHint>
        )}
        <div className="mt-2">
          <AddAccount conn={conn} v={v} onChanged={() => void load(false)} onMessage={onMessage} />
        </div>
        <SettingsHint className="mt-2">
          Cada conta guarda um token de longa duração do Claude Code no {v.vault}; ele nunca vai para arquivo aberto, log ou para esta página. O uso (5 h e semana) vem de uma
          chamada mínima ao Claude com o token da conta (modelo mais leve, sem ferramentas, custo de uma fração de centavo), no máximo a cada 10 min por conta.
          {!v.has_claude && " O comando claude não foi encontrado neste PC: instale o Claude Code para adicionar contas."}
        </SettingsHint>
      </div>
      <HiddenProfiles conn={conn} onMessage={onMessage} />
      <div>
        <SettingsSectionLabel>Onde aparecem</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label="Mostrar as cotas das contas de IA na lateral"
            hint="O mesmo interruptor de Aparência › Avisos de agente: um bloco Contas de IA na barra lateral com todas as contas, as guardadas aqui e as dos perfis do Claude Code, Codex, Cursor, Grok, Gemini e OpenCode Go deste PC."
          >
            <SettingsSwitch on={sidebarOn} onChange={saveAiAccountsPref} label="Mostrar as cotas das contas de IA na lateral" />
          </SettingsRow>
          {v.terminal && (
            <SettingsRow
              label="Abrir o Claude com uma conta guardada"
              hint="No Novo terminal, com o agente Claude e um PowerShell ou Prompt de comando, aparece a escolha da conta. O token vai só para o ambiente daquele Claude, lido do cofre na hora; a linha digitada no terminal não tem o token."
            >
              <SettingsSwitch on={terminalOn} onChange={saveClaudeAccountTerminalPref} label="Abrir o Claude com uma conta guardada" />
            </SettingsRow>
          )}
        </SettingsGroup>
      </div>
    </div>
  );
}

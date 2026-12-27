import { useState } from "react";
import { ChevronDown, ChevronRight, ExternalLink, Loader2, RefreshCw } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { accountMatches, goKeyMode, removeStoredCall, splitNoLogin, subscriptionOrder, textMatches, type AiAccount } from "@/lib/aiAccounts";
import { saveAiAccountsPref, useAiAccountsPref } from "@/lib/aiAccountsPref";
import { openExternal } from "@/lib/links";
import { isRemote } from "@/lib/remote";
import { cn } from "@/lib/utils";
import { AccountCard, AccountIcon, NoLoginFooter, aiAccountsChanged, useAiAccounts, type AiAccountsState } from "./AiAccounts";
import { ClaudeAccountsSettings } from "./ClaudeAccountsSettings";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

/**
 * "Assinaturas e consumo", no topo de Configurações › Provedores de IA: um cartão
 * por conta deste PC com o consumo, a chave do OpenCode Go e, recolhido, o resto
 * (contas Claude guardadas, perfis ocultos).
 */

const CONSOLE_URL = "https://opencode.ai/console";

interface Props {
  conn: Connection;
  /** o texto da busca da página */
  q: string;
  onMessage: (m: string) => void;
}

export function AiSubscriptions(p: Props) {
  if (isRemote()) return p.q.trim() ? null : <SettingsHint>As assinaturas e o consumo aparecem só no Studio do PC.</SettingsHint>;
  return <Subscriptions {...p} />;
}

function Subscriptions({ conn, q, onMessage }: Props) {
  const s = useAiAccounts(conn);
  const sidebarOn = useAiAccountsPref();
  const [more, setMore] = useState(false);
  const searching = q.trim() !== "";
  const now = s.v?.now ?? 0;
  const all = splitNoLogin(s.v?.accounts ?? []);
  const cards = subscriptionOrder(all.shown.filter((a) => accountMatches(a, q)));
  const withUsage = cards.filter((a) => a.windows?.length || a.pending).length;
  const noLogin = all.noLogin.filter((a) => accountMatches(a, q));
  const goAccount = all.shown.find((a) => a.tool === "opencode");
  const goEmpty = !!s.v && !goAccount && textMatches("OpenCode Go assinatura consumo chave", q);
  const showMore = !searching || textMatches("Claude contas guardadas perfis ocultos", q);
  if (searching && !cards.length && !noLogin.length && !goEmpty && !showMore) return null;
  const card = (a: AiAccount) => (
    <AccountCard key={a.id} a={a} now={now} s={s} showTool>
      {a === goAccount && <GoKey a={a} s={s} />}
    </AccountCard>
  );
  return (
    <section className="space-y-2 pb-3" data-testid="ai-subscriptions">
      <div className="flex items-center justify-between gap-2">
        <SettingsSectionLabel>Assinaturas e consumo</SettingsSectionLabel>
        <SettingsBtn disabled={s.busy} onClick={() => void s.load(true)}>
          <RefreshCw size={12} className={cn(s.busy && "animate-spin motion-reduce:animate-none")} /> Atualizar
        </SettingsBtn>
      </div>
      {s.err && <SettingsHint className="text-status-err">Não consegui ler o consumo: {s.err}</SettingsHint>}
      {!s.v && !s.err && <SettingsHint>Lendo as contas deste PC…</SettingsHint>}
      {(cards.length > 0 || goEmpty) && (
        <div className="grid items-start gap-2 md:grid-cols-2">
          {cards.slice(0, withUsage).map(card)}
          {goEmpty && (
            <div className="rounded-md border border-border bg-bg-panel p-2.5">
              <div className="flex items-center gap-2 text-[13px] font-semibold text-text-1">
                <AccountIcon tool="opencode" size={16} />
                <span className="min-w-0 flex-1 truncate">OpenCode Go</span>
                <span className="text-[11px] font-normal text-text-3">não conectado</span>
              </div>
              <GoKey s={s} />
            </div>
          )}
          {cards.slice(withUsage).map(card)}
        </div>
      )}
      {noLogin.length > 0 && <NoLoginFooter accounts={noLogin} now={now} s={s} />}
      {!searching && (
        <SettingsGroup>
          <SettingsRow label="Mostrar na lateral" hint="O consumo de cada conta no pé da barra lateral.">
            <SettingsSwitch on={sidebarOn} onChange={saveAiAccountsPref} label="Mostrar o consumo na lateral" />
          </SettingsRow>
        </SettingsGroup>
      )}
      {showMore && (
        <>
          <button
            type="button"
            className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1"
            aria-expanded={more}
            onClick={() => setMore(!more)}
          >
            {more ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
            Adicionar outra conta Claude e opções avançadas
          </button>
          {more && (
            <div className="pt-1">
              <ClaudeAccountsSettings conn={conn} onMessage={onMessage} />
            </div>
          )}
        </>
      )}
    </section>
  );
}

/** Conectar, trocar e remover a chave do OpenCode Go. A chave nunca volta para a tela. */
function GoKey({ a, s }: { a?: AiAccount; s: AiAccountsState }) {
  const mode = goKeyMode(a);
  const [editing, setEditing] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const open = editing || mode !== "ok";
  const call = (path: string, body: unknown) => {
    setBusy(true);
    setErr(null);
    s.conn
      .api(path, body)
      .then(() => {
        setKey("");
        setEditing(false);
        setConfirm(false);
        aiAccountsChanged();
      })
      .catch((e: Error) => setErr(e.message.charAt(0).toUpperCase() + e.message.slice(1)))
      .finally(() => setBusy(false));
  };
  const connect = () => {
    if (key.trim() && !busy) call("/api/ai-accounts/opencode/key", { key: key.trim() });
  };
  const remove = () => {
    if (!a) return;
    const c = removeStoredCall(a);
    call(c.path, c.body);
  };
  return (
    <div className="mt-2 space-y-1.5">
      {open && (
        <>
          <div className="flex items-center gap-1.5">
            <input
              type="password"
              autoComplete="off"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && connect()}
              placeholder={a ? "Cole a chave nova" : "Cole a chave do OpenCode Go"}
              aria-label="Chave do OpenCode Go"
              className="h-7 min-w-0 flex-1 bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none"
            />
            <SettingsBtn tone="accent" disabled={busy || !key.trim()} onClick={connect}>
              {busy && <Loader2 size={12} className="animate-spin motion-reduce:animate-none" />} Conectar
            </SettingsBtn>
          </div>
          {err && <p className="text-[11.5px] text-status-err">{err}</p>}
          <p className="text-[11px] text-text-3">Serve só para o Studio ler o consumo; o login do OpenCode não muda.</p>
        </>
      )}
      {!open && err && <p className="text-[11.5px] text-status-err">{err}</p>}
      <div className="flex flex-wrap items-center gap-1.5">
        {confirm ? (
          <>
            <SettingsBtn tone="danger" disabled={busy} onClick={remove}>
              Remover mesmo
            </SettingsBtn>
            <SettingsBtn onClick={() => setConfirm(false)}>Não</SettingsBtn>
          </>
        ) : (
          <>
            {mode === "ok" && <SettingsBtn onClick={() => setEditing(!editing)}>{editing ? "Cancelar" : "Trocar chave"}</SettingsBtn>}
            {a?.stored && !editing && <SettingsBtn onClick={() => setConfirm(true)}>Remover chave</SettingsBtn>}
          </>
        )}
        {open && (
          <button type="button" className="flex items-center gap-1 text-[11px] text-accent-text hover:underline" title={CONSOLE_URL} onClick={() => void openExternal(s.conn, CONSOLE_URL).catch((e: Error) => setErr(e.message))}>
            <ExternalLink size={11} /> Criar chave no console do OpenCode
          </button>
        )}
      </div>
    </div>
  );
}

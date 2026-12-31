import { useEffect, useState } from "react";
import { Settings } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { mergeBalance, studioBalance, studioCards, type BalanceState, type StudioCard } from "@/lib/aiAccountsStudio";
import { chooseCstTab, statusText, type RouterView } from "@/lib/claudeRouter";
import { providerHost, type CstView, type KeyTone } from "@/lib/claudeStudio";
import { openClaudeStudio } from "@/lib/claudeStudioHook";
import { ageText } from "@/lib/usageLimits";
import { SpendHost, SpendName } from "./ProviderSpend";
import { ToolIcon } from "./ToolIcon";
import { AccountIcon } from "./AiAccounts";

// O grupo "Claude Studio" do card "Contas de IA". Montado só com o card aberto: lê ao abrir e no
// "Atualizar" (reload muda), sem consulta periódica. Falha ou API ausente: o grupo não aparece.

const BADGE = "rounded px-1.5 py-[1px] text-[10.5px]";
const TONE: Record<KeyTone, string> = {
  ok: "bg-status-ok/15 font-semibold text-status-ok",
  bad: "bg-status-err/15 font-semibold text-status-err",
  none: "bg-status-warn/15 font-semibold text-status-warn",
  idle: "bg-bg-hover text-text-2",
};

export function AiAccountsStudio({ conn, reload, onClose }: { conn: Connection; reload: number; onClose: () => void }) {
  const [view, setView] = useState<CstView | null>(null);
  const [router, setRouter] = useState<RouterView | null>(null);
  const [balance, setBalance] = useState<BalanceState>("reading");
  useEffect(() => {
    let alive = true;
    setBalance("reading");
    conn
      .api<CstView>("/api/claude-studio")
      .then((v) => {
        if (!alive || !Array.isArray(v?.providers)) return;
        setView(v);
        if (!v.providers.some((p) => p.has_key || p.helper_sides.length > 0)) return setBalance("done");
        conn
          .api<CstView>("/api/claude-studio/balance", {})
          .then((b) => {
            if (!alive) return;
            setView((cur) => (cur ? mergeBalance(cur, b) : cur));
            setBalance("done");
          })
          .catch(() => alive && setBalance("failed"));
      })
      .catch(() => undefined);
    conn
      .api<RouterView>("/api/claude-studio/router")
      .then((r) => alive && setRouter(r))
      .catch(() => alive && setRouter(null));
    return () => {
      alive = false;
    };
  }, [conn, reload]);

  const now = Math.floor(Date.now() / 1000);
  const cards = studioCards(view, router, now);
  if (cards.length === 0) return null;
  const status = router?.on ? statusText(router) : null;
  return (
    <section className="mt-2 first:mt-0" data-testid="ai-accounts-studio">
      <div className="mb-1.5 flex items-center gap-1.5 text-[12px] font-semibold text-text-2">
        <ToolIcon tool="claude" size={13} />
        Claude Studio
        <span className="font-normal text-text-3">{cards.length === 1 ? "1 provedor" : `${cards.length} provedores`}</span>
        <button
          type="button"
          className="ml-auto flex items-center gap-1 rounded px-1 font-normal text-text-3 hover:bg-bg-hover hover:text-text-1"
          title="Abrir Configurações › Claude Studio"
          onClick={() => {
            onClose();
            chooseCstTab("provedores");
            openClaudeStudio();
          }}
        >
          <Settings size={12} aria-hidden />
          Configurar
        </button>
      </div>
      {status && (
        <div className={cn("mb-1.5 text-[11px]", status.tone === "bad" ? "text-status-err" : "text-text-3")}>Beth Studio Router: {status.text}</div>
      )}
      <div className="grid gap-2" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(240px, 1fr))" }}>
        <SpendHost conn={conn} providers={view?.providers ?? []}>
          {cards.map((c) => (
            <ProviderCard key={c.p.id} c={c} balance={balance} now={now} />
          ))}
        </SpendHost>
      </div>
    </section>
  );
}

function ProviderCard({ c: { p, key, usedIn, serving, resting, stopped }, balance, now }: { c: StudioCard; balance: BalanceState; now: number }) {
  const money = studioBalance(p, balance);
  return (
    <div className={cn("rounded-md border bg-bg-panel p-2.5", usedIn.length || serving.length ? "border-accent/60" : "border-border")}>
      <div className="flex items-start gap-2">
        {p.catalog?.startsWith("opencode") ? (
          <span className="mt-0.5 shrink-0">
            <AccountIcon tool="opencode" size={16} />
          </span>
        ) : (
          <span aria-hidden className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded bg-text-2 text-[10px] font-bold leading-none text-bg-panel">
            {p.name.trim().charAt(0).toUpperCase() || "?"}
          </span>
        )}
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold text-text-1" title={p.name}>
            <SpendName id={p.id} icon>
              {p.name}
            </SpendName>
          </div>
          <div className="truncate text-[11px] text-text-3" title={p.base_url}>
            {providerHost(p.base_url)}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          {usedIn.length > 0 && <span className={cn(BADGE, "bg-accent/15 font-semibold text-accent-text")}>em uso</span>}
          {serving.length > 0 && <span className={cn(BADGE, "bg-accent/15 font-semibold text-accent-text")}>atendendo</span>}
          {stopped && <span className={cn(BADGE, TONE.none)}>{stopped}</span>}
          <span className={cn(BADGE, TONE[key.tone])}>{key.text}</span>
        </div>
      </div>
      <dl className="mt-2 grid grid-cols-[76px_1fr] gap-x-2 gap-y-1 text-[11.5px]">
        <dt className="text-text-2">Saldo</dt>
        <dd className={money.has ? "text-text-1" : "text-text-3"}>{money.text}</dd>
        {usedIn.length > 0 && (
          <>
            <dt className="text-text-2">Em uso em</dt>
            <dd className="text-text-1">{usedIn.join(", ")}</dd>
          </>
        )}
        {serving.length > 0 && (
          <>
            <dt className="text-text-2">Atendendo</dt>
            <dd className="text-text-1">{serving.join(", ")}</dd>
          </>
        )}
        {resting.length > 0 && (
          <>
            <dt className="text-text-2">Parado</dt>
            <dd className="text-status-warn">
              {resting.map((r) => (
                <div key={r}>{r}</div>
              ))}
            </dd>
          </>
        )}
      </dl>
      {p.test && !p.test.ok && key.tone === "bad" && <p className="mt-2 break-words text-[11.5px] text-status-err">{p.test.msg}</p>}
      {p.test && (key.tone === "ok" || key.tone === "bad") && <div className="mt-2 text-[10.5px] text-text-3">Testado {ageText(p.test.at, now)}</div>}
    </div>
  );
}

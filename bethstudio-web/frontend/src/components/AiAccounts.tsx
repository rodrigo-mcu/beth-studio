import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { ChevronDown, ChevronRight, MoreHorizontal, RefreshCw, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { ageText } from "@/lib/usageLimits";
import {
  accountPeak,
  anyPending,
  accountTitle,
  groupByTool,
  mainWindows,
  pctText,
  profileText,
  removeActions,
  removeStoredCall,
  splitNoLogin,
  AI_ACCOUNTS_CHANGED,
  AI_TOOL_NAME,
  windowLevel,
  windowPct,
  windowRenew,
  type AccountTool,
  type AiAccount,
  type AiAccountsResp,
  type AiWindow,
  type Level,
} from "@/lib/aiAccounts";
import { ToolIcon } from "./ToolIcon";
import { AiAccountsStudio } from "./AiAccountsStudio";

/**
 * "Contas de IA" (opção em Configurações › Provedores de IA, desligada por padrão):
 * a cota de cada conta Claude, Codex, Cursor, Grok, Gemini e OpenCode Go deste PC.
 * - lateral aberta: um bloco no pé da lista, agrupado por ferramenta, uma
 *   linha por conta com as barrinhas de 5 h e da semana (e do mês, no OpenCode Go);
 * - lateral recolhida: um anel por conta com a pior janela;
 * - passar o mouse: e-mail, perfil, plano, limites e renovação;
 * - clique: popover com um card por conta e o botão Atualizar; cada card tem
 *   "Remover da lista" (perfil: só oculta; conta guardada: apaga o token);
 *   depois das ferramentas, os provedores do Claude Studio (AiAccountsStudio.tsx);
 * - perfis sem login nenhum ficam fora da lateral e recolhidos no rodapé do
 *   popover ("N perfis sem login").
 * Lê /api/ai-accounts a cada 5 min (parado com a janela escondida) e ao abrir
 * o popover; o servidor segura a API de cada conta (no máximo a cada 4 min).
 */

const POLL_MS = 5 * 60 * 1000;
const PENDING_MS = 5000;
const FILL: Record<Level, string> = { ok: "bg-accent", warn: "bg-status-warn", err: "bg-status-err", none: "bg-transparent" };
const TEXT: Record<Level, string> = { ok: "text-text-1", warn: "text-status-warn", err: "text-status-err", none: "text-text-3" };
const RING: Record<Level, string> = {
  ok: "rgb(var(--bt-accent))",
  warn: "rgb(var(--bt-warn))",
  err: "rgb(var(--bt-err))",
  none: "transparent",
};
const FOLD_KEY = "bethstudio.aiAccounts.folded";

/** Uma conta entrou, saiu ou mudou: a lateral e as Configurações releem. */
export function aiAccountsChanged() {
  window.dispatchEvent(new Event(AI_ACCOUNTS_CHANGED));
}

export type AiAccountsState = ReturnType<typeof useAiAccounts>;

export function useAiAccounts(conn: Connection) {
  const [v, setV] = useState<AiAccountsResp | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const load = useCallback(
    (refresh: boolean) => {
      setBusy(true);
      return conn
        .api<AiAccountsResp>(`/api/ai-accounts${refresh ? "?refresh=1" : ""}`)
        .then((r) => {
          setV(r);
          setErr(null);
        })
        .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
        .finally(() => setBusy(false));
    },
    [conn],
  );
  useEffect(() => {
    let stop = false;
    let t = 0;
    const tick = () => {
      if (stop) return;
      if (document.visibilityState !== "hidden") void load(false);
      t = window.setTimeout(tick, POLL_MS);
    };
    // a primeira leitura vale mesmo com a janela escondida; ao voltar, relê
    void load(false);
    t = window.setTimeout(tick, POLL_MS);
    const back = () => {
      if (document.visibilityState !== "hidden") void load(false);
    };
    document.addEventListener("visibilitychange", back);
    return () => {
      stop = true;
      document.removeEventListener("visibilitychange", back);
      window.clearTimeout(t);
    };
  }, [load]);
  useEffect(() => {
    const f = () => void load(false);
    window.addEventListener(AI_ACCOUNTS_CHANGED, f);
    return () => window.removeEventListener(AI_ACCOUNTS_CHANGED, f);
  }, [load]);
  // conta guardada no Studio sendo lida: pergunta de novo em seguida
  const pending = !!v && anyPending(v.accounts);
  useEffect(() => {
    if (!pending) return;
    const t = window.setTimeout(() => void load(false), PENDING_MS);
    return () => window.clearTimeout(t);
  }, [pending, v, load]);
  return { v, busy, err, load, conn };
}

/** Marca da ferramenta; a do OpenCode só existe aqui (não é um AgentTool). */
export function AccountIcon({ tool, size }: { tool: AccountTool; size: number }) {
  if (tool !== "opencode") return <ToolIcon tool={tool} size={size} />;
  return (
    <svg viewBox="0 0 24 24" aria-hidden width={size} height={size} className="bt-tool-icon shrink-0">
      <path fill="currentColor" fillRule="evenodd" d="M4 2h16v20H4zM8 6v12h8V6z" />
      <path fill="currentColor" opacity="0.45" d="M8 11h8v7H8z" />
    </svg>
  );
}

/** Barrinha fina de uma janela; tracejada quando não há leitura. */
function MiniBar({ w, className }: { w?: AiWindow; className?: string }) {
  const pct = windowPct(w);
  return (
    <span className={cn("relative block h-[3px] overflow-hidden rounded-full bg-bg-hover", className)}>
      {pct !== null && <span className={cn("absolute inset-y-0 left-0 rounded-full", FILL[windowLevel(w)])} style={{ width: `${Math.max(3, pct)}%` }} />}
    </span>
  );
}

function ActiveDot({ on }: { on?: boolean }) {
  return (
    <span
      className={cn("h-1.5 w-1.5 shrink-0 rounded-full", on ? "bg-accent" : "bg-transparent ring-1 ring-inset ring-border-strong")}
      title={on ? "Em uso" : undefined}
    />
  );
}

/** Linha de uma conta na lateral aberta: rótulo e as janelas empilhadas. */
function Row({ a, now, onOpen }: { a: AiAccount; now: number; onOpen: (el: HTMLElement) => void }) {
  const { short, week, month } = mainWindows(a);
  const bars: [string, AiWindow | undefined][] = [["5h", short], ["sem", week]];
  if (month) bars.push(["mês", month]);
  const title = accountTitle(a, now);
  const empty = !a.windows?.length;
  return (
    <button
      type="button"
      className="group flex w-full items-center gap-1.5 rounded px-1.5 py-[3px] text-left hover:bg-bg-hover focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent"
      title={title}
      aria-label={title.replace(/\n/g, ". ")}
      onClick={(e) => onOpen(e.currentTarget)}
    >
      <ActiveDot on={a.active} />
      <span className={cn("min-w-0 flex-1 truncate text-[12px]", a.active ? "font-semibold text-text-1" : "text-text-2")}>{a.label}</span>
      {empty ? (
        <span className="shrink-0 text-[10px] text-text-3">{a.pending ? "lendo…" : "sem dados"}</span>
      ) : (
        <span className="grid shrink-0 grid-cols-[auto_44px_28px] items-center gap-x-1 gap-y-[2px] text-[9.5px] leading-[10px]">
          {bars.map(([k, w]) => (
            <span key={k} className="contents">
              <span className="text-text-3">{k}</span>
              <MiniBar w={w} />
              <span className={cn("text-right font-semibold tabular-nums", TEXT[windowLevel(w)])}>{w ? pctText(w) : "—"}</span>
            </span>
          ))}
        </span>
      )}
    </button>
  );
}

/** Bloco "Contas de IA" no pé da lateral aberta. */
export function AiAccountsPanel({ conn }: { conn: Connection }) {
  const s = useAiAccounts(conn);
  const [pop, setPop] = useState<DOMRect | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const [folded, setFolded] = useState(() => {
    try {
      return localStorage.getItem(FOLD_KEY) === "1";
    } catch {
      return false;
    }
  });
  const fold = (on: boolean) => {
    setFolded(on);
    try {
      localStorage.setItem(FOLD_KEY, on ? "1" : "0");
    } catch {
      /* vale até recarregar */
    }
  };
  if (!s.v || s.v.accounts.length === 0) return null;
  const shown = splitNoLogin(s.v.accounts).shown;
  if (shown.length === 0) return null;
  const groups = groupByTool(shown);
  const open = () => {
    const r = box.current?.getBoundingClientRect();
    if (!r) return;
    setPop(r);
    void s.load(true);
  };
  const worst = shown.map(accountPeak).reduce<Level>((m, p) => (p.level === "err" || (p.level === "warn" && m !== "err") ? p.level : m), "none");
  return (
    <div ref={box} className="shrink-0 border-t border-border px-1.5 pb-1.5 pt-1" data-testid="ai-accounts">
      <div className="flex items-center gap-1 px-0.5">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-1 rounded py-0.5 text-[11px] font-semibold text-text-2 hover:text-text-1"
          aria-expanded={!folded}
          onClick={() => fold(!folded)}
          title={folded ? "Mostrar as contas" : "Recolher as contas"}
        >
          {folded ? <ChevronRight size={12} /> : <ChevronDown size={12} />}
          Contas de IA
          {folded && worst !== "none" && worst !== "ok" && <span className={cn("ml-1 h-1.5 w-1.5 rounded-full", FILL[worst])} />}
        </button>
        <button type="button" className="rounded px-1 text-[10px] text-text-3 hover:bg-bg-hover hover:text-text-1" onClick={open} title="Ver todas as contas">
          detalhes
        </button>
      </div>
      {!folded && (
        <div className="mt-0.5 max-h-[38vh] overflow-y-auto">
          {groups.map((g) => (
            <div key={g.tool} className="mt-1 first:mt-0">
              <div className="flex items-center gap-1.5 px-1.5 pb-[1px] text-[10.5px] text-text-3">
                <AccountIcon tool={g.tool} size={11} />
                {g.name}
              </div>
              {g.accounts.map((a) => (
                <Row key={a.id} a={a} now={s.v!.now} onOpen={open} />
              ))}
            </div>
          ))}
        </div>
      )}
      {pop && <AccountsPopover anchor={pop} side="right" s={s} onClose={() => setPop(null)} />}
    </div>
  );
}

/** Anel de uma conta na lateral recolhida: ícone da ferramenta e a pior janela. */
function Ring({ a, now, onOpen }: { a: AiAccount; now: number; onOpen: () => void }) {
  const { pct, level } = accountPeak(a);
  const deg = pct === null ? 0 : Math.max(8, pct) * 3.6;
  const title = accountTitle(a, now);
  return (
    <button
      type="button"
      className="relative flex h-7 w-7 items-center justify-center rounded-full hover:bg-bg-hover focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent"
      title={title}
      aria-label={title.replace(/\n/g, ". ")}
      onClick={onOpen}
    >
      <span
        className={cn("absolute inset-[3px] rounded-full", pct === null && "border border-dashed border-border-strong")}
        style={
          pct === null
            ? undefined
            : {
                background: `conic-gradient(${RING[level]} ${deg}deg, rgb(var(--bt-border-strong) / 0.6) ${deg}deg)`,
                WebkitMask: "radial-gradient(circle, transparent 7px, #000 7.5px)",
                mask: "radial-gradient(circle, transparent 7px, #000 7.5px)",
              }
        }
      />
      <span className={cn(pct === null && "opacity-50")}>
        <AccountIcon tool={a.tool} size={10} />
      </span>
      {a.active && <span className="absolute -right-[1px] top-[1px] h-1.5 w-1.5 rounded-full bg-accent ring-2 ring-bg-panel" />}
    </button>
  );
}

/** Indicadores da lateral recolhida (um por conta). */
export function AiAccountsRail({ conn }: { conn: Connection }) {
  const s = useAiAccounts(conn);
  const [pop, setPop] = useState<DOMRect | null>(null);
  const box = useRef<HTMLDivElement>(null);
  if (!s.v || s.v.accounts.length === 0) return null;
  const open = () => {
    const r = box.current?.getBoundingClientRect();
    if (!r) return;
    setPop(r);
    void s.load(true);
  };
  const accts = groupByTool(splitNoLogin(s.v.accounts).shown).flatMap((g) => g.accounts);
  if (accts.length === 0) return null;
  return (
    <div ref={box} className="flex w-10 shrink-0 flex-col items-center gap-0.5 pb-1 pt-1.5" data-testid="ai-accounts-rail">
      <span className="mb-1 w-6 border-t border-border" />
      {accts.map((a) => (
        <Ring key={a.id} a={a} now={s.v!.now} onOpen={open} />
      ))}
      {pop && <AccountsPopover anchor={pop} side="right" s={s} onClose={() => setPop(null)} />}
    </div>
  );
}

function WindowLine({ w, now }: { w: AiWindow; now: number }) {
  const lv = windowLevel(w);
  return (
    <div className="grid grid-cols-[68px_1fr_40px] items-center gap-x-2">
      <span className="text-[11.5px] text-text-2">{w.label}</span>
      <span className="relative block h-1.5 overflow-hidden rounded-full bg-bg-hover">
        {windowPct(w) !== null && <span className={cn("absolute inset-y-0 left-0 rounded-full", FILL[lv])} style={{ width: `${Math.max(2, windowPct(w)!)}%` }} />}
      </span>
      <span className={cn("text-right text-[13px] font-semibold tabular-nums", TEXT[lv])}>{pctText(w)}</span>
      <span />
      <span className="col-span-2 text-[11px] text-text-3">{windowRenew(w, now)}</span>
    </div>
  );
}

const MENU_ITEM = "flex w-full flex-col items-start rounded px-2 py-1 text-left hover:bg-bg-hover disabled:opacity-60";

/** "Remover da lista": ⋯ no hover do card, menu e a confirmação no próprio card. */
function RemoveMenu({ a, s }: { a: AiAccount; s: AiAccountsState }) {
  const [mode, setMode] = useState<"" | "menu" | "confirm">("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const acts = removeActions(a);
  const both = acts.hide && acts.removeStored;
  const run = (path: string, body: unknown) => {
    setBusy(true);
    setErr(null);
    s.conn
      .api(path, body)
      .then(() => {
        setMode("");
        aiAccountsChanged();
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(false));
  };
  const hide = () => run("/api/ai-accounts/hide", { id: a.id });
  const stored = removeStoredCall(a);
  const removeStored = () => run(stored.path, stored.body);
  const isKey = a.tool === "opencode";
  return (
    <>
      <button
        type="button"
        className={cn(
          "rounded p-0.5 text-text-3 hover:bg-bg-hover hover:text-text-1 focus-visible:opacity-100",
          mode ? "opacity-100" : "opacity-0 group-hover:opacity-100",
        )}
        title="Remover da lista"
        aria-label="Remover da lista"
        aria-expanded={mode === "menu"}
        onClick={() => setMode(mode ? "" : "menu")}
      >
        <MoreHorizontal size={14} />
      </button>
      {mode && (
        <div className="absolute right-2 top-8 z-10 w-[230px] rounded-md border border-border-strong bg-bg-card p-1 text-[12px] shadow-lg" role="menu">
          {mode === "menu" ? (
            <>
              {acts.hide && (
                <button type="button" role="menuitem" className={MENU_ITEM} disabled={busy} onClick={hide}>
                  <span className="text-text-1">{both ? "Ocultar o perfil" : "Remover da lista"}</span>
                  <span className="text-[10.5px] text-text-3">Só esconde; nada é apagado do disco. Volta em Configurações › Provedores de IA.</span>
                </button>
              )}
              {acts.removeStored && (
                <button type="button" role="menuitem" className={MENU_ITEM} disabled={busy} onClick={() => setMode("confirm")}>
                  <span className="text-status-err">{both ? "Remover a conta guardada no Studio" : "Remover da lista"}</span>
                  <span className="text-[10.5px] text-text-3">{isKey ? "Apaga a chave do cofre do Studio; a do OpenCode não muda." : "Apaga o token desta conta do cofre do Studio."}</span>
                </button>
              )}
            </>
          ) : (
            <div className="flex flex-col gap-1.5 p-1">
              <span className="text-text-1">
                {isKey
                  ? "Remover a chave guardada? Ela é apagada do cofre do Studio; a chave do próprio OpenCode não muda."
                  : "Remover a conta guardada? O token dela é apagado do cofre do Studio; para usar de novo, faça o login outra vez."}
              </span>
              <span className="flex gap-1.5">
                <button type="button" className="rounded bg-status-err/15 px-2 py-0.5 font-semibold text-status-err hover:bg-status-err/25 disabled:opacity-60" disabled={busy} onClick={removeStored}>
                  Remover
                </button>
                <button type="button" className="rounded bg-bg-hover px-2 py-0.5 text-text-1 hover:bg-border" onClick={() => setMode("")}>
                  Cancelar
                </button>
              </span>
            </div>
          )}
          {err && <div className="px-2 py-1 text-[11px] text-status-err">{err}</div>}
        </div>
      )}
    </>
  );
}

/** Cartão de uma conta. showTool: com a marca da ferramenta (lista sem grupos). */
export function AccountCard({ a, now, s, showTool, children }: { a: AiAccount; now: number; s: AiAccountsState; showTool?: boolean; children?: ReactNode }) {
  const has = !!a.windows?.length;
  return (
    <div className={cn("group relative rounded-md border bg-bg-panel p-2.5", a.active ? "border-accent/60" : "border-border")}>
      <div className="flex items-start gap-2">
        {showTool && (
          <span className="mt-0.5 shrink-0">
            <AccountIcon tool={a.tool} size={16} />
          </span>
        )}
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold text-text-1" title={a.email}>
            {showTool && a.tool !== "opencode" ? AI_TOOL_NAME[a.tool] : a.email || a.label}
          </div>
          {showTool && a.email && (
            <div className="truncate text-[12px] text-text-2" title={a.email}>
              {a.email}
            </div>
          )}
          <div className="truncate text-[11px] text-text-3">
            {profileText(a)}
            {a.name ? `, ${a.name}` : ""}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1">
          {a.plan && <span className="rounded bg-bg-hover px-1.5 py-[1px] text-[10.5px] text-text-2">{a.plan}</span>}
          {a.active && <span className="rounded bg-accent/15 px-1.5 py-[1px] text-[10.5px] font-semibold text-accent">em uso</span>}
          {a.status === "exhausted" && <span className="rounded bg-status-err/15 px-1.5 py-[1px] text-[10.5px] font-semibold text-status-err">esgotada</span>}
          {a.status === "warning" && <span className="rounded bg-status-warn/15 px-1.5 py-[1px] text-[10.5px] font-semibold text-status-warn">perto do limite</span>}
        </div>
        <RemoveMenu a={a} s={s} />
      </div>
      {has ? (
        <div className="mt-2 flex flex-col gap-1.5">
          {a.windows!.map((w) => (
            <WindowLine key={w.label} w={w} now={now} />
          ))}
        </div>
      ) : (
        <p className="mt-2 text-[11.5px] leading-snug text-text-2">
          {a.pending ? (
            "Lendo o uso desta conta…"
          ) : (
            <>
              <span className="font-semibold">Sem dados:</span> {a.no_data || "a ferramenta não informa a cota"}
            </>
          )}
        </p>
      )}
      {has && (
        <div className="mt-2 text-[10.5px] text-text-3">
          {a.at ? `Atualizado ${ageText(a.at, now)}` : "Sem horário de leitura"}
          {a.source ? `, fonte: ${a.source}` : ""}
          {a.no_data ? `. Última tentativa: ${a.no_data}` : ""}
        </div>
      )}
      {children}
    </div>
  );
}

/** Rodapé recolhido: os perfis detectados sem login nenhum. */
export function NoLoginFooter({ accounts, now, s }: { accounts: AiAccount[]; now: number; s: AiAccountsState }) {
  const [open, setOpen] = useState(false);
  return (
    <section className="mt-3 border-t border-border pt-2">
      <button type="button" className="flex items-center gap-1 text-[11.5px] text-text-3 hover:text-text-1" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
        {accounts.length === 1 ? "1 perfil sem login" : `${accounts.length} perfis sem login`}
      </button>
      {open && (
        <div className="mt-1.5 grid gap-2" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(240px, 1fr))" }}>
          {accounts.map((a) => (
            <AccountCard key={a.id} a={a} now={now} s={s} />
          ))}
        </div>
      )}
    </section>
  );
}

function AccountsPopover({
  anchor,
  side,
  s,
  onClose,
}: {
  anchor: DOMRect;
  side: "right";
  s: AiAccountsState;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  // "Atualizar" também relê os provedores do Claude Studio
  const [reload, setReload] = useState(0);
  // onClose muda a cada leitura; o foco só entra no card uma vez
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) close.current();
    };
    const from = document.activeElement as HTMLElement | null;
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      close.current();
      from?.focus(); // quem usa o teclado volta para onde estava
    };
    document.addEventListener("mousedown", down);
    document.addEventListener("keydown", esc);
    ref.current?.focus();
    return () => {
      document.removeEventListener("mousedown", down);
      document.removeEventListener("keydown", esc);
    };
  }, []);
  if (!s.v) return null;
  const W = Math.min(560, window.innerWidth - 24);
  const left = side === "right" ? Math.min(anchor.right + 8, window.innerWidth - W - 12) : anchor.left;
  const maxH = Math.min(window.innerHeight * 0.8, 640);
  const top = Math.max(12, Math.min(anchor.bottom - maxH, window.innerHeight - maxH - 12));
  const now = s.v.now;
  const { shown, noLogin } = splitNoLogin(s.v.accounts);
  return createPortal(
    <div
      ref={ref}
      tabIndex={-1}
      role="dialog"
      aria-label="Contas de IA"
      className="fixed z-[1000] flex flex-col rounded-lg border border-border-strong bg-bg-card text-text-1 shadow-xl outline-none"
      style={{ left, top: Math.max(12, top), width: W, maxHeight: maxH }}
      onMouseDown={(e) => e.stopPropagation()}
    >
      <div className="flex items-center gap-2 border-b border-border px-3 py-2">
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-semibold">Contas de IA</div>
          <div className="text-[11px] text-text-3">Uso das janelas de cada conta deste PC. Atenção a partir de 70%, urgente a partir de 90%. Conectar contas: Configurações › Provedores de IA.</div>
        </div>
        <button
          type="button"
          className="flex items-center gap-1 rounded bg-bg-hover px-2 py-1 text-[12px] text-text-1 hover:bg-border disabled:opacity-60"
          onClick={() => {
            setReload((n) => n + 1);
            void s.load(true);
          }}
          disabled={s.busy}
        >
          <RefreshCw size={12} className={cn(s.busy && "animate-spin motion-reduce:animate-none")} />
          Atualizar
        </button>
        <button type="button" className="rounded p-1 text-text-3 hover:bg-bg-hover hover:text-text-1" onClick={onClose} aria-label="Fechar">
          <X size={14} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-3 pt-2">
        {s.err && <div className="mb-2 text-[12px] text-status-err">Não consegui atualizar: {s.err}</div>}
        {groupByTool(shown).map((g) => (
          <section key={g.tool} className="mt-2 first:mt-0">
            <div className="mb-1.5 flex items-center gap-1.5 text-[12px] font-semibold text-text-2">
              <AccountIcon tool={g.tool} size={13} />
              {g.name}
              <span className="font-normal text-text-3">{g.accounts.length === 1 ? "1 conta" : `${g.accounts.length} contas`}</span>
            </div>
            <div className="grid gap-2" style={{ gridTemplateColumns: "repeat(auto-fill, minmax(240px, 1fr))" }}>
              {g.accounts.map((a) => (
                <AccountCard key={a.id} a={a} now={now} s={s} />
              ))}
            </div>
          </section>
        ))}
        <AiAccountsStudio conn={s.conn} reload={reload} onClose={onClose} />
        {noLogin.length > 0 && <NoLoginFooter accounts={noLogin} now={now} s={s} />}
      </div>
    </div>,
    document.body,
  );
}

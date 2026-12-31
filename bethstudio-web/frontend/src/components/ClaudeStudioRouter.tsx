import { Fragment, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { cstRefresh } from "@/lib/claudeStudioHook";
import {
  CST_TAB_KEY as TAB_KEY,
  FIT_OPTIONS,
  LOOP_OPTIONS,
  askText,
  choosable,
  listText,
  pickRoute,
  sideText,
  statusText,
  type RouterModel,
  type RouterView,
} from "@/lib/claudeRouter";
import { listState } from "@/lib/claudeModels";
import { sentence } from "@/lib/claudeStudio";
import { OPEN_ROUTER_STATS, isSettingsWindow } from "@/lib/settingsWindow";
import { ageText } from "@/lib/usageLimits";
import { winCommand } from "@/lib/windowFrame";
import { ClaudeRouterModels, type PickGoal } from "./ClaudeRouterModels";
import { ClaudeStudioStats } from "./ClaudeStudioStats";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Claude Studio > Beth Studio Router (claude_router_api.go): desligado por padrão.
// A aba Modelos (regras de troca, fila de provedores e escolha) fica em ClaudeRouterModels.tsx. A
// página inteira do Claude Studio fica em abas; as que são da seção (Provedores, Sessões) chegam
// prontas.

const field = "h-7 min-w-0 max-w-full bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
/** Por quanto tempo a tela espera a lista de um provedor recém-conectado (o Go desiste antes). */
const LIST_WAIT = 60_000;
const DOT = { ok: "bg-status-ok", bad: "bg-status-err", wait: "bg-status-warn" };

type Call = (path: string, body: unknown) => Promise<boolean>;
type Names = { id: string; name: string }[];

export function ClaudeStudioRouter({
  conn,
  providers,
  onMessage,
  onChange,
  cards,
  sessions,
  usage,
  goal,
  keySaved,
  onEdit,
}: {
  conn: Connection;
  providers: Names;
  onMessage: (m: string) => void;
  /** a seção relê o perfil e esconde a troca direta enquanto o Router está ligado */
  onChange: (on: boolean, reload: boolean) => void;
  /** as abas da seção; com o Router desligado são só elas */
  cards: ReactNode;
  sessions: ReactNode;
  usage: ReactNode;
  /** o provedor recém-conectado: abre a aba Modelos com a lista dele */
  goal: PickGoal | null;
  /** muda quando uma chave é trocada: a lista desse provedor vem em segundos */
  keySaved: number;
  /** abre o cadastro deste provedor, com o cursor na chave */
  onEdit: (provider: string) => void;
}) {
  const [view, setView] = useState<RouterView | null>(null);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [picked, setPicked] = useState(loadTab);
  // "Ordem de prioridade", nas Estatísticas em janela própria, muda a aba com esta página já aberta
  useEffect(() => {
    const go = (e: StorageEvent) => e.key === TAB_KEY && setPicked(loadTab());
    window.addEventListener("storage", go);
    return () => window.removeEventListener("storage", go);
  }, []);
  const on = !!view?.on;
  // logo depois de conectar, a lista do provedor chega em segundos: relê mais depressa até ela vir
  const [waiting, setWaiting] = useState("");
  const [aim, setAim] = useState(goal);
  const wait = useRef("");
  wait.current = waiting;
  useEffect(() => {
    if (!goal) return;
    setAim(goal);
    setPicked("modelos");
    saveTab("modelos");
    setWaiting(goal.provider);
    const t = window.setTimeout(() => setWaiting(""), LIST_WAIT);
    return () => window.clearTimeout(t);
  }, [goal]);
  const [soon, setSoon] = useState(false);
  useEffect(() => {
    if (!keySaved) return;
    setSoon(true);
    const t = window.setTimeout(() => setSoon(false), 15_000);
    return () => window.clearTimeout(t);
  }, [keySaved]);
  // a resposta de uma leitura começada antes de uma mudança não desfaz a mudança na tela
  const turn = useRef(0);

  // o provedor cadastrado ou apagado na seção muda a lista daqui
  const known = providers.map((p) => p.id + p.name).join();
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (!document.hidden) {
        const mine = turn.current;
        try {
          const v = await conn.api<RouterView>("/api/claude-studio/router");
          if (!alive) return;
          if (mine === turn.current) {
            setView(v);
            onChange(v.on, false);
            if (wait.current && listState(v.lists[wait.current], true) !== "lendo") setWaiting("");
          }
        } catch {
          // Studio antigo ou sem conexão: fica o que já está na tela
        }
      }
      if (alive && on) timer = setTimeout(() => void read(), waiting || soon ? 1500 : 10_000);
    };
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conn, on, known, waiting, soon]);

  const call: Call = useCallback(
    async (path, body) => {
      turn.current++;
      setBusy(path);
      setErr("");
      try {
        const v = await conn.api<RouterView>(`/api/claude-studio/router/${path}`, body);
        turn.current++;
        setView(v);
        onChange(v.on, path === "on" || path === "off");
        cstRefresh(conn);
        return true;
      } catch (e) {
        setErr(sentence((e as Error).message));
        return false;
      } finally {
        setBusy("");
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [conn],
  );

  const nameOf = (id: string) => providers.find((p) => p.id === id)?.name ?? "provedor removido";
  const save = (m: RouterModel) => call("model", { model: m });
  // o Studio vai até o terminal; na janela separada ele precisa da permissão para vir à frente
  const goTerminal = async (pane: number) => {
    if (isSettingsWindow()) {
      winCommand("allow-front");
      await new Promise((r) => window.setTimeout(r, 80));
    }
    await conn.api("/api/settings/window", { action: "studio", what: `terminal:${pane}` }).catch((e: Error) => setErr(e.message));
  };
  const detachStats = () => {
    if (!isSettingsWindow()) return void window.dispatchEvent(new Event(OPEN_ROUTER_STATS));
    winCommand("allow-front");
    conn.api("/api/settings/window", { action: "stats" }).catch((e: Error) => setErr(sentence(e.message)));
  };
  const tabs = CST_TABS.filter((t) => on || !t.router);
  const tab = tabs.find((t) => t.id === picked)?.id ?? tabs[0].id;
  const pick = (id: string) => {
    setPicked(id);
    saveTab(id);
  };
  const status = view ? statusText(view) : { tone: "wait" as const, text: "" };
  const lost = on && !!view?.models.some((m) => !m.hidden && !m.now);

  return (
    <div className="space-y-3" data-testid="cst-router">
      {view?.supported && <SettingsGroup>
        <SettingsRow
          label={
            <span className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
              Usar o Beth Studio Router
              {on && (
                <span className={cn("flex items-center gap-1.5 text-[12px]", status.tone === "bad" ? "text-status-err" : "text-text-2")}>
                  <span aria-hidden className={cn("h-2 w-2 shrink-0 rounded-full", DOT[status.tone])} />
                  {status.text}
                </span>
              )}
            </span>
          }
          hint={
            on
              ? "Uma troca de provedor vale no pedido seguinte, em todas as sessões abertas."
              : `${providers.length ? "" : "Para ligar, adicione antes um provedor. "}Junta no /model os modelos dos seus provedores e passa para outro quando um para de atender. Desligar volta ao que está hoje.`
          }
        >
          {on && status.tone === "bad" && (
            <SettingsBtn disabled={!!busy} onClick={() => void call("retry", {})}>
              Tentar de novo
            </SettingsBtn>
          )}
          {busy === "on" || busy === "off" ? (
            <Loader2 size={14} className="animate-spin text-text-2 motion-reduce:animate-none" aria-label="Aguarde" />
          ) : (
            <SettingsSwitch
              label="Usar o Beth Studio Router"
              on={on}
              disabled={!!busy || (!on && providers.length === 0)}
              onChange={(v) => void call(v ? "on" : "off", {}).then((ok) => ok && onMessage(v ? "Beth Studio Router ligado" : "Beth Studio Router desligado: o Claude voltou a falar direto com o provedor"))}
            />
          )}
        </SettingsRow>
      </SettingsGroup>}
      {err && (
        <SettingsHint className="text-status-err">
          <span role="alert">{err}</span>
        </SettingsHint>
      )}

      {on &&
        (view?.asks ?? []).map((a) => (
          <div key={a.model} className="bt-settings-panel bt-rtr-alert" role="alert">
            <p>{askText(a, view!, nameOf)}</p>
            <span className="flex flex-wrap gap-1.5">
              {a.options.map((id) => (
                <SettingsBtn key={id} tone="accent" disabled={!!busy} onClick={() => void call("answer", { id: a.model, provider: id }).then((ok) => ok && onMessage(`${nameOf(id)} continua. Envie a mensagem de novo no Claude`))}>
                  {nameOf(id)}
                </SettingsBtn>
              ))}
            </span>
          </div>
        ))}

      <div
        className="bt-cst-tabs"
        role="tablist"
        aria-label="Claude Studio"
        onKeyDown={(e) => {
          const by = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
          if (!by) return;
          const next = tabs[(tabs.findIndex((t) => t.id === tab) + by + tabs.length) % tabs.length].id;
          pick(next);
          e.currentTarget.querySelector<HTMLElement>(`#cst-tab-${next}`)?.focus();
        }}
      >
        {tabs.map((t) => (
          <button key={t.id} id={`cst-tab-${t.id}`} type="button" role="tab" aria-selected={t.id === tab} aria-controls="cst-tabpanel" tabIndex={t.id === tab ? 0 : -1} className="bt-cst-tab" onClick={() => pick(t.id)}>
            {t.label}
            {t.id === "modelos" && lost && <span className="h-1.5 w-1.5 rounded-full bg-status-warn" role="img" aria-label="há modelo sem provedor" />}
          </button>
        ))}
      </div>

      <div id="cst-tabpanel" role="tabpanel" aria-labelledby={`cst-tab-${tab}`} className="space-y-3">
        {tab === "modelos" && view && <ClaudeRouterModels view={view} providers={providers} busy={!!busy} call={call} save={save} onMessage={onMessage} goal={aim} onGoal={() => setAim(null)} waiting={waiting} reading={busy === "refresh"} err={err} onKey={(id) => (pick("provedores"), onEdit(id))} />}

        {tab === "troca" && view?.auto && (
          <>
            <SettingsHint>As regras de troca de provedor ficam na aba Modelos.</SettingsHint>
            {view.loop && (
              <>
                <SettingsSectionLabel>Agente repetindo a mesma chamada</SettingsSectionLabel>
                <SettingsGroup>
                  <SettingsRow label="Quando um agente repetir a mesma chamada com o mesmo resultado">
                    <select className={cn(field, "w-auto")} aria-label="Agente repetindo a mesma chamada" disabled={!!busy} value={view.loop} onChange={(e) => void call("loop", { loop: e.target.value })}>
                      {LOOP_OPTIONS.map((o) => (
                        <option key={o.value} value={o.value}>
                          {o.label}
                        </option>
                      ))}
                    </select>
                  </SettingsRow>
                </SettingsGroup>
                <SettingsHint>O aviso sai na 8ª vez seguida e a pausa na 15ª. Uma mensagem sua no terminal faz o agente continuar.</SettingsHint>
              </>
            )}
            {view.fit && (
              <>
                <SettingsSectionLabel>Conversa grande demais</SettingsSectionLabel>
                <SettingsGroup>
                  <SettingsRow label="Quando a conversa não couber mais no provedor">
                    <select className={cn(field, "w-auto")} aria-label="Conversa grande demais" disabled={!!busy} value={view.fit} onChange={(e) => void call("fit", { fit: e.target.value })}>
                      {FIT_OPTIONS.map((o) => (
                        <option key={o.value} value={o.value}>
                          {o.label}
                        </option>
                      ))}
                    </select>
                  </SettingsRow>
                </SettingsGroup>
                <SettingsHint>O Router avisa o Claude na hora, e ele resume a conversa e continua, sem gastar um envio que seria recusado. Na dúvida sobre o tamanho, o pedido vai ao provedor.</SettingsHint>
              </>
            )}
            <SettingsSectionLabel>Últimos avisos</SettingsSectionLabel>
            {view.news?.length ? (
              <ul className="bt-settings-panel space-y-1.5 text-[12px] text-text-1">
                {view.news.map((n) => (
                  <li key={`${n.at}|${n.text}`}>
                    {n.text} <span className="text-text-3">{age(n.at)}</span>
                    {n.pane !== undefined && (
                      <button type="button" className="ml-1.5 text-accent hover:underline" onClick={() => void goTerminal(n.pane!)}>
                        Ir ao terminal
                      </button>
                    )}
                  </li>
                ))}
              </ul>
            ) : (
              <SettingsHint>Nenhum até agora. Quando um provedor parar de atender ou um agente ficar repetindo a mesma chamada, o aviso aparece aqui.</SettingsHint>
            )}
          </>
        )}

        {tab === "provedores" && (
          <>
            {cards}
            {on && view && (
              <SettingsGroup>
                <SettingsRow
                  label="Lista de modelos de cada provedor"
                  hint={providers.map((p) => (
                    <span key={p.id} className="block">
                      {p.name}: {listText(view.lists[p.id], age)}
                    </span>
                  ))}
                >
                  <SettingsBtn disabled={!!busy} onClick={() => void call("refresh", {})}>
                    {busy === "refresh" ? "Lendo…" : "Ler de novo"}
                  </SettingsBtn>
                </SettingsRow>
              </SettingsGroup>
            )}
          </>
        )}

        {tab === "sessoes" && (
          <>
            {on && view && view.sides.map((s) => (
              <Fragment key={s.id}>
                <SettingsSectionLabel>{s.label}</SettingsSectionLabel>
                <SettingsGroup>
                  {s.on && !s.error ? (
                    <>
                      <SettingsRow label="Beth Studio Router" hint={sideText(s, Math.floor(Date.now() / 1000))} />
                      <SettingsRow label="Modelo das sessões novas">
                        <ModelSelect label={`Modelo de início em ${s.label}`} models={view.models} value={s.main} disabled={!!busy} onPick={(main) => void call("start", { side: s.id, main, fast: s.fast === s.main ? main : s.fast })} />
                      </SettingsRow>
                      <SettingsRow label="Tarefas rápidas" hint="O modelo que o Claude usa para resumos e títulos.">
                        <ModelSelect label={`Tarefas rápidas em ${s.label}`} models={view.models} value={s.fast} disabled={!!busy} onPick={(fast) => void call("start", { side: s.id, main: s.main, fast })} />
                      </SettingsRow>
                    </>
                  ) : (
                    <SettingsRow label="Beth Studio Router" hint={s.error ? <span className="text-status-warn">{s.error}</span> : "Preparando…"}>
                      {s.code === "firewall" ? (
                        <SettingsBtn tone="accent" disabled={!!busy} title="O Windows pede a permissão de administrador. A regra vale só para a rede do WSL." onClick={() => void call("firewall", {})}>
                          {busy === "firewall" ? "Aguardando…" : "Permitir no firewall"}
                        </SettingsBtn>
                      ) : (
                        s.code === "fora" && (
                          <SettingsBtn disabled={!!busy} onClick={() => void call("apply", { side: s.id })}>
                            Aplicar
                          </SettingsBtn>
                        )
                      )}
                    </SettingsRow>
                  )}
                </SettingsGroup>
              </Fragment>
            ))}
            {sessions}
          </>
        )}

        {tab === "estatisticas" && (
          <>
            {view?.supported && <ClaudeStudioStats conn={conn} view={view} providers={providers} onPick={(m, p) => void save(pickRoute(m, p)).then((ok) => ok && onMessage(`${m.name}: ${nameOf(p)} atende a partir do próximo pedido`))} onOpenModels={() => pick("modelos")} onDetach={detachStats} />}
            {usage}
          </>
        )}
      </div>
    </div>
  );
}

/** As abas da página. router = só existem com o Router ligado. */
const CST_TABS: { id: string; label: string; router?: boolean }[] = [
  { id: "modelos", label: "Modelos", router: true },
  { id: "troca", label: "Avisos e proteções", router: true },
  { id: "provedores", label: "Provedores" },
  { id: "sessoes", label: "Sessões" },
  { id: "estatisticas", label: "Estatísticas" },
];
function loadTab(): string {
  try {
    return localStorage.getItem(TAB_KEY) ?? "";
  } catch {
    return "";
  }
}
function saveTab(id: string) {
  try {
    localStorage.setItem(TAB_KEY, id);
  } catch {
    // sem armazenamento: só não é lembrada
  }
}
const age = (at: number) => ageText(at, Math.floor(Date.now() / 1000));

function ModelSelect({ label, models, value, disabled, onPick }: { label: string; models: RouterModel[]; value: string; disabled: boolean; onPick: (id: string) => void }) {
  return (
    <select className={cn(field, "w-auto")} aria-label={label} disabled={disabled} value={value} onChange={(e) => onPick(e.target.value)}>
      {choosable(models, value).map((m) => (
        <option key={m.id} value={m.id}>
          {m.name}
        </option>
      ))}
    </select>
  );
}


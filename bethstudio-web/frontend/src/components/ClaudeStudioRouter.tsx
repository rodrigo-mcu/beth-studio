import { Fragment, useCallback, useEffect, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, Loader2, Pencil, Plus } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { formatTokens } from "@/lib/chatContext";
import { COMPACT_LABEL, COMPACT_TIP, compactHint, parseTokens } from "@/lib/claudeStudio";
import { cstRefresh } from "@/lib/claudeStudioHook";
import {
  AUTO_OPTIONS,
  CST_TAB_KEY as TAB_KEY,
  FIT_OPTIONS,
  LOOP_OPTIONS,
  askText,
  askable,
  choosable,
  listText,
  move,
  pickRoute,
  providerModels,
  restShort,
  restText,
  setAuto,
  whyNobody,
  sideText,
  statusText,
  type RouterAuto,
  type RouterModel,
  type RouterSuggestion,
  type RouterView,
} from "@/lib/claudeRouter";
import { isSettingsWindow } from "@/lib/settingsWindow";
import { ageText } from "@/lib/usageLimits";
import { winCommand } from "@/lib/windowFrame";
import { ClaudeStudioStats } from "./ClaudeStudioStats";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Claude Studio > Beth Studio Router (claude_router_api.go): desligado por padrão.
// Uma tabela só: modelos nas linhas, provedores nas colunas. O cruzamento diz quem atende (e troca
// com um clique). A página inteira do Claude Studio fica em abas; as que são da seção
// (Provedores, Sessões) chegam prontas.

const field = "h-7 min-w-0 max-w-full bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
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
}) {
  const [view, setView] = useState<RouterView | null>(null);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [picked, setPicked] = useState(loadTab);
  // Ferramentas > Estatísticas do Router muda a aba com a página já aberta, aqui ou na outra janela
  useEffect(() => {
    const go = (e: StorageEvent) => e.key === TAB_KEY && setPicked(loadTab());
    window.addEventListener("storage", go);
    return () => window.removeEventListener("storage", go);
  }, []);
  const on = !!view?.on;

  // o provedor cadastrado ou apagado na seção muda a lista daqui
  const known = providers.map((p) => p.id + p.name).join();
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (!document.hidden) {
        try {
          const v = await conn.api<RouterView>("/api/claude-studio/router");
          if (!alive) return;
          setView(v);
          onChange(v.on, false);
        } catch {
          // Studio antigo ou sem conexão: fica o que já está na tela
        }
      }
      if (alive && on) timer = setTimeout(() => void read(), 10_000);
    };
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conn, on, known]);

  const call: Call = useCallback(
    async (path, body) => {
      setBusy(path);
      setErr("");
      try {
        const v = await conn.api<RouterView>(`/api/claude-studio/router/${path}`, body);
        setView(v);
        onChange(v.on, path === "on" || path === "off");
        cstRefresh(conn);
        return true;
      } catch (e) {
        setErr((e as Error).message);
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
              : "Um programa neste PC que junta no /model os modelos configurados em cada provedor (outros entram na aba Modelos) e troca de provedor sem mexer no Claude. Desligar volta ao que está hoje."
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
        {tab === "modelos" && view && <Board view={view} providers={providers} busy={!!busy} call={call} save={save} onMessage={onMessage} />}

        {tab === "troca" && view?.auto && (
          <>
            <SettingsGroup>
              <AutoRows keys={AUTO_OPTIONS.map((o) => o.key)} auto={view.auto} view={view} disabled={!!busy} onChange={(auto) => void call("auto", { auto })} />
            </SettingsGroup>
            <SettingsHint>Vale para todos os modelos. Para um modelo ter regra própria, use o lápis dele na aba Modelos.</SettingsHint>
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
              <SettingsHint>Nenhuma até agora. Quando um provedor parar de atender ou um agente ficar repetindo a mesma chamada, o aviso aparece aqui.</SettingsHint>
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
            {view?.supported && <ClaudeStudioStats conn={conn} view={view} providers={providers} onPick={(m, p) => void save(pickRoute(m, p)).then((ok) => ok && onMessage(`${m.name}: ${nameOf(p)} atende a partir do próximo pedido`))} onOpenModels={() => pick("modelos")} />}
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
  { id: "troca", label: "Troca automática", router: true },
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

/** Perguntas da troca automática. general = as opções de um modelo, em que o vazio segue as gerais. */
function AutoRows({
  keys,
  auto,
  view,
  disabled,
  onChange,
  general,
  self,
}: {
  keys: string[];
  auto: RouterAuto;
  view: RouterView;
  disabled: boolean;
  onChange: (a: RouterAuto) => void;
  general?: RouterAuto;
  self?: string;
}) {
  // "Usar outro modelo" só vai ao Studio com o modelo já escolhido
  const [other, setOther] = useState(false);
  const others = view.models.filter((m) => !m.hidden && m.id !== self);
  return (
    <>
      {AUTO_OPTIONS.filter((o) => keys.includes(o.key)).map((o) => {
        const pending = o.key === "nobody" && other;
        const value = pending ? "outro" : (auto[o.key] ?? "");
        const base = o.choices.find((c) => c.value === general?.[o.key]) ?? o.choices[0];
        return (
          <SettingsRow key={o.key} label={o.label}>
            <select
              className={cn(field, "w-auto")}
              aria-label={o.label}
              disabled={disabled}
              value={value}
              onChange={(e) => {
                const ask = o.key === "nobody" && e.target.value === "outro";
                setOther(ask);
                if (!ask) onChange(setAuto(auto, o.key, e.target.value));
              }}
            >
              {general && <option value="">Igual ao geral ({base.label.toLowerCase()})</option>}
              {o.choices
                .filter((c) => c.value !== "outro" || others.length > 0)
                .map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
            </select>
            {o.key === "nobody" && value === "outro" && (
              <select
                className={cn(field, "w-auto")}
                aria-label="Outro modelo"
                disabled={disabled}
                value={auto.other ?? ""}
                onChange={(e) => {
                  if (!e.target.value) return;
                  setOther(false);
                  onChange(setAuto(auto, "other", e.target.value));
                }}
              >
                {!auto.other && <option value="">Escolha o modelo…</option>}
                {others.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.name}
                  </option>
                ))}
              </select>
            )}
          </SettingsRow>
        );
      })}
    </>
  );
}

/** A mesa: modelo × provedor. Clicar num cruzamento livre passa o modelo para aquele provedor. */
function Board({
  view,
  providers,
  busy,
  call,
  save,
  onMessage,
}: {
  view: RouterView;
  providers: Names;
  busy: boolean;
  call: Call;
  save: (m: RouterModel) => Promise<boolean>;
  onMessage: (m: string) => void;
}) {
  const [asked, setAsked] = useState("");
  // o modelo aberto no lápis; "+" = um novo
  const [open, setOpen] = useState("");
  const nameOf = (id: string) => providers.find((p) => p.id === id)?.name ?? "provedor removido";
  const models = view.models;
  const doubts = askable(view).filter((g) => models.some((m) => m.id === g.model && !m.hidden));
  const doubtOf = (m: string, p: string) => doubts.find((g) => g.model === m && g.provider === p);
  const keyOf = (g: RouterSuggestion) => `${g.model}|${g.provider}`;
  const now = Math.floor(Date.now() / 1000);
  return (
    <div className="bt-settings-panel bt-rtr-board" data-testid="cst-board">
      <table>
        <caption>
          <span className="bt-rtr-title">Quem atende cada modelo</span>
          <span className="bt-rtr-sub">
            Clique em “Usar” para passar o modelo para outro provedor. Os que não estão atendendo ficam de reserva.
            {doubts.length > 0 && " “Adicionar” aparece quando outro provedor parece ter o mesmo modelo."}
          </span>
        </caption>
        <thead>
          <tr>
            <th scope="col">Modelo</th>
            {providers.map((p) => (
              <th key={p.id} scope="col" title={p.name}>
                {p.name}
              </th>
            ))}
            <th scope="col" className="bt-rtr-edit">
              <span className="sr-only">Editar</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {models.map((m, i) => {
            const ask = doubts.find((g) => g.model === m.id && keyOf(g) === asked);
            const restOf = (p: string) => (view.rests ?? []).find((r) => r.provider === p && r.models.includes(m.id));
            const rest = (view.rests ?? []).find((r) => r.models.includes(m.id) && `${m.id}|${r.provider}` === asked);
            const first = m.routes.find((r) => !r.off)?.provider;
            return (
              <Fragment key={m.id}>
                <tr>
                  <th scope="row">
                    <span className="block text-[13px] text-text-1">{m.name}</span>
                    {m.hidden && <span className="block text-[11.5px] text-text-2">Fora do /model</span>}
                    <span className="block text-[11px] text-text-3 [overflow-wrap:anywhere]">
                      {m.routes.find((r) => r.provider === m.now)?.model ?? m.id}
                      {m.context ? `, contexto de ${formatTokens(m.context)}` : ""}
                    </span>
                    {!m.now && <span className="mt-0.5 block text-[11.5px] text-status-warn">{whyNobody(m, view, nameOf, now)}</span>}
                    {m.now_model ? (
                      <span className="mt-0.5 block text-[11.5px] text-status-warn">
                        Agora responde o {view.models.find((x) => x.id === m.now_model)?.name ?? m.now_model}, pelo {nameOf(m.now)}
                      </span>
                    ) : (
                      m.now && first && m.now !== first && <span className="mt-0.5 block text-[11.5px] text-text-2">Preferido: {nameOf(first)}</span>
                    )}
                  </th>
                  {providers.map((p) => {
                    const r = m.routes.find((x) => x.provider === p.id);
                    const g = r ? undefined : doubtOf(m.id, p.id);
                    if (g)
                      return (
                        <td key={p.id}>
                          <button
                            type="button"
                            className="bt-rtr-cell bt-rtr-cell--ask"
                            aria-expanded={ask === g}
                            aria-label={`Adicionar ${p.name} a ${m.name}`}
                            disabled={busy}
                            onClick={() => setAsked(ask === g ? "" : keyOf(g))}
                          >
                            <Plus size={12} aria-hidden /> Adicionar
                          </button>
                        </td>
                      );
                    if (!r)
                      return (
                        <td key={p.id}>
                          <span className="bt-rtr-none" title={`${p.name} não está ligado a este modelo. Para ligar, use o lápis desta linha.`}>
                            <span aria-hidden>–</span>
                            <span className="sr-only">não tem</span>
                          </span>
                        </td>
                      );
                    const cur = m.now === p.id && !m.now_model;
                    const off = restOf(p.id);
                    const noKey = !!view.lists[p.id]?.no_key;
                    if (off && !noKey)
                      return (
                        <td key={p.id}>
                          <button
                            type="button"
                            className="bt-rtr-cell bt-rtr-cell--rest"
                            aria-expanded={rest === off}
                            title={restText(off, now)}
                            onClick={() => setAsked(rest === off ? "" : `${m.id}|${p.id}`)}
                          >
                            {restShort(off.why)}
                          </button>
                        </td>
                      );
                    return (
                      <td key={p.id}>
                        <button
                          type="button"
                          className={cn("bt-rtr-cell", cur && "bt-rtr-cell--on")}
                          aria-pressed={cur}
                          aria-label={`${m.name} com ${p.name}`}
                          title={noKey ? "Falta a chave: digite em Editar, no cartão do provedor" : `Nome neste provedor: ${r.model}`}
                          disabled={busy || noKey}
                          onClick={() => !cur && void save(pickRoute(m, p.id)).then((ok) => ok && onMessage(`${m.name}: ${p.name} atende a partir do próximo pedido`))}
                        >
                          <span aria-hidden className="bt-rtr-plug" />
                          {noKey ? "Sem chave" : cur ? "Atende" : "Usar"}
                        </button>
                      </td>
                    );
                  })}
                  <td className="bt-rtr-edit">
                    <button type="button" className="bt-rtr-pencil" title={`Editar ${m.name}`} aria-label={`Editar ${m.name}`} aria-expanded={open === m.id} onClick={() => setOpen(open === m.id ? "" : m.id)}>
                      <Pencil size={13} aria-hidden />
                    </button>
                  </td>
                </tr>
                {rest && (
                  <tr>
                    <td colSpan={providers.length + 2} className="bt-rtr-ask">
                      <div>
                        <p className="min-w-[240px] flex-1">
                          {nameOf(rest.provider)}: {restText(rest, now)}
                        </p>
                        <SettingsBtn tone="accent" disabled={busy} onClick={() => void call("wake", { provider: rest.provider, name: rest.model }).then((ok) => ok && (setAsked(""), onMessage(`${nameOf(rest.provider)} voltou a atender`)))}>
                          Tentar agora
                        </SettingsBtn>
                      </div>
                    </td>
                  </tr>
                )}
                {open === m.id && (
                  <tr>
                    <td colSpan={providers.length + 2} className="bt-rtr-ask">
                      <ModelForm
                        key={JSON.stringify(m)}
                        start={m}
                        view={view}
                        providers={providers}
                        busy={busy}
                        onSave={(x) => void save(x).then((ok) => ok && setOpen(""))}
                        onCancel={() => setOpen("")}
                        onRemove={models.length > 1 ? () => void call("remove", { id: m.id }).then((ok) => ok && setOpen("")) : undefined}
                        order={
                          <span className="flex items-center gap-1.5">
                            Posição no /model
                            <IconBtn label={`Subir ${m.name}`} disabled={busy || i === 0} onClick={() => void call("order", { ids: move(models, i, -1).map((x) => x.id) })}>
                              <ArrowUp size={13} />
                            </IconBtn>
                            <IconBtn label={`Descer ${m.name}`} disabled={busy || i === models.length - 1} onClick={() => void call("order", { ids: move(models, i, 1).map((x) => x.id) })}>
                              <ArrowDown size={13} />
                            </IconBtn>
                          </span>
                        }
                      />
                    </td>
                  </tr>
                )}
                {ask && (
                  <tr>
                    <td colSpan={providers.length + 2} className="bt-rtr-ask">
                      <div>
                        <div className="bt-rtr-pair">
                          <p>
                            {nameOf(ask.provider)} também pode atender {m.name}?
                          </p>
                          <dl>
                            {m.routes.map((r) => (
                              <Fragment key={r.provider}>
                                <dt>Hoje, no {nameOf(r.provider)}</dt>
                                <dd>{r.model}</dd>
                              </Fragment>
                            ))}
                            <dt>No {nameOf(ask.provider)}</dt>
                            <dd>{ask.name}</dd>
                          </dl>
                        </div>
                        <span className="flex shrink-0 gap-1.5">
                          <SettingsBtn tone="accent" disabled={busy} onClick={() => void call("join", ask).then((ok) => ok && setAsked(""))}>
                            Sim, adicionar
                          </SettingsBtn>
                          <SettingsBtn disabled={busy} onClick={() => void call("ignore", ask).then((ok) => ok && setAsked(""))}>
                            Não, é outro modelo
                          </SettingsBtn>
                        </span>
                      </div>
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
      </table>
      {open === "+" ? (
        <div className="bt-rtr-new">
          <ModelForm start={{ id: "", name: "", routes: [], now: "" }} view={view} providers={providers} busy={busy} onSave={(x) => void call("model", { new: true, model: x }).then((ok) => ok && setOpen(""))} onCancel={() => setOpen("")} />
        </div>
      ) : (
        <button type="button" className="bt-rtr-add" disabled={busy} onClick={() => setOpen("+")}>
          <Plus size={13} aria-hidden /> Adicionar modelo
        </button>
      )}
    </div>
  );
}

function IconBtn({ label, disabled, onClick, children }: { label: string; disabled: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" className="bt-settings-btn" title={label} aria-label={label} disabled={disabled} onClick={onClick}>
      {children}
    </button>
  );
}

function ModelForm({
  start,
  view,
  providers,
  busy,
  onSave,
  onRemove,
  onCancel,
  order,
}: {
  start: RouterModel;
  view: RouterView;
  providers: Names;
  busy: boolean;
  onSave: (m: RouterModel) => void;
  onRemove?: () => void;
  onCancel?: () => void;
  order?: ReactNode;
}) {
  const [m, setM] = useState(start);
  const [removing, setRemoving] = useState(false);
  const set = (p: Partial<RouterModel>) => setM((cur) => ({ ...cur, ...p }));
  const free = providers.filter((p) => !m.routes.some((r) => r.provider === p.id));
  const setRoute = (i: number, r: Partial<RouterModel["routes"][number]>) => set({ routes: m.routes.map((x, j) => (j === i ? { ...x, ...r } : x)) });
  return (
    <div className="bt-rtr-form">
      <div className="grid gap-2 md:grid-cols-2">
        <label className="block">
          Nome no /model
          <input className={cn(field, "w-full")} value={m.name} onChange={(e) => set({ name: e.target.value })} />
        </label>
        <label className="block">
          Contexto (tokens)
          <input className={cn(field, "w-full")} inputMode="numeric" value={m.context || ""} placeholder="o Claude decide" onChange={(e) => set({ context: parseTokens(e.target.value) })} />
        </label>
        <label className="block" title={COMPACT_TIP}>
          {COMPACT_LABEL}
          <input className={cn(field, "w-full")} inputMode="numeric" value={m.compact || ""} placeholder={compactHint(m.compact_auto)} onChange={(e) => set({ compact: parseTokens(e.target.value) })} />
        </label>
      </div>
      {m.routes.length > 0 && <div>Provedores, do primeiro ao último na prioridade</div>}
      {m.routes.map((r, i) => {
        const name = providers.find((p) => p.id === r.provider)?.name ?? "provedor removido";
        const list = `rtr-${start.id || "novo"}-${r.provider}`;
        return (
          <div key={r.provider} className="flex flex-wrap items-center gap-1.5">
            <span className="w-[160px] truncate text-[12px] text-text-1" title={name}>
              {name}
            </span>
            <input className={cn(field, "min-w-[160px] flex-1")} list={list} spellCheck={false} aria-label={`Nome do modelo em ${name}`} placeholder="nome exato nesse provedor" value={r.model} onChange={(e) => setRoute(i, { model: e.target.value.trim() })} />
            <datalist id={list}>
              {providerModels(view.lists[r.provider]).map((x) => (
                <option key={x} value={x} />
              ))}
            </datalist>
            <label className="flex items-center gap-1">
              <input type="checkbox" checked={!r.off} onChange={(e) => setRoute(i, { off: !e.target.checked || undefined })} /> usar
            </label>
            <IconBtn label={`Subir ${name}`} disabled={i === 0} onClick={() => set({ routes: move(m.routes, i, -1) })}>
              <ArrowUp size={13} />
            </IconBtn>
            <SettingsBtn onClick={() => set({ routes: m.routes.filter((_, j) => j !== i) })}>Tirar</SettingsBtn>
          </div>
        );
      })}
      {free.length > 0 && (
        <select className={cn(field, "w-auto")} aria-label="Adicionar provedor" value="" onChange={(e) => e.target.value && set({ routes: [...m.routes, { provider: e.target.value, model: "" }] })}>
          <option value="">Adicionar provedor…</option>
          {free.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
      )}
      {view.auto && start.id && <div className="text-text-1">Troca automática só deste modelo</div>}
      {view.auto && start.id && <AutoRows keys={AUTO_OPTIONS.map((o) => o.key)} auto={m.auto ?? {}} general={view.auto} self={start.id} view={view} disabled={busy} onChange={(auto) => set({ auto })} />}
      <label className="flex items-center gap-1.5">
        <input type="checkbox" checked={!m.hidden} onChange={(e) => set({ hidden: !e.target.checked || undefined })} /> Mostrar no /model
      </label>
      {order}
      <div className="flex flex-wrap gap-1.5">
        <SettingsBtn tone="accent" disabled={busy || !m.name.trim() || m.routes.length === 0 || m.routes.some((r) => !r.model)} onClick={() => onSave(m)}>
          Salvar
        </SettingsBtn>
        {onCancel && <SettingsBtn onClick={onCancel}>Cancelar</SettingsBtn>}
        {onRemove &&
          (removing ? (
            <>
              <SettingsBtn tone="danger" disabled={busy} onClick={onRemove}>
                Tirar da lista mesmo
              </SettingsBtn>
              <SettingsBtn onClick={() => setRemoving(false)}>Não</SettingsBtn>
            </>
          ) : (
            <SettingsBtn onClick={() => setRemoving(true)}>Tirar modelo</SettingsBtn>
          ))}
      </div>
    </div>
  );
}

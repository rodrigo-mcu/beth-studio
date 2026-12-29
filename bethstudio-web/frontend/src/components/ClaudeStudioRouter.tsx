import { useCallback, useEffect, useState } from "react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { formatTokens } from "@/lib/chatContext";
import { parseTokens } from "@/lib/claudeStudio";
import { cstRefresh } from "@/lib/claudeStudioHook";
import {
  askable,
  choosable,
  failText,
  firstText,
  listText,
  move,
  nobodyText,
  pickRoute,
  providerModels,
  speedText,
  statusText,
  type RouterModel,
  type RouterView,
} from "@/lib/claudeRouter";
import { ageText } from "@/lib/usageLimits";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Claude Studio > Beth Studio Router (claude_router_api.go): desligado por padrão.
// Em cima, o que se usa todo dia: quem atende cada modelo. O resto fica em Avançado.

const field = "h-7 min-w-0 max-w-full bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
const DOT = { ok: "bg-status-ok", bad: "bg-status-err", wait: "bg-status-warn" };

type Call = (path: string, body: unknown) => Promise<boolean>;
type Names = { id: string; name: string }[];

export function ClaudeStudioRouter({
  conn,
  providers,
  onMessage,
  onChange,
}: {
  conn: Connection;
  providers: Names;
  onMessage: (m: string) => void;
  /** a seção relê o perfil e esconde a troca direta enquanto o Router está ligado */
  onChange: (on: boolean, reload: boolean) => void;
}) {
  const [view, setView] = useState<RouterView | null>(null);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [more, setMore] = useState(false);
  const [week, setWeek] = useState(false);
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

  if (!view?.supported) return null;
  const nameOf = (id: string) => providers.find((p) => p.id === id)?.name ?? "provedor removido";
  const status = statusText(view);
  const save = (m: RouterModel) => call("model", { model: m });

  return (
    <div className="space-y-3" data-testid="cst-router">
      <SettingsGroup>
        <SettingsRow
          label="Usar o Beth Studio Router"
          hint={
            on
              ? "O claude-studio passa pelo Router. Trocar de provedor vale no pedido seguinte de todas as sessões."
              : "Um programa neste PC que junta no /model os modelos configurados em cada provedor (outros entram em Avançado) e troca de provedor sem mexer no Claude. Desligar volta ao que está hoje."
          }
        >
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
        {on && (
          <SettingsRow
            label={
              <span className="flex items-center gap-2">
                <span aria-hidden className={cn("h-2 w-2 shrink-0 rounded-full", DOT[status.tone])} />
                <span className={status.tone === "bad" ? "text-status-err" : undefined}>{status.text}</span>
              </span>
            }
          >
            {status.tone === "bad" && (
              <SettingsBtn disabled={!!busy} onClick={() => void call("retry", {})}>
                Tentar de novo
              </SettingsBtn>
            )}
          </SettingsRow>
        )}
      </SettingsGroup>
      {err && (
        <SettingsHint className="text-status-err">
          <span role="alert">{err}</span>
        </SettingsHint>
      )}

      {on && (
        <>
          {askable(view).length > 0 && (
            <SettingsGroup>
              {askable(view)
                .slice(0, 3).map((g) => {
                const m = view.models.find((x) => x.id === g.model);
                return (
                  <SettingsRow
                    key={`${g.model}|${g.provider}|${g.name}`}
                    label={`${m?.name ?? g.model}: ${nameOf(g.provider)} também tem?`}
                    hint={
                      <>
                        Lá o nome é <b className="break-all font-normal text-text-1">{g.name}</b>. Se for o mesmo modelo, ele vira um só no /model.
                      </>
                    }
                  >
                    <SettingsBtn tone="accent" disabled={!!busy} onClick={() => void call("join", g)}>
                      É o mesmo
                    </SettingsBtn>
                    <SettingsBtn disabled={!!busy} onClick={() => void call("ignore", g)}>
                      Não
                    </SettingsBtn>
                  </SettingsRow>
                );
              })}
            </SettingsGroup>
          )}

          <SettingsSectionLabel>Quem atende cada modelo</SettingsSectionLabel>
          <SettingsGroup>
            {view.models
              .filter((m) => !m.hidden)
              .map((m) => (
                <SettingsRow
                  key={m.id}
                  label={m.name}
                  hint={
                    m.now ? (
                      <span className="break-all">
                        {m.routes.find((r) => r.provider === m.now)?.model}
                        {m.context ? ` · ${formatTokens(m.context)}` : ""}
                      </span>
                    ) : (
                      <span className="text-status-warn">{nobodyText(m, view.lists, nameOf)}</span>
                    )
                  }
                >
                  {m.routes.length > 1 ? (
                    <select
                      className={cn(field, "w-auto")}
                      aria-label={`Quem atende ${m.name}`}
                      disabled={!!busy}
                      value={m.now}
                      onChange={(e) => void save(pickRoute(m, e.target.value)).then((ok) => ok && onMessage(`${m.name}: ${nameOf(e.target.value)} atende a partir do próximo pedido`))}
                    >
                      {!m.now && <option value="">ninguém</option>}
                      {m.routes.map((r) => (
                        <option key={r.provider} value={r.provider} disabled={view.lists[r.provider]?.no_key}>
                          {nameOf(r.provider)}
                          {view.lists[r.provider]?.no_key ? " (sem chave)" : ""}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <span className="text-[12px] text-text-2">{nameOf(m.routes[0].provider)}</span>
                  )}
                </SettingsRow>
              ))}
          </SettingsGroup>

          <SettingsSectionLabel>Onde o Claude roda</SettingsSectionLabel>
          <SettingsGroup>
            {view.sides.map((s) => (
              <SettingsRow
                key={s.id}
                label={s.label}
                hint={s.error ? <span className="text-status-warn">{s.error}</span> : s.on ? "O modelo com que as sessões novas abrem." : "Preparando…"}
              >
                {s.code === "firewall" ? (
                  <SettingsBtn tone="accent" disabled={!!busy} title="O Windows pede a permissão de administrador. A regra vale só para a rede do WSL." onClick={() => void call("firewall", {})}>
                    {busy === "firewall" ? "Aguardando…" : "Permitir no firewall"}
                  </SettingsBtn>
                ) : s.code === "fora" ? (
                  <SettingsBtn disabled={!!busy} onClick={() => void call("apply", { side: s.id })}>
                    Aplicar
                  </SettingsBtn>
                ) : (
                  s.on && (
                    <ModelSelect label={`Modelo de início em ${s.label}`} models={view.models} value={s.main} disabled={!!busy} onPick={(main) => void call("start", { side: s.id, main, fast: s.fast === s.main ? main : s.fast })} />
                  )
                )}
              </SettingsRow>
            ))}
          </SettingsGroup>

          <Stats view={view} providers={providers} week={week} setWeek={setWeek} />

          <button type="button" className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1" aria-expanded={more} onClick={() => setMore(!more)}>
            {more ? <ChevronDown size={12} /> : <ChevronRight size={12} />} Avançado do Router
          </button>
          {more && <Advanced view={view} providers={providers} busy={busy} call={call} save={save} />}
        </>
      )}
    </div>
  );
}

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

function Stats({ view, providers, week, setWeek }: { view: RouterView; providers: Names; week: boolean; setWeek: (v: boolean) => void }) {
  const rows = providers.map((p) => ({ p, s: view.stats[p.id]?.[week ? "week" : "today"] })).filter((r) => (r.s?.requests ?? 0) > 0);
  const now = Math.floor(Date.now() / 1000);
  return (
    <>
      <div className="bt-rtr-head flex items-center justify-between gap-2">
        <SettingsSectionLabel>Como cada provedor respondeu</SettingsSectionLabel>
        <div className="flex gap-1.5" role="group" aria-label="Período">
          {[false, true].map((w) => (
            <button key={String(w)} type="button" aria-pressed={week === w} className={cn("bt-settings-btn", week === w && "bt-settings-btn--accent")} onClick={() => setWeek(w)}>
              {w ? "7 dias" : "Hoje"}
            </button>
          ))}
        </div>
      </div>
      {rows.length === 0 ? (
        <SettingsHint>Nenhum pedido passou pelo Router {week ? "nos últimos 7 dias" : "hoje"}.</SettingsHint>
      ) : (
        <div className="bt-settings-panel overflow-x-auto p-2.5">
          <table className="w-full text-left text-[12px] tabular-nums text-text-1">
            <thead className="text-[11px] text-text-2">
              <tr>
                <th className="pb-1 pr-3 font-normal">Provedor</th>
                <th className="pb-1 pr-3 font-normal">Requisições</th>
                <th className="pb-1 pr-3 font-normal">Falhas</th>
                <th className="pb-1 pr-3 font-normal">1ª resposta</th>
                <th className="pb-1 font-normal">Tokens por segundo</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ p, s }) => (
                <tr key={p.id} className="border-t border-border align-top">
                  <td className="py-1 pr-3">{p.name}</td>
                  <td className="py-1 pr-3">{s!.requests.toLocaleString("pt-BR")}</td>
                  <td className="py-1 pr-3">
                    {s!.failures.toLocaleString("pt-BR")}
                    {s!.failures > 0 && s!.last_fail && (
                      <span className="block text-[11px] text-text-3">
                        {failText(s!.last_fail)}
                        {s!.last_at ? `, ${ageText(Math.floor(s!.last_at / 1000), now)}` : ""}
                      </span>
                    )}
                  </td>
                  <td className="py-1 pr-3">{firstText(s!)}</td>
                  <td className="py-1">{speedText(s!)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="mt-1.5 text-[11px] text-text-3">Valores típicos; entre parênteses, quantos pedidos foram medidos. O texto das conversas não é guardado.</p>
        </div>
      )}
    </>
  );
}

function Advanced({ view, providers, busy, call, save }: { view: RouterView; providers: Names; busy: string; call: Call; save: (m: RouterModel) => Promise<boolean> }) {
  const [open, setOpen] = useState("");
  const [adding, setAdding] = useState(false);
  const age = (at: number) => ageText(at, Math.floor(Date.now() / 1000));
  return (
    <div className="space-y-3">
      <SettingsSectionLabel>Modelos no /model</SettingsSectionLabel>
      <SettingsGroup>
        {view.models.map((m, i) => (
          <div key={m.id}>
            <SettingsRow label={<span className={m.hidden ? "text-text-3" : undefined}>{m.name}</span>} hint={<span className="break-all">{m.hidden ? "fora do /model" : m.id}</span>}>
              <IconBtn label={`Subir ${m.name}`} disabled={!!busy || i === 0} onClick={() => void call("order", { ids: move(view.models, i, -1).map((x) => x.id) })}>
                <ArrowUp size={13} />
              </IconBtn>
              <IconBtn label={`Descer ${m.name}`} disabled={!!busy || i === view.models.length - 1} onClick={() => void call("order", { ids: move(view.models, i, 1).map((x) => x.id) })}>
                <ArrowDown size={13} />
              </IconBtn>
              <SettingsBtn disabled={!!busy} onClick={() => setOpen(open === m.id ? "" : m.id)}>
                {open === m.id ? "Fechar" : "Editar"}
              </SettingsBtn>
            </SettingsRow>
            {open === m.id && (
              <ModelForm
                key={JSON.stringify(m)}
                start={m}
                view={view}
                providers={providers}
                busy={!!busy}
                onSave={(x) => void save(x).then((ok) => ok && setOpen(""))}
                onRemove={view.models.length > 1 ? () => void call("remove", { id: m.id }).then((ok) => ok && setOpen("")) : undefined}
              />
            )}
          </div>
        ))}
      </SettingsGroup>
      {adding ? (
        <div className="bt-settings-panel">
          <ModelForm
            start={{ id: "", name: "", routes: [], now: "" }}
            view={view}
            providers={providers}
            busy={!!busy}
            onSave={(x) => void call("model", { new: true, model: x }).then((ok) => ok && setAdding(false))}
            onCancel={() => setAdding(false)}
          />
        </div>
      ) : (
        <SettingsBtn disabled={!!busy} onClick={() => setAdding(true)}>
          Adicionar modelo
        </SettingsBtn>
      )}

      <SettingsGroup>
        {view.sides
          .filter((s) => s.on)
          .map((s) => (
            <SettingsRow key={s.id} label={`Tarefas rápidas em ${s.label}`} hint="O modelo que o Claude usa para resumos e títulos.">
              <ModelSelect label={`Tarefas rápidas em ${s.label}`} models={view.models} value={s.fast} disabled={!!busy} onPick={(fast) => void call("start", { side: s.id, main: s.main, fast })} />
            </SettingsRow>
          ))}
        <SettingsRow
          label="Lista de modelos dos provedores"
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
}: {
  start: RouterModel;
  view: RouterView;
  providers: Names;
  busy: boolean;
  onSave: (m: RouterModel) => void;
  onRemove?: () => void;
  onCancel?: () => void;
}) {
  const [m, setM] = useState(start);
  const [removing, setRemoving] = useState(false);
  const set = (p: Partial<RouterModel>) => setM((cur) => ({ ...cur, ...p }));
  const free = providers.filter((p) => !m.routes.some((r) => r.provider === p.id));
  const setRoute = (i: number, r: Partial<RouterModel["routes"][number]>) => set({ routes: m.routes.map((x, j) => (j === i ? { ...x, ...r } : x)) });
  return (
    <div className="space-y-2 px-3 pb-3 pt-1 text-[11.5px] text-text-2">
      <div className="grid gap-2 md:grid-cols-2">
        <label className="block">
          Nome no /model
          <input className={cn(field, "w-full")} value={m.name} onChange={(e) => set({ name: e.target.value })} />
        </label>
        <label className="block">
          Contexto (tokens)
          <input className={cn(field, "w-full")} inputMode="numeric" value={m.context || ""} placeholder="o Claude decide" onChange={(e) => set({ context: parseTokens(e.target.value) })} />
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
      <label className="flex items-center gap-1.5">
        <input type="checkbox" checked={!m.hidden} onChange={(e) => set({ hidden: !e.target.checked || undefined })} /> Mostrar no /model
      </label>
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

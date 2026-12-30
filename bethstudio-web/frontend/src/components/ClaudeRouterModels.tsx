import { Fragment, useDeferredValue, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronLeft, ChevronRight, Loader2, Plus } from "lucide-react";
import { cn } from "@/lib/utils";
import { formatTokens } from "@/lib/chatContext";
import { COMPACT_LABEL, COMPACT_TIP, compactHint, parseTokens } from "@/lib/claudeStudio";
import { AUTO_OPTIONS, askable, move, pickRoute, providerModels, setAuto, restText, whyNobody, type RouterAuto, type RouterModel, type RouterView } from "@/lib/claudeRouter";
import { dropLoses, filterModels, groupModels, keyRefused, listState, pickRequest, rulesText, seatOf, sortModels, unfitOf, type ModelFilter, type ModelGroup } from "@/lib/claudeModels";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow } from "./settings/SettingsUI";

// Configurações > Claude Studio > Modelos, com o Beth Studio Router ligado: as regras de troca, os
// modelos do /model com a fila de provedores de cada um, e a lista de tudo o que os provedores
// publicam, para marcar. As contas ficam em lib/claudeModels.ts.

const field = "h-7 min-w-0 max-w-full bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
/** Quantas linhas da lista entram por vez: são centenas de nomes. */
const STEP = 60;
/** Marcar vários seguidos vira um pedido só. */
const PICK_WAIT = 700;

type Call = (path: string, body: unknown) => Promise<boolean>;
type Names = { id: string; name: string }[];

/** O provedor que acabou de ser conectado; n muda a cada pedido. */
export interface PickGoal {
  provider: string;
  n: number;
}

interface Props {
  view: RouterView;
  providers: Names;
  busy: boolean;
  call: Call;
  save: (m: RouterModel) => Promise<boolean>;
  onMessage: (m: string) => void;
}

interface PickerProps {
  goal: PickGoal | null;
  /** o pedido foi atendido: voltar à aba depois não filtra de novo */
  onGoal: () => void;
  /** o id do provedor cuja primeira leitura ainda se espera */
  waiting: string;
  /** "Ler de novo" em andamento */
  reading: boolean;
  err: string;
  /** abre o cadastro do provedor para digitar a chave */
  onKey: (provider: string) => void;
}

export function ClaudeRouterModels({ goal, onGoal, waiting, reading, err, onKey, ...p }: Props & PickerProps) {
  return (
    <>
      <Rules view={p.view} busy={p.busy} call={p.call} />
      <Chosen {...p} />
      <Picker {...p} goal={goal} onGoal={onGoal} waiting={waiting} reading={reading} err={err} onKey={onKey} />
    </>
  );
}

/** As regras gerais: a do crédito à vista, as outras numa linha que abre. */
function Rules({ view, busy, call }: Pick<Props, "view" | "busy" | "call">) {
  const [open, setOpen] = useState(false);
  if (!view.auto) return null;
  const auto = view.auto;
  const change = (a: RouterAuto) => void call("auto", { auto: a });
  return (
    <SettingsGroup>
      <AutoRows keys={["credit"]} auto={auto} view={view} disabled={busy} onChange={change} />
      <SettingsRow label="Outras regras de troca" hint={open ? "Valem para todos os modelos. Um modelo pode ter regra própria no Avançado dele." : rulesText(auto, (id) => view.models.find((m) => m.id === id)?.name ?? id)}>
        <button type="button" className="bt-settings-btn" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? "Fechar" : "Mudar"}
        </button>
      </SettingsRow>
      {open && <AutoRows keys={["limit", "nobody", "back"]} auto={auto} view={view} disabled={busy} onChange={change} />}
    </SettingsGroup>
  );
}

/** Os modelos do /model, cada um com a fila de provedores. */
function Chosen({ view, providers, busy, call, save, onMessage }: Props) {
  // o modelo aberto no Avançado e o descanso aberto ("modelo|provedor")
  const [open, setOpen] = useState("");
  const [asked, setAsked] = useState("");
  const [moved, setMoved] = useState<{ seat: string; by: number } | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const nameOf = (id: string) => providers.find((p) => p.id === id)?.name ?? "provedor removido";
  const models = view.models;
  const now = Math.floor(Date.now() / 1000);

  const first = (m: RouterModel, provider: string) =>
    save(pickRoute(m, provider)).then((ok) => {
      if (ok) onMessage(`${m.name}: ${nameOf(provider)} passa a ser o 1º, já no próximo pedido`);
      return ok;
    });
  // a seta muda de lugar junto com o provedor: o foco vai com ela, para apertar de novo
  const shift = async (m: RouterModel, i: number, by: number) => {
    const id = m.routes[i].provider;
    if (await save({ ...m, routes: move(m.routes, i, by) })) setMoved({ seat: `${m.id}|${id}`, by });
  };
  useEffect(() => {
    if (!moved || busy) return;
    setMoved(null);
    const seat = [...(root.current?.querySelectorAll<HTMLElement>("[data-seat]") ?? [])].find((x) => x.dataset.seat === moved.seat);
    const btns = [...(seat?.querySelectorAll<HTMLButtonElement>("[data-by]") ?? [])];
    (btns.find((b) => b.dataset.by === String(moved.by) && !b.disabled) ?? btns.find((b) => !b.disabled))?.focus();
  }, [moved, busy]);

  return (
    <div ref={root} className="bt-settings-panel bt-rtr-board" data-testid="cst-board">
      <div className="bt-rtr-head">
        <h3 className="bt-rtr-title">Modelos no /model</h3>
        <p className="bt-rtr-sub">O comando /model do Claude mostra os modelos marcados. O Router escolhe o provedor pela ordem da fila: atende o primeiro que puder. Clique num provedor para ele passar a 1º.</p>
      </div>
      {models.map((m, i) => {
        const why = view.rests?.find((r) => r.models.includes(m.id) && `${m.id}|${r.provider}` === asked);
        const unfit = m.routes.flatMap((r) => {
          const text = !r.off && unfitOf(view.lists[r.provider], r.model);
          return text ? [`${nameOf(r.provider)}: ${text}`] : [];
        });
        return (
          <section key={m.id} className="bt-rtr-model" aria-label={m.name}>
            <div className="bt-rtr-model__line">
              <div className="bt-rtr-model__name">
                <span className="block text-[13px] text-text-1">{m.name}</span>
                <span className="block text-[11px] text-text-2 [overflow-wrap:anywhere]">
                  {m.routes.find((r) => r.provider === m.now)?.model ?? m.id}
                  {m.context ? `, contexto de ${formatTokens(m.context)}` : ""}
                </span>
                {m.hidden && <span className="block text-[11.5px] text-text-2">Fora do /model</span>}
              </div>
              <ol className="bt-rtr-queue" aria-label={`Fila de provedores de ${m.name}`}>
                {m.routes.map((r, j) => {
                  const name = nameOf(r.provider);
                  const s = seatOf(view, m, r.provider, now);
                  const id = `${m.id}|${r.provider}`;
                  const resting = !!view.rests?.some((x) => x.provider === r.provider && x.models.includes(m.id)) && !s.blocked && !r.off;
                  return (
                    <li key={r.provider} data-seat={id} className={cn("bt-rtr-seat", s.tone === "on" && "bt-rtr-seat--on")}>
                      {m.routes.length > 1 && (
                        <button type="button" data-by="-1" className="bt-rtr-seat__move" aria-label={`${name}: subir na fila de ${m.name}`} title="Subir na fila" disabled={busy || j === 0} onClick={() => void shift(m, j, -1)}>
                          <ChevronLeft size={13} aria-hidden />
                        </button>
                      )}
                      <button
                        type="button"
                        className="bt-rtr-seat__main"
                        aria-expanded={resting ? asked === id : undefined}
                        title={s.more ?? `${j > 0 || r.off ? "Clique para passar a 1º. " : ""}Nome neste provedor: ${r.model}`}
                        disabled={busy || s.blocked}
                        onClick={() => {
                          if (resting) setAsked(asked === id ? "" : id);
                          else if (j > 0 || r.off) void first(m, r.provider);
                        }}
                      >
                        <span className="bt-rtr-seat__who">
                          {j + 1}º {name}
                        </span>
                        <span className={cn("bt-rtr-seat__state", s.tone === "warn" && "text-status-warn")}>{s.text}</span>
                      </button>
                      {m.routes.length > 1 && (
                        <button type="button" data-by="1" className="bt-rtr-seat__move" aria-label={`${name}: descer na fila de ${m.name}`} title="Descer na fila" disabled={busy || j === m.routes.length - 1} onClick={() => void shift(m, j, 1)}>
                          <ChevronRight size={13} aria-hidden />
                        </button>
                      )}
                    </li>
                  );
                })}
              </ol>
              <button type="button" className="bt-settings-btn bt-rtr-model__more" aria-expanded={open === m.id} aria-label={`Avançado de ${m.name}`} onClick={() => setOpen(open === m.id ? "" : m.id)}>
                Avançado <ChevronDown size={12} aria-hidden className={cn(open === m.id && "rotate-180")} />
              </button>
            </div>
            {!m.now && <p className="bt-rtr-note text-status-warn">{unfit.length === m.routes.filter((r) => !r.off).length && unfit.length > 0 ? "Ninguém atende agora." : whyNobody(m, view, nameOf, now)}</p>}
            {m.now_model && (
              <p className="bt-rtr-note text-status-warn">
                Agora responde o {models.find((x) => x.id === m.now_model)?.name ?? m.now_model}, pelo {nameOf(m.now)}
              </p>
            )}
            {unfit.map((t) => (
              <p key={t} className="bt-rtr-note text-text-2">
                {t}
              </p>
            ))}
            {why && (
              <div className="bt-rtr-ask">
                <div>
                  <p className="min-w-[200px] flex-1">
                    {nameOf(why.provider)}: {restText(why, now)}
                  </p>
                  <span className="flex flex-wrap gap-1.5">
                    <SettingsBtn tone="accent" disabled={busy} onClick={() => void call("wake", { provider: why.provider, name: why.model }).then((ok) => ok && (setAsked(""), onMessage(`${nameOf(why.provider)} voltou a atender`)))}>
                      Tentar agora
                    </SettingsBtn>
                    {m.routes[0].provider !== why.provider && (
                      <SettingsBtn disabled={busy} onClick={() => void first(m, why.provider).then((ok) => ok && setAsked(""))}>
                        Passar a 1º
                      </SettingsBtn>
                    )}
                  </span>
                </div>
              </div>
            )}
            {open === m.id && (
              <div className="bt-rtr-ask">
                <div className="bt-rtr-form">
                  <Doubts model={m} view={view} busy={busy} call={call} nameOf={nameOf} />
                  <ModelForm
                    key={JSON.stringify([m.name, m.hidden, m.context, m.output, m.compact, m.routes, m.auto])}
                    start={m}
                    view={view}
                    providers={providers}
                    busy={busy}
                    onSave={(x) => void save(x).then((ok) => ok && setOpen(""))}
                    onCancel={() => setOpen("")}
                    onRemove={models.length > 1 ? () => void call("remove", { id: m.id }).then((ok) => ok && setOpen("")) : undefined}
                    order={
                      <span className="flex flex-wrap items-center gap-1.5">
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
                </div>
              </div>
            )}
          </section>
        );
      })}
    </div>
  );
}

/** Outro provedor parece ter o mesmo modelo com outro nome: só no Avançado, sem chamar atenção. */
function Doubts({ model, view, busy, call, nameOf }: { model: RouterModel; view: RouterView; busy: boolean; call: Call; nameOf: (id: string) => string }) {
  const list = askable(view).filter((g) => g.model === model.id);
  if (!list.length) return null;
  return (
    <div>
      <div className="text-text-1">Pode ser o mesmo modelo, com outro nome</div>
      {list.map((g) => (
        <div key={g.provider + g.name} className="mt-1 flex flex-wrap items-center gap-1.5">
          <span className="min-w-[160px] flex-1 [overflow-wrap:anywhere]">
            {nameOf(g.provider)}: {g.name}
          </span>
          <SettingsBtn disabled={busy} onClick={() => void call("join", g)}>
            Adicionar
          </SettingsBtn>
          <SettingsBtn disabled={busy} onClick={() => void call("ignore", g)}>
            É outro modelo
          </SettingsBtn>
        </div>
      ))}
    </div>
  );
}

/** Tudo o que os provedores publicam, uma linha por nome. */
function Picker({ view, providers, busy, call, save, onMessage, goal, onGoal, waiting, reading, err, onKey }: Props & PickerProps) {
  const [f, setF] = useState<ModelFilter>({ q: "", provider: goal?.provider ?? "", free: false, all: false });
  const [shown, setShown] = useState(STEP);
  const [want, setWant] = useState<ReadonlyMap<string, boolean>>(new Map());
  const [confirm, setConfirm] = useState("");
  const [failed, setFailed] = useState(false);
  const [adding, setAdding] = useState(false);
  const head = useRef<HTMLHeadingElement>(null);
  const change = (p: Partial<ModelFilter>) => {
    setF((cur) => ({ ...cur, ...p }));
    setShown(STEP);
  };

  // chegou de "Conectar" ou de "Escolher modelos": a lista já filtrada, à vista
  useEffect(() => {
    if (!goal) return;
    setF({ q: "", provider: goal.provider, free: false, all: false });
    setShown(STEP);
    head.current?.focus({ preventScroll: true });
    head.current?.scrollIntoView({ block: "start" });
    onGoal();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [goal]);

  const groups = useMemo(() => groupModels(view, providers), [view, providers]);
  // digitar não espera a lista
  const late = useDeferredValue(f);
  // quem estava marcado quando o filtro mudou fica em cima; marcar agora não tira a linha do lugar
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const top = useMemo(() => new Set(groups.filter((g) => g.on).map((g) => g.key)), [late, groups.length]);
  const found = useMemo(() => sortModels(filterModels(groups, late), top), [groups, late, top]);
  const parked = useMemo(() => (late.all ? 0 : filterModels(groups, { ...late, all: true }).length - found.length), [groups, late, found]);

  const send = useRef<() => Promise<void>>(async () => undefined);
  send.current = async () => {
    const r = pickRequest(groups, want);
    let ok = true;
    if (r.add.length || r.remove.length) ok = await call("pick", { add: r.add, remove: r.remove });
    for (const m of r.show) ok = ok && (await save(m));
    setFailed(!ok);
    // o que foi clicado durante o envio fica para o próximo
    setWant((cur) => new Map([...cur].filter(([k, v]) => want.get(k) !== v)));
    const n = r.add.length + r.show.length;
    if (ok && n + r.remove.length) onMessage(n ? `${n === 1 ? "1 modelo entrou" : `${n} modelos entraram`} no /model` : "Modelo fora do /model");
  };
  useEffect(() => {
    if (!want.size || busy) return;
    const t = window.setTimeout(() => void send.current(), PICK_WAIT);
    return () => window.clearTimeout(t);
  }, [want, busy]);
  // sair da aba antes do prazo não perde o clique
  const pending = useRef(0);
  pending.current = want.size;
  useEffect(() => () => void (pending.current && send.current()), []);

  const isOn = (g: ModelGroup) => want.get(g.key) ?? g.on;
  const left = groups.filter(isOn).length + view.models.filter((m) => !m.hidden && !groups.some((g) => g.models.includes(m))).length;
  const mark = (g: ModelGroup, on: boolean) => {
    setFailed(false);
    setConfirm("");
    setWant((cur) => new Map(cur).set(g.key, on));
  };
  const toggle = (g: ModelGroup) => {
    if (isOn(g) && g.on && dropLoses(g)) setConfirm(g.key);
    else mark(g, !isOn(g));
  };
  const nameOf = (id: string) => providers.find((p) => p.id === id)?.name ?? "provedor removido";
  const refresh = (
    <SettingsBtn disabled={busy} onClick={() => void call("refresh", {})}>
      {reading ? "Lendo…" : "Ler de novo"}
    </SettingsBtn>
  );
  const l = f.provider ? view.lists[f.provider] : undefined;
  const state = f.provider ? listState(l, waiting === f.provider || reading) : "lida";
  const refused = keyRefused(l);

  // a lista de quem acabou de ser conectado chega depois e só então há o que rolar. Quem já foi para
  // outro lugar da tela fica onde está
  useEffect(() => {
    if (document.activeElement === head.current) head.current?.scrollIntoView({ block: "start" });
  }, [groups.length, f.provider]);

  return (
    <div className="bt-settings-panel bt-rtr-board" data-testid="cst-picker">
      <div className="bt-rtr-head">
        <h3 ref={head} tabIndex={-1} className="bt-rtr-title outline-none">
          Escolher modelos
        </h3>
        <p className="bt-rtr-sub">Tudo o que os seus provedores oferecem, uma linha por nome. Marque os que você quer ver no /model.</p>
        <div className="bt-rtr-filters">
          <input type="search" className={cn(field, "min-w-[150px] flex-1")} spellCheck={false} aria-label="Buscar modelo" placeholder="Buscar modelo" value={f.q} onChange={(e) => change({ q: e.target.value })} />
          <select className={field} aria-label="Provedor" value={f.provider} onChange={(e) => change({ provider: e.target.value })}>
            <option value="">Todos os provedores</option>
            {providers.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
          <label>
            <input type="checkbox" checked={f.free} onChange={(e) => change({ free: e.target.checked })} /> Sem censura
          </label>
          <label title="Modelos de voz, imagem, vídeo e embedding. Eles não conversam com o Claude Code.">
            <input type="checkbox" checked={f.all} onChange={(e) => change({ all: e.target.checked })} /> Mostrar voz e imagem
          </label>
        </div>
      </div>

      {state !== "lida" && (
        <div className="bt-rtr-status" role="status">
          {state === "lendo" && <Loader2 size={13} aria-hidden className="shrink-0 animate-spin motion-reduce:animate-none" />}
          <span className={cn("min-w-[180px] flex-1", state !== "lendo" && "text-status-warn")}>
            {state === "lendo" && `Lendo a lista de ${nameOf(f.provider)}…`}
            {state === "sem_chave" && `${nameOf(f.provider)} está sem chave.`}
            {state === "erro" && refused && `${nameOf(f.provider)} recusou a chave. Confira se ela é desse provedor e ainda vale.`}
            {state === "erro" && !refused && `Não consegui ler a lista de ${nameOf(f.provider)}: ${l?.error}.`}
            {state === "nao_lida" && `A lista de ${nameOf(f.provider)} ainda não foi lida.`}
          </span>
          {(state === "sem_chave" || refused) && (
            <SettingsBtn tone="accent" disabled={busy} onClick={() => onKey(f.provider)}>
              {refused ? "Trocar a chave" : "Digitar a chave"}
            </SettingsBtn>
          )}
          {(state === "erro" || state === "nao_lida") && refresh}
        </div>
      )}
      {failed && err && (
        <p className="bt-rtr-status text-status-err" role="alert">
          {err}
        </p>
      )}

      <ul className="bt-rtr-list" aria-label="Modelos dos provedores">
        {found.slice(0, shown).map((g) => {
          const on = isOn(g);
          const last = on && left <= 1;
          const stuck = !on && g.usable === 0;
          return (
            <li key={g.key}>
              <label className={cn("bt-rtr-pick", stuck && "bt-rtr-pick--stuck")} title={last ? "Deixe pelo menos um modelo no /model" : undefined}>
                <input type="checkbox" checked={on} disabled={stuck || last} onChange={() => toggle(g)} />
                <span className="bt-rtr-pick__name">
                  {g.name}
                  {g.context > 0 && <span className="text-text-2" title="Contexto: o tamanho máximo da conversa, em tokens"> · {formatTokens(g.context)}</span>}
                  {!on && g.models.length > 0 && <span className="text-text-2"> · fora do /model</span>}
                </span>
                <span className="bt-rtr-pick__who">
                  {g.offers.map((o, i) => (
                    <Fragment key={o.provider}>
                      {i > 0 && ", "}
                      <span className={o.why ? "text-text-3" : undefined}>
                        {nameOf(o.provider)}
                        {o.why && ` (${o.why})`}
                      </span>
                    </Fragment>
                  ))}
                </span>
              </label>
              {confirm === g.key && (
                <div className="bt-rtr-ask" role="alert">
                  <div>
                    <p className="min-w-[200px] flex-1">{dropLoses(g)}</p>
                    <span className="flex gap-1.5">
                      <SettingsBtn tone="danger" onClick={() => mark(g, false)}>
                        Tirar
                      </SettingsBtn>
                      <SettingsBtn onClick={() => setConfirm("")}>Cancelar</SettingsBtn>
                    </span>
                  </div>
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {found.length === 0 && state !== "lendo" && <SettingsHint className="px-3.5 pb-3">Nenhum modelo com esses filtros.</SettingsHint>}
      <div className="bt-rtr-foot">
        <span className="min-w-[180px] flex-1" role="status">
          {found.length === 1 ? "1 modelo" : `${found.length} modelos`}
          {parked > 0 && ` · ${parked} de voz ou imagem ${parked === 1 ? "escondido" : "escondidos"}`}
        </span>
        {found.length > shown && <SettingsBtn onClick={() => setShown(shown + STEP)}>Mostrar mais {Math.min(STEP, found.length - shown)}</SettingsBtn>}
        {state === "lida" && refresh}
      </div>
      {adding ? (
        <div className="bt-rtr-new">
          <ModelForm start={{ id: "", name: "", routes: [], now: "" }} view={view} providers={providers} busy={busy} onSave={(x) => void call("model", { new: true, model: x }).then((ok) => ok && setAdding(false))} onCancel={() => setAdding(false)} />
        </div>
      ) : (
        <button type="button" className="bt-rtr-add" disabled={busy} onClick={() => setAdding(true)}>
          <Plus size={13} aria-hidden /> Não está na lista? Adicionar pelo nome
        </button>
      )}
    </div>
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
          Nome mostrado no /model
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
            <span className="w-[160px] max-w-full truncate text-[12px] text-text-1" title={name}>
              {name}
            </span>
            <input className={cn(field, "min-w-[min(160px,100%)] flex-1")} list={list} spellCheck={false} aria-label={`Nome do modelo em ${name}`} placeholder="nome exato nesse provedor" value={r.model} onChange={(e) => setRoute(i, { model: e.target.value.trim() })} />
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
      {view.auto && start.id && <div className="text-text-1">Regra própria deste modelo</div>}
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

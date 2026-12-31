import { Fragment, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Check, ChevronDown, ChevronRight } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { restShort, restsOf, type RouterModel, type RouterView } from "@/lib/claudeRouter";
import * as st from "@/lib/claudeStats";
import { limitError } from "@/lib/limitStopped";
import { cn } from "@/lib/utils";
import { SpendName } from "./ProviderSpend";
import { SettingsBtn, SettingsHint } from "./settings/SettingsUI";

// Configurações > Claude Studio > Estatísticas (claude_router_board.go). Um cartão por modelo: em
// cima, a frase de quem foi melhor; embaixo, os provedores dele na mesma régua. Evolução, tokens,
// falhas e trocas ficam recolhidos. No topo, os pedidos em andamento e as últimas trocas. Só pergunta ao
// Studio enquanto está na tela. A mesma tela abre sozinha em Ferramentas (RouterStatsPage.tsx).

const EVERY = 15_000;
const LIVE_EVERY = 4_000;
type Names = { id: string; name: string }[];
type NameOf = (id: string) => string;

export function ClaudeStudioStats({
  conn,
  view,
  providers,
  onPick,
  onOpenModels,
  onDetach,
}: {
  conn: Connection;
  view: RouterView;
  providers: Names;
  /** passa o modelo para o provedor, como na tabela de Modelos */
  onPick: (model: RouterModel, provider: string) => void;
  onOpenModels: () => void;
  /** abre esta tela em janela própria; sem ele, já está nela */
  onDetach?: () => void;
}) {
  const [days, setDays] = useState(1);
  const [model, setModel] = useState("");
  const [side, setSide] = useState("");
  const [data, setData] = useState<st.StatsView | null>(null);
  const [asked, setAsked] = useState(""); // os filtros de data: outros na tela = ainda lendo
  const [err, setErr] = useState("");
  const path = st.statsPath(days, model, side);

  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (!document.hidden) {
        try {
          const v = await conn.api<st.StatsView>(path);
          if (!alive) return;
          setData(v);
          setAsked(path);
          setErr("");
        } catch (e) {
          if (alive) setErr(limitError(e));
        }
      }
      if (alive) timer = setTimeout(() => void read(), EVERY);
    };
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [conn, path]);

  const live = useLive(conn, view.on);
  const nameOf: NameOf = (id) => providers.find((p) => p.id === id)?.name ?? data?.providers[id] ?? "Provedor removido";
  const modelName: NameOf = (id) => data?.all_models.find((m) => m.id === id)?.name ?? view.models.find((m) => m.id === id)?.name ?? id;
  const shown = data?.models.filter((m) => m.asked || m.providers.length) ?? [];
  // o filtro escolhido continua na lista mesmo sem medidas no período novo
  const pick = (list: st.StatsView["all_models"], cur: string, name: string) => (cur && !list.some((x) => x.id === cur) ? [...list, { id: cur, name }] : list);

  const detach = onDetach && (
    <button type="button" className="bt-rst-link" onClick={onDetach}>
      Abrir em janela própria
    </button>
  );

  return (
    <div className="bt-rst" data-testid="cst-stats">
      {live ? (
        <NowPanel live={live} providers={providers} nameOf={nameOf} modelName={modelName} detach={detach} />
      ) : (
        detach && <div className="bt-rst-bar">{detach}</div>
      )}
      {data?.since && (
        <div className="bt-rst-bar">
          <span className="bt-term-grid-seg" role="group" aria-label="Período">
            {st.PERIODS.map((p) => (
              <button key={p.days} type="button" aria-pressed={days === p.days} className={cn("bt-term-grid-seg__btn", days === p.days && "bt-term-grid-seg__btn--on")} onClick={() => setDays(p.days)}>
                {p.label}
              </button>
            ))}
          </span>
          <Filter label="Modelo" all="Todos os modelos" value={model} list={pick(data.all_models, model, modelName(model))} onPick={setModel} />
          <Filter label="De onde veio" all="Windows e WSL" value={side} list={pick(data.all_sides, side, side)} onPick={setSide} />
          <button type="button" className="bt-rst-link" onClick={onOpenModels}>
            Ordem de prioridade
          </button>
        </div>
      )}
      {err && (
        <SettingsHint className="text-status-err">
          <span role="alert">{err}</span>
        </SettingsHint>
      )}
      {!data && !err && <SettingsHint>Lendo as medidas…</SettingsHint>}
      {data && (
        <div className={cn("bt-rst-list", asked !== path && "bt-rst-list--old")} aria-busy={asked !== path}>
          {shown.length === 0 && <p className="bt-settings-panel bt-rst-empty">{st.emptyText(data, !!model || !!side)}</p>}
          {shown.map((m) => (
            <ModelCard key={m.id} m={m} data={data} view={view} live={live} providers={providers} nameOf={nameOf} modelName={modelName} alone={shown.length === 1} onPick={onPick} />
          ))}
          {shown.length > 0 && (
            <SettingsHint>
              {st.sinceText(data)} Valores típicos: metade dos pedidos ficou abaixo, metade acima. “Melhor” só aparece quando a diferença não é acaso. Uma nova tentativa conta para o provedor que falhou.
            </SettingsHint>
          )}
        </div>
      )}
    </div>
  );
}

/** Quem atende agora: a leitura leve, só com o Router ligado e a página visível. */
function useLive(conn: Connection, on: boolean): st.LiveView | null {
  const [live, setLive] = useState<st.LiveView | null>(null);
  useEffect(() => {
    if (!on) return setLive(null);
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      clearTimeout(timer);
      if (!document.hidden) {
        try {
          const v = await conn.api<st.LiveView>(st.LIVE_PATH);
          if (alive) setLive(v);
        } catch {
          if (alive) setLive(null); // Studio anterior ou sem conexão: melhor nada do que um "agora" velho
        }
      }
      if (alive) {
        clearTimeout(timer);
        timer = setTimeout(() => void read(), LIVE_EVERY);
      }
    };
    const seen = () => {
      if (!document.hidden) void read(); // voltou à tela: não espera a próxima volta
    };
    void read();
    document.addEventListener("visibilitychange", seen);
    return () => {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", seen);
    };
  }, [conn, on]);
  return live;
}

function NowPanel({ live, providers, nameOf, modelName, detach }: { live: st.LiveView; providers: Names; nameOf: NameOf; modelName: NameOf; detach?: ReactNode }) {
  const groups = st.flightGroups(live.flights ?? []);
  return (
    <section className="bt-settings-panel bt-rst-card bt-rst-nowbox" aria-label="Agora">
      <header>
        <h3>Agora</h3>
        {detach}
      </header>
      {!live.running && <p className="bt-rst-warn">O Router não está respondendo.</p>}
      {live.running &&
        (live.flights === null ? (
          <p className="bt-rst-rest">
            {live.active ? `${st.countText(live.active, "pedido", "pedidos")} em andamento. ` : ""}O Router em uso é de uma versão anterior e não diz quem atende cada pedido.
          </p>
        ) : groups.length === 0 ? (
          <p className="bt-rst-rest">Nenhum pedido em andamento.</p>
        ) : (
          <ul>
            {groups.map((g) => (
              <li key={JSON.stringify([g.provider, g.model, g.other, g.from, g.why])}>
                <span className="bt-rst-name">
                  <i aria-hidden data-slot={st.colorSlot(g.provider, providers)} />
                  <SpendName id={g.provider}>{nameOf(g.provider)}</SpendName>
                </span>
                <span>
                  {modelName(g.model)}
                  {g.other && `, com ${modelName(g.other)} no lugar`}
                  <span className="bt-rst-note">
                    {" "}
                    · {st.flightText(g, live.now)}
                    {g.from && ` · veio de ${nameOf(g.from)}: ${st.switchWhy(g.why ?? "")}`}
                  </span>
                </span>
              </li>
            ))}
          </ul>
        ))}
      {live.running && (
        <div className="bt-rst-switches">
          {live.switches.length === 0 && <p className="bt-rst-rest">Nenhuma troca de provedor nas últimas 24 horas.</p>}
          {live.switches.slice(0, 3).map((s, i) => {
            const x = st.switchLine(s, nameOf, modelName, live.now);
            return (
              <p key={JSON.stringify([s.model, s.from, s.to, s.why, s.other])}>
                {i === 0 && "Última troca: "}
                <b>{x.route}</b> <span className="bt-rst-note">{x.text}</span>
              </p>
            );
          })}
        </div>
      )}
    </section>
  );
}

function Filter({ label, all, value, list, onPick }: { label: string; all: string; value: string; list: { id: string; name: string }[]; onPick: (v: string) => void }) {
  if (list.length < 2 && !value) return null;
  return (
    <select className="bt-field bt-rst-select" aria-label={label} value={value} onChange={(e) => onPick(e.target.value)}>
      <option value="">{all}</option>
      {list.map((x) => (
        <option key={x.id} value={x.id}>
          {x.name}
        </option>
      ))}
    </select>
  );
}

function ModelCard({
  m,
  data,
  view,
  live,
  providers,
  nameOf,
  modelName,
  alone,
  onPick,
}: {
  m: st.StatModel;
  data: st.StatsView;
  view: RouterView;
  live: st.LiveView | null;
  providers: Names;
  nameOf: NameOf;
  modelName: NameOf;
  alone: boolean;
  onPick: (model: RouterModel, provider: string) => void;
}) {
  const [opened, setOpened] = useState<boolean | null>(null);
  const open = opened ?? alone;
  const id = useId();
  const model = view.on ? view.models.find((x) => x.id === m.id) : undefined;
  const rows = st.rowsOf(m, model);
  const max = st.scales(rows);
  const says = st.verdict(m, nameOf);
  const moves = st.autoMoves(m);
  const now = st.nowLine(m.id, live, nameOf, modelName);
  return (
    <section className="bt-settings-panel bt-rst-card" aria-labelledby={`${id}-t`}>
      <header>
        <h3 id={`${id}-t`}>{m.name}</h3>
        <span>
          {st.countText(m.asked, "pedido", "pedidos")}
          {m.instead > 0 && `, mais ${m.instead.toLocaleString("pt-BR")} no lugar de outro modelo`}
        </span>
      </header>
      {now && (
        <div className="bt-rst-live">
          <p>
            {now.label}{" "}
            {now.who.map((id, i) => (
              <Fragment key={id}>
                {i > 0 && ", "}
                <b>
                  <SpendName id={id}>{nameOf(id)}</SpendName>
                </b>
              </Fragment>
            ))}
            {now.text && <span className="bt-rst-note"> · {now.text}</span>}
          </p>
          {now.warn && <p className="bt-rst-warn">{now.warn}</p>}
        </div>
      )}
      <div className="bt-rst-verdict">
        {says.wins.map((w) => (
          <p key={w.id}>
            <Check size={14} aria-hidden />
            <span>
              <b>{nameOf(w.id)}</b> {w.text}
            </span>
          </p>
        ))}
        {says.rest && <p className="bt-rst-rest">{says.rest}</p>}
        {m.nobody > 0 && <p className="bt-rst-warn">{m.nobody === 1 ? "1 pedido ficou sem ninguém para atender." : `${m.nobody.toLocaleString("pt-BR")} pedidos ficaram sem ninguém para atender.`}</p>}
      </div>
      <table className="bt-rst-table">
        <thead>
          <tr>
            <th scope="col">Provedor</th>
            <th scope="col" title="Tempo típico até o primeiro pedaço da resposta. O traço claro vai até a espera que só 1 em cada 20 pedidos passa.">
              Início da resposta
            </th>
            <th scope="col" title="Velocidade típica com que o texto chega, depois de começar">
              Tokens por segundo
            </th>
            <th scope="col" title="De cada 100 pedidos enviados a ele, quantos não atendeu">
              Falhas
            </th>
            {model && (
              <th scope="col">
                <span className="sr-only">Prioridade</span>
              </th>
            )}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <Row key={r.id} r={r} m={m} max={max} slot={st.colorSlot(r.id, providers)} name={nameOf(r.id)} ranked={rows.length > 1} action={model && <Action r={r} model={model} view={view} live={live} name={nameOf(r.id)} onPick={onPick} />} />
          ))}
        </tbody>
      </table>
      <button type="button" className="bt-rst-more" aria-expanded={open} onClick={() => setOpened(!open)}>
        {open ? <ChevronDown size={13} aria-hidden /> : <ChevronRight size={13} aria-hidden />}
        Evolução, tokens e trocas{moves > 0 && ` (${st.countText(moves, "troca automática", "trocas automáticas")})`}
      </button>
      {open && <Details m={m} data={data} rows={rows} providers={providers} nameOf={nameOf} modelName={modelName} />}
    </section>
  );
}

function Action({ r, model, view, live, name, onPick }: { r: st.StatRow; model: RouterModel; view: RouterView; live: st.LiveView | null; name: string; onPick: (model: RouterModel, provider: string) => void }) {
  const busy = st.flightsAt(live, model.id, r.id);
  // o próximo pedido vai para ele, mesmo em descanso quando não há outro
  const plan = live?.running ? live.models.find((x) => x.id === model.id) : undefined;
  const next = plan ? plan.provider === r.id && !plan.other : model.now === r.id && !model.now_model;
  // os pedidos em andamento estão com outro: este só recebe as conversas que começarem agora
  if (!busy && next && live?.flights?.some((f) => f.model === model.id)) return <span className="bt-rst-note">Conversas novas</span>;
  if (!busy && !next) return <RowState r={r} model={model} view={view} name={name} onPick={onPick} />;
  return (
    <>
      <span className="bt-rst-now">Atende agora</span>
      {busy > 0 && <span className="bt-rst-sub">{busy.toLocaleString("pt-BR")} em andamento</span>}
      {next ? plan?.rest && <span className="bt-rst-sub">{restShort(plan.rest)}</span> : <span className="bt-rst-sub"><RowState r={r} model={model} view={view} name={name} onPick={onPick} /></span>}
    </>
  );
}

/** O que impede este provedor de atender, ou o botão para passar o modelo a ele. */
function RowState({ r, model, view, name, onPick }: { r: st.StatRow; model: RouterModel; view: RouterView; name: string; onPick: (model: RouterModel, provider: string) => void }) {
  if (!model.routes.some((x) => x.provider === r.id)) return <span className="bt-rst-note">Fora da lista</span>;
  if (view.lists[r.id]?.no_key) return <span className="bt-rst-note">Sem chave</span>;
  const rest = restsOf(view, model.id).find((x) => x.provider === r.id);
  if (rest) return <span className="bt-rst-note">{restShort(rest.why)}</span>;
  return (
    <SettingsBtn title={`${name} passa a atender ${model.name} no próximo pedido`} onClick={() => onPick(model, r.id)}>
      Usar
    </SettingsBtn>
  );
}

function Row({ r, m, max, slot, name, ranked, action }: { r: st.StatRow; m: st.StatModel; max: ReturnType<typeof st.scales>; slot: number; name: string; ranked: boolean; action?: React.ReactNode }) {
  const p = r.data;
  const cells = p?.requests ? 3 : 1;
  return (
    <tr>
      <th scope="row">
        <span className="bt-rst-name">
          <i aria-hidden data-slot={slot} />
          <SpendName id={r.id} icon>
            {name}
          </SpendName>
        </span>
        <span className="bt-rst-sub">
          {[r.rank > 0 && ranked && `${r.rank}º da lista`, r.off && "desligado neste modelo", !!p?.requests && st.countText(p.requests, "envio", "envios")].filter(Boolean).join(" · ")}
        </span>
      </th>
      {cells === 1 && (
        <td colSpan={3} className="bt-rst-none">
          Nenhum pedido neste período
        </td>
      )}
      {p && cells === 3 && (
        <>
          <Cell label="Início da resposta" stat={p.first} best={m.best.first === r.id} value={st.secText(p.first.v)} width={st.pct(p.first.v, max.first)} far={st.showWorst(p) ? st.pct(p.worst.v, max.first) : undefined} sub={st.showWorst(p) ? `1 em 20 passa de ${st.secText(p.worst.v)}` : ""} />
          <Cell label="Tokens por segundo" stat={p.tps} best={m.best.tps === r.id} value={st.TRENDS[1].fmt(p.tps.v)} width={st.pct(p.tps.v, max.tps)} />
          <Cell label="Falhas" best={m.best.fails === r.id} value={st.rateText(st.failRate(p))} width={st.pct(st.failRate(p), max.fails)} bad sub={p.failures ? st.whyText(p.why, 1) : ""} title={p.failures ? st.whyText(p.why) : undefined} />
        </>
      )}
      {action !== undefined && <td className="bt-rst-act">{action}</td>}
    </tr>
  );
}

function Cell({
  label,
  stat,
  best,
  value,
  width,
  far,
  sub,
  bad,
  title,
}: {
  label: string;
  stat?: st.Stat;
  best: boolean;
  value: string;
  width: number;
  /** até onde vai a espera de 1 em cada 20 */
  far?: number;
  sub?: string;
  bad?: boolean;
  title?: string;
}) {
  if (stat && !stat.n)
    return (
      <td data-label={label} className="bt-rst-none">
        não medido
      </td>
    );
  const few = stat && !stat.ok;
  return (
    <td data-label={label} title={title ?? (stat ? `Medido em ${st.countText(stat.n, "pedido", "pedidos")}` : undefined)}>
      <span className={cn("bt-rst-val", few && "bt-rst-val--few")}>
        {value}
        {best && (
          <em>
            <Check size={11} aria-hidden /> melhor
          </em>
        )}
      </span>
      <span className="bt-rst-track" aria-hidden>
        {far !== undefined && <i className="bt-rst-far" style={{ width: `${far}%` }} />}
        {width > 0 && <i className={cn("bt-rst-fill", best && "bt-rst-fill--best", bad && !best && "bt-rst-fill--bad")} style={{ width: `${width}%` }} />}
      </span>
      {(sub || few) && (
        <span className="bt-rst-sub">
          {few ? `só ${st.countText(stat.n, "pedido medido", "pedidos medidos")}` : sub}
        </span>
      )}
    </td>
  );
}

function Details({ m, data, rows, providers, nameOf, modelName }: { m: st.StatModel; data: st.StatsView; rows: st.StatRow[]; providers: Names; nameOf: NameOf; modelName: NameOf }) {
  const [table, setTable] = useState(false);
  const live = rows.flatMap((r) => (r.data?.requests ? [r.data] : []));
  const series = live.map((p) => ({ id: p.id, name: nameOf(p.id), slot: st.colorSlot(p.id, providers), points: p.points }));
  const cancelled = m.providers.reduce((n, p) => n + p.cancelled, 0);
  const unit = data.days === 1 ? "hora" : "dia";
  return (
    <div className="bt-rst-details">
      {live.length > 0 &&
        (data.times.length < 2 ? (
          <p className="bt-rst-rest">{data.days === 1 ? "A evolução aparece a partir da segunda hora com pedidos." : "A evolução aparece a partir do segundo dia de medidas. Por hora, veja Hoje."}</p>
        ) : (
          <>
            <div className="bt-rst-legend">
              {series.map((s) => (
                <span key={s.id}>
                  <i aria-hidden data-slot={s.slot} />
                  {s.name}
                </span>
              ))}
              <button type="button" className="bt-rst-link" aria-pressed={table} onClick={() => setTable(!table)}>
                {table ? "Ver em gráfico" : "Ver em tabela"}
              </button>
            </div>
            {table ? (
              <TrendTable times={data.times} series={series} unit={unit} />
            ) : (
              <div className="bt-rst-charts">
                {st.TRENDS.map((t) => (
                  <TrendChart key={t.key} t={t} times={data.times} series={series} />
                ))}
              </div>
            )}
            <p className="bt-rst-rest">
              Cada {unit} com menos de {st.MIN_POINT} pedidos medidos fica em branco nos dois primeiros.
            </p>
          </>
        ))}
      <div className="bt-rst-cols">
        {live.length > 0 && (
          <div>
            <h4>Tokens</h4>
            <table className="bt-rst-mini">
              <thead>
                <tr>
                  <th scope="col">Provedor</th>
                  <th scope="col" title="Texto enviado que o provedor precisou ler de novo">
                    Entrada nova
                  </th>
                  <th scope="col" title="Texto enviado que ele já tinha guardado: responde antes e costuma custar menos">
                    Do cache
                  </th>
                  <th scope="col">Saída</th>
                </tr>
              </thead>
              <tbody>
                {live.map((p) => (
                  <tr key={p.id}>
                    <th scope="row">{nameOf(p.id)}</th>
                    {[p.in, p.cached, p.out].map((n, i) => (
                      <td key={i} title={n.toLocaleString("pt-BR")}>
                        {st.tokensText(n)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div>
          <h4>Falhas</h4>
          {live.some((p) => p.failures) ? (
            <ul>
              {live
                .filter((p) => p.failures)
                .map((p) => (
                  <li key={p.id}>
                    <b>{nameOf(p.id)}</b> {st.whyText(p.why)}
                  </li>
                ))}
            </ul>
          ) : (
            <p className="bt-rst-rest">Nenhuma neste período.</p>
          )}
          {cancelled > 0 && <p className="bt-rst-rest">{st.countText(cancelled, "pedido cancelado por você não conta", "pedidos cancelados por você não contam")}.</p>}
        </div>
        <div>
          <h4>Trocas automáticas</h4>
          {m.moves.length ? (
            <ul>
              {st.moveLines(m.moves, nameOf, modelName, data.now).map((x) => (
                <li key={x.route + x.why}>
                  <b>{x.route}</b> {x.why}
                </li>
              ))}
            </ul>
          ) : (
            <p className="bt-rst-rest">Nenhuma neste período.</p>
          )}
        </div>
      </div>
    </div>
  );
}

type Series = { id: string; name: string; slot: number; points: st.StatPoint[] }[];

function TrendTable({ times, series, unit }: { times: string[]; series: Series; unit: string }) {
  return (
    <div className="overflow-x-auto">
      <table className="bt-rst-mini">
        <thead>
          <tr>
            <th scope="col">{unit === "hora" ? "Hora" : "Dia"}</th>
            {series.flatMap((s) =>
              st.TRENDS.map((t) => (
                <th key={s.id + t.key} scope="col">
                  {s.name}: {t.title.toLowerCase()}
                </th>
              )),
            )}
          </tr>
        </thead>
        <tbody>
          {times.map((x, i) => (
            <tr key={x}>
              <th scope="row">{st.timeText(x)}</th>
              {series.flatMap((s) =>
                st.TRENDS.map((t) => {
                  const v = t.pick(s.points[i]);
                  return <td key={s.id + t.key}>{v === null ? "–" : t.fmt(v)}</td>;
                }),
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const H = 132;
const TIP = 170; // largura reservada ao balão, para ele não sair do cartão
const PAD = { l: 44, r: 10, t: 8, b: 20 };

/** Uma medida ao longo do tempo, uma linha por provedor. O ponteiro ou as setas mostram os valores. */
function TrendChart({ t, times, series }: { t: st.Trend; times: string[]; series: Series }) {
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(300);
  const [at, setAt] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const seen = () => setW(Math.max(160, el.clientWidth));
    seen();
    const ro = new ResizeObserver(seen);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const vals = series.map((s) => s.points.map(t.pick));
  const scale = st.ticks(Math.max(0, ...vals.flat().map((v) => v ?? 0)));
  const top = scale[scale.length - 1];
  const x = (i: number) => PAD.l + ((w - PAD.l - PAD.r) * i) / Math.max(1, times.length - 1);
  const y = (v: number) => H - PAD.b - ((H - PAD.t - PAD.b) * v) / top;
  const cur = at === null || at >= times.length ? null : at;
  const step = (by: number) => setAt((a) => Math.max(0, Math.min(times.length - 1, (a ?? times.length - 1 - by) + by)));
  return (
    <figure>
      <figcaption>{t.title}</figcaption>
      <div
        ref={box}
        className="bt-rst-plot"
        tabIndex={0}
        role="group"
        aria-label={`${t.title}: use as setas para ver os valores`}
        onPointerMove={(e) => {
          const px = e.clientX - e.currentTarget.getBoundingClientRect().left;
          setAt(Math.max(0, Math.min(times.length - 1, Math.round(((px - PAD.l) / (w - PAD.l - PAD.r)) * (times.length - 1)))));
        }}
        onPointerLeave={() => setAt(null)}
        onFocus={() => setAt((a) => a ?? times.length - 1)}
        onBlur={() => setAt(null)}
        onKeyDown={(e) => {
          if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
          e.preventDefault();
          step(e.key === "ArrowLeft" ? -1 : 1);
        }}
      >
        <svg width={w} height={H} aria-hidden>
          {scale.map((v) => (
            <g key={v}>
              <line x1={PAD.l} x2={w - PAD.r} y1={y(v)} y2={y(v)} className={v ? "bt-rst-grid" : "bt-rst-base"} />
              <text x={PAD.l - 6} y={y(v) + 4} textAnchor="end">
                {t.fmt(v)}
              </text>
            </g>
          ))}
          {st.labelsAt(times.length, w > 300 ? 5 : 3).map((i) => (
            <text key={i} x={x(i)} y={H - 5} textAnchor={i === 0 ? "start" : i === times.length - 1 ? "end" : "middle"}>
              {st.timeText(times[i])}
            </text>
          ))}
          {cur !== null && <line x1={x(cur)} x2={x(cur)} y1={PAD.t} y2={H - PAD.b} className="bt-rst-cross" />}
          {series.map((s, k) => {
            const line = st.linePath(vals[k], x, y);
            const v = cur === null ? null : vals[k][cur];
            return (
              <g key={s.id} data-slot={s.slot}>
                <path d={line.d} />
                {line.dots.map((i) => (
                  <circle key={i} cx={x(i)} cy={y(vals[k][i]!)} r={4} />
                ))}
                {v !== null && <circle cx={x(cur!)} cy={y(v)} r={4} />}
              </g>
            );
          })}
        </svg>
        {cur !== null && (
          <div className="bt-rst-tip" role="status" style={x(cur) > w / 2 ? { right: Math.min(w - x(cur) + 10, w - TIP) } : { left: Math.min(x(cur) + 10, w - TIP) }}>
            <span>{st.timeText(times[cur])}</span>
            {series.map((s, k) => (
              <span key={s.id}>
                <i aria-hidden data-slot={s.slot} />
                <b>{vals[k][cur] === null ? "–" : t.fmt(vals[k][cur]!)}</b> {s.name}
              </span>
            ))}
          </div>
        )}
      </div>
    </figure>
  );
}

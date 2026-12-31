import { createContext, useContext, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { BarChart3, ExternalLink } from "lucide-react";
import { colorSlot, labelsAt, pct, ticks, timeText } from "@/lib/claudeStats";
import { sentence } from "@/lib/claudeStudio";
import type { Connection } from "@/lib/connection";
import { openExternal } from "@/lib/links";
import * as sp from "@/lib/providerSpend";
import { cn } from "@/lib/utils";
import { FloatingDialog } from "./settings/FloatingDialog";
import { SettingsBtn, SettingsHint } from "./settings/SettingsUI";

// O painel de uso de um provedor que publica isso numa API (claude_studio_spend.go): abre com um
// clique no nome dele. SpendHost guarda qual está aberto (o nome clicado pode sair da tela antes);
// SpendName é o nome. Mesmo desenho das Estatísticas (ClaudeStudioStats.tsx). Só consulta aberto.

const EVERY = 60_000; // o Studio guarda cada leitura por um minuto

type Provider = { id: string; name: string; panel?: boolean };
const Ctx = createContext<{ has: (id: string) => boolean; open: (id: string) => void }>({ has: () => false, open: () => undefined });

export function SpendHost({ conn, providers, children }: { conn: Connection; providers: Provider[]; children: ReactNode }) {
  const [id, setId] = useState("");
  const from = useRef<HTMLElement | null>(null);
  const known = providers.filter((p) => p.panel).map((p) => p.id).join();
  const ctx = useMemo(() => {
    const ids = known.split(",");
    return {
      has: (x: string) => !!x && ids.includes(x),
      open: (x: string) => {
        from.current = document.activeElement as HTMLElement | null;
        setId(x);
      },
    };
  }, [known]);
  const p = providers.find((x) => x.id === id);
  return (
    <Ctx.Provider value={ctx}>
      {children}
      {p &&
        createPortal(
          // acima do card Contas de IA (z 1000); o clique e o Esc daqui não fecham o que está atrás
          <div className="relative z-[1001]" onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => e.key === "Escape" && e.stopPropagation()}>
            <SpendDialog
              conn={conn}
              p={p}
              slot={colorSlot(p.id, providers)}
              onClose={() => {
                setId("");
                from.current?.focus();
              }}
            />
          </div>,
          document.body,
        )}
    </Ctx.Provider>
  );
}

/** O nome de um provedor: um botão quando ele tem painel de uso, só o texto quando não tem. */
export function SpendName({ id, icon, children }: { id: string; icon?: boolean; children: ReactNode }) {
  const { has, open } = useContext(Ctx);
  if (!has(id)) return <>{children}</>;
  return (
    <button type="button" className="bt-spend-name" title="Ver o uso e o gasto neste provedor" onClick={() => open(id)}>
      {children}
      {icon && <BarChart3 size={12} aria-hidden />}
    </button>
  );
}

function SpendDialog({ conn, p, slot, onClose }: { conn: Connection; p: Provider; slot: number; onClose: () => void }) {
  const [days, setDays] = useState(7);
  const [metric, setMetric] = useState<sp.SpendMetric>("usd");
  const [view, setView] = useState<sp.SpendView | null>(null);
  const [asked, setAsked] = useState(0); // o período de view: outro na tela = ainda lendo
  const [err, setErr] = useState("");
  const body = useRef<HTMLDivElement>(null);
  // a resposta de uma leitura começada antes de trocar a chave não desfaz a troca na tela
  const turn = useRef(0);

  useEffect(() => body.current?.focus(), []);
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (!document.hidden) {
        const mine = turn.current;
        try {
          const v = await conn.api<sp.SpendView>(sp.spendPath(p.id, days));
          if (alive && mine === turn.current) {
            setView(v);
            setAsked(days);
            setErr("");
          }
        } catch (e) {
          if (alive) setErr(sentence((e as Error).message));
        }
      }
      if (alive) timer = setTimeout(() => void read(), EVERY);
    };
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [conn, p.id, days]);

  const saveKey = async (key: string) => {
    turn.current++;
    const v = await conn.api<sp.SpendView>(sp.spendKeyPath(days), { id: p.id, key });
    turn.current++;
    setView(v);
    setAsked(days);
    setErr("");
  };
  const site = (url: string, label: string) => (
    <SettingsBtn title={`${url} (abre no navegador)`} onClick={() => void openExternal(conn, url).catch((e: Error) => setErr(sentence(e.message)))}>
      <span className="flex items-center gap-1">
        <ExternalLink size={12} aria-hidden /> {label}
      </span>
    </SettingsBtn>
  );

  const measured = view?.measured ?? false;
  const m = measured && metric === "usd" ? "tokens" : metric;
  const data = view?.data;
  return (
    <FloatingDialog title={`${p.name}: uso e gasto`} icon={<BarChart3 size={15} className="shrink-0 text-accent-text" />} className="bt-spend-dialog" onClose={onClose}>
      <div ref={body} tabIndex={-1} className="bt-rst bt-rst-page bt-spend" data-testid="spend">
        {err && (
          <SettingsHint className="text-status-err">
            <span role="alert">{err}</span>
          </SettingsHint>
        )}
        {!view && !err && <SettingsHint>Lendo o uso…</SettingsHint>}
        {view && (
          <>
            <div className="bt-rst-bar">
              <Seg label="O que mostrar" value={m} list={sp.METRICS.filter((x) => !measured || x.id !== "usd")} onPick={setMetric} />
              <Seg label="Período" value={days} list={sp.spendPeriods(measured).map((x) => ({ id: x.days, label: x.label }))} onPick={setDays} />
              <span className="ml-auto">{site(view.site, "Abrir no site")}</span>
            </div>
            {view.error && (
              <p className="bt-rst-warn" role="alert">
                {view.error}{data && " Enquanto isso, veja o que foi medido aqui."}
              </p>
            )}
            <div className={cn("bt-rst-list", asked !== days && "bt-rst-list--old")} aria-busy={asked !== days}>
              <section className="bt-settings-panel bt-rst-card" aria-label="Total do período">
                <header>
                  <h3>{sp.METRICS.find((x) => x.id === m)!.label}</h3>
                  {measured && <span className="bt-spend-here">Medido aqui</span>}
                  {view.balance && (
                    <span>
                      Saldo <b>{view.balance}</b>
                    </span>
                  )}
                </header>
                {data ? (
                  <>
                    <p className="bt-spend-total" title={sp.metricFull(m, data.total[m])}>
                      {sp.metricText(m, data.total[m])} <span className="bt-rst-note">{sp.restOfTotal(data.total, m, measured)}</span>
                    </p>
                    {data.days.length > 1 ? <DayChart days={data.days} m={m} slot={slot} /> : <p className="bt-rst-rest">O gráfico por dia aparece em 7 ou 30 dias{measured && asked > 1 ? ", a partir do segundo dia de medidas" : ""}.</p>}
                  </>
                ) : (
                  <p className="bt-rst-rest">Nada medido ainda. O Beth Studio Router mede os pedidos que passam por ele; com ele desligado, não há números aqui.</p>
                )}
                <p className="bt-rst-rest">
                  {measured
                    ? "Só o que passou pelo Beth Studio Router neste PC, nos dias do seu horário. O gasto em dinheiro só o provedor sabe."
                    : `Números do ${p.name}: a conta inteira, em qualquer computador. ${sp.utcNote()}`}
                </p>
              </section>
              {data && (
                <div className="bt-spend-cols">
                  <List title="Por modelo" rows={sp.topRows(data.models, m)} m={m} slot={slot} />
                  {!measured && <List title="Por chave" rows={sp.topRows(data.keys, m)} m={m} slot={slot} unnamed="Chave sem nome" />}
                </div>
              )}
              <KeyCard key={String(view.has_key)} view={view} name={p.name} onSave={saveKey} create={site(view.keys_url, "Criar a chave no site")} />
            </div>
          </>
        )}
      </div>
    </FloatingDialog>
  );
}

function Seg<T extends string | number>({ label, value, list, onPick }: { label: string; value: T; list: { id: T; label: string }[]; onPick: (v: T) => void }) {
  return (
    <span className="bt-term-grid-seg" role="group" aria-label={label}>
      {list.map((x) => (
        <button key={x.id} type="button" aria-pressed={value === x.id} className={cn("bt-term-grid-seg__btn", value === x.id && "bt-term-grid-seg__btn--on")} onClick={() => onPick(x.id)}>
          {x.label}
        </button>
      ))}
    </span>
  );
}

const SHORT = 6;

function List({ title, rows, m, slot, unnamed = "" }: { title: string; rows: sp.SpendRow[]; m: sp.SpendMetric; slot: number; unnamed?: string }) {
  const [all, setAll] = useState(false);
  const max = rows[0]?.[m] ?? 0;
  return (
    <section className="bt-settings-panel bt-rst-card" aria-label={title}>
      <header>
        <h3>{title}</h3>
      </header>
      {rows.length === 0 && <p className="bt-rst-rest">Nenhum pedido neste período.</p>}
      <ul className="bt-spend-list">
        {(all ? rows : rows.slice(0, SHORT)).map((r, i) => (
          <li key={i} data-slot={slot} title={sp.metricFull(m, r[m])}>
            <span>
              <span>{r.name || unnamed}</span>
              <b>{sp.metricText(m, r[m])}</b>
            </span>
            <span className="bt-rst-track" aria-hidden>
              {r[m] > 0 && <i style={{ width: `${pct(r[m], max)}%` }} />}
            </span>
          </li>
        ))}
      </ul>
      {rows.length > SHORT && (
        <button type="button" className="bt-rst-more" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Mostrar menos" : `Mostrar todos (${rows.length})`}
        </button>
      )}
    </section>
  );
}

function KeyCard({ view, name, onSave, create }: { view: sp.SpendView; name: string; onSave: (key: string) => Promise<void>; create: ReactNode }) {
  const [open, setOpen] = useState(!view.has_key);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [err, setErr] = useState("");
  const id = useId();
  const save = (k: string) => {
    setBusy(true);
    setErr("");
    onSave(k)
      .then(() => {
        setKey("");
        setOpen(!k);
        setRemoving(false);
      })
      .catch((e: Error) => setErr(sentence(e.message)))
      .finally(() => setBusy(false));
  };
  return (
    <section className="bt-settings-panel bt-rst-card" aria-labelledby={id}>
      <header>
        <h3 id={id}>{view.has_key ? "Chave de gerenciamento guardada" : `Ver o gasto real da conta no ${name}`}</h3>
      </header>
      {view.warn && <p className="bt-rst-warn">{view.warn}</p>}
      {open && (
        <form
          className="bt-spend-key"
          onSubmit={(e) => {
            e.preventDefault();
            if (key.trim() && !busy) save(sp.keyIn(key, view.key_start));
          }}
        >
          <p>
            Opcional. No site, em <b>{view.key_where}</b>, crie uma chave só de leitura (<b>read</b>) e cole aqui; pode colar o texto inteiro que o site copia. Ela começa com <b>{view.key_start}</b> e não é a chave dos modelos.
          </p>
          <div>
            <input className="bt-field" type="password" autoComplete="off" spellCheck={false} aria-label="Chave de gerenciamento" placeholder={`${view.key_start}…`} value={key} onChange={(e) => setKey(e.target.value)}
              onPaste={(e) => {
                // antes de o campo juntar as linhas: colado inteiro, o texto do site vira só a chave
                const text = e.clipboardData.getData("text");
                const k = sp.keyIn(text, view.key_start);
                if (k === text.trim()) return;
                e.preventDefault();
                setKey(k);
              }}
            />
            <button type="submit" className="bt-settings-btn bt-settings-btn--accent" disabled={busy || !key.trim()}>
              {busy ? "Testando…" : "Testar e guardar"}
            </button>
            {create}
            {view.has_key && <SettingsBtn onClick={() => (setOpen(false), setErr(""), setKey(""))}>Cancelar</SettingsBtn>}
          </div>
        </form>
      )}
      {!open && (
        <div className="bt-spend-key">
          <div>
            {removing ? (
              <>
                <SettingsBtn tone="danger" disabled={busy} onClick={() => save("")}>
                  Remover mesmo
                </SettingsBtn>
                <SettingsBtn onClick={() => setRemoving(false)}>Não</SettingsBtn>
              </>
            ) : (
              <>
                <SettingsBtn onClick={() => setOpen(true)}>Trocar a chave</SettingsBtn>
                <SettingsBtn onClick={() => setRemoving(true)}>Remover a chave</SettingsBtn>
              </>
            )}
          </div>
        </div>
      )}
      {err && (
        <p className="text-status-err" role="alert">
          {err}
        </p>
      )}
      <p className="bt-rst-rest">Fica no cofre do Studio neste PC, não volta para esta tela e só é enviada ao {name}. O Studio só consulta: nada muda na conta.</p>
    </section>
  );
}

const H = 170;
const PAD = { l: 66, r: 8, t: 8, b: 20 };
const TIP = 150;

/** Uma barra por dia. O ponteiro ou as setas mostram o valor. */
function DayChart({ days, m, slot }: { days: sp.SpendRow[]; m: sp.SpendMetric; slot: number }) {
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(600);
  const [at, setAt] = useState<number | null>(null);
  const [table, setTable] = useState(false);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const seen = () => setW(Math.max(200, el.clientWidth));
    seen();
    const ro = new ResizeObserver(seen);
    ro.observe(el);
    return () => ro.disconnect();
  }, [table]);
  const label = sp.METRICS.find((x) => x.id === m)!.label;
  const toggle = (
    <button type="button" className="bt-rst-link bt-spend-toggle" aria-pressed={table} onClick={() => setTable(!table)}>
      {table ? "Ver em gráfico" : "Ver em tabela"}
    </button>
  );
  if (table)
    return (
      <>
        {toggle}
        <table className="bt-rst-mini">
          <thead>
            <tr>
              <th scope="col">Dia</th>
              <th scope="col">{label}</th>
            </tr>
          </thead>
          <tbody>
            {days.map((d) => (
              <tr key={d.name}>
                <th scope="row">{timeText(d.name)}</th>
                <td title={sp.metricFull(m, d[m])}>{sp.metricText(m, d[m])}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </>
    );
  const scale = ticks(Math.max(0, ...days.map((d) => d[m])));
  const top = scale[scale.length - 1];
  const each = (w - PAD.l - PAD.r) / days.length;
  const bar = Math.min(48, Math.max(2, each - 2));
  const mid = (i: number) => PAD.l + each * (i + 0.5);
  const y = (v: number) => H - PAD.b - ((H - PAD.t - PAD.b) * v) / top;
  const inside = (i: number) => Math.max(0, Math.min(days.length - 1, i));
  const cur = at === null ? null : inside(at);
  return (
    <>
      {toggle}
      <div
        ref={box}
        className="bt-rst-plot"
        data-slot={slot}
        tabIndex={0}
        role="group"
        aria-label={`${label} por dia: use as setas para ver os valores`}
        onPointerMove={(e) => setAt(inside(Math.floor((e.clientX - e.currentTarget.getBoundingClientRect().left - PAD.l) / each)))}
        onPointerLeave={() => setAt(null)}
        onFocus={() => setAt((a) => a ?? days.length - 1)}
        onBlur={() => setAt(null)}
        onKeyDown={(e) => {
          if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
          e.preventDefault();
          setAt((a) => inside((a ?? days.length) + (e.key === "ArrowLeft" ? -1 : 1)));
        }}
      >
        <svg width={w} height={H} aria-hidden>
          {scale.map((v) => (
            <g key={v}>
              <line x1={PAD.l} x2={w - PAD.r} y1={y(v)} y2={y(v)} className={v ? "bt-rst-grid" : "bt-rst-base"} />
              {(m === "usd" || v % 1 === 0) && (
                <text x={PAD.l - 6} y={y(v) + 4} textAnchor="end">
                  {sp.tickText(m, v)}
                </text>
              )}
            </g>
          ))}
          {labelsAt(days.length, w > 420 ? 7 : 4).map((i) => (
            <text key={i} x={mid(i)} y={H - 5} textAnchor="middle">
              {timeText(days[i].name)}
            </text>
          ))}
          {days.map((d, i) => {
            // um dia com pouco uso não some do gráfico
            const h = d[m] > 0 ? Math.max(1.5, y(0) - y(d[m])) : 0;
            return h > 0 && <rect key={d.name} x={mid(i) - bar / 2} y={y(0) - h} width={bar} height={h} rx={Math.min(2, h / 2)} className={cn("bt-spend-bar", cur !== null && cur !== i && "bt-spend-bar--off")} />;
          })}
        </svg>
        {cur !== null && (
          <div className="bt-rst-tip" role="status" style={mid(cur) > w / 2 ? { right: Math.min(w - mid(cur) + bar / 2 + 6, w - TIP) } : { left: Math.min(mid(cur) + bar / 2 + 6, w - TIP) }}>
            <span>{timeText(days[cur].name)}</span>
            <b>{sp.metricFull(m, days[cur][m])}</b>
          </div>
        )}
      </div>
    </>
  );
}

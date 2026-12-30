import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { canOpen, groupCounts, groupsError, resumeLabel, stateHelp, stateText, type escStack, type GroupAction, type GroupRequest } from "@/lib/agentGroups";
import * as am from "@/lib/agentMap";
import { isFrameless, isMacTitlebar, startDrag, useWindowState, winCommand } from "@/lib/windowFrame";
import { cn } from "@/lib/utils";
import { LostAgents } from "./LostAgents";
import { TopResizeEdges, WindowControls } from "./WindowControls";
import "@/agentMap.css";

type Sel = { type: "node"; id: string } | { type: "link"; id: string } | null;
type Act = (where: string, action: GroupAction, body: GroupRequest) => Promise<boolean>;

const POLL = 3000;
const POLL_COUNTING = 1000;
const NARROW = 760;
const SIDE = 380;

function State({ s, text }: { s: am.MapAgent["state"]; text?: string }) {
  return (
    <span className={cn("am-st", `am-st--${am.nodeLook(s)}`)} title={stateHelp(s)}>
      <i />
      {text ?? stateText(s).replace(/^./, (c) => c.toUpperCase())}
    </span>
  );
}

type ChatOrTerm = "chat" | "terminal";

const ACTION_TIP: Record<ChatOrTerm, string> = { chat: "Ver a conversa dele em formato de chat", terminal: "Ir para o terminal dele" };

/** Os botões do agente escolhido (cartão, painel e lista); o primeiro é o principal. */
function Actions({ a, list, busy, onGo, onResume }: { a: am.MapAgent; list: am.CardAction[]; busy: boolean; onGo: (pane: number, view: ChatOrTerm) => void; onResume: (a: am.MapAgent) => void }) {
  return (
    <>
      {list.map((x, i) =>
        x === "resume" ? (
          <button key={x} type="button" className="am-btn am-btn--acc" disabled={busy || !canOpen(a)} onClick={() => onResume(a)}>
            {resumeLabel(a)}
          </button>
        ) : (
          <button key={x} type="button" className={cn("am-btn", !i && "am-btn--acc")} title={ACTION_TIP[x]} onClick={() => onGo(a.pane, x)}>
            {x === "chat" ? "Abrir conversa" : "Terminal"}
          </button>
        ),
      )}
    </>
  );
}

function Head({ a, env, cut }: { a: am.MapAgent; env: string; cut?: boolean }) {
  return (
    <span className="am-hd">
      <span className="am-tool" aria-hidden>
        CC
      </span>
      <span>
        <span className={cn("am-nm", cut && "am-two")} title={a.name}>
          {a.name}
        </span>
        <span className={cn("am-env", cut && "am-cut")}>{env}</span>
      </span>
    </span>
  );
}

const number = (n: number) => n.toLocaleString("pt-BR");

/** O painel de um agente: situação, números, últimas ações e com quem ele fala. */
function AgentSide({
  a,
  data,
  nameOf,
  leads,
  busy,
  error,
  actions,
  onGo,
  onResume,
  onPick,
  onKill,
  onClose,
}: {
  a: am.MapAgent;
  data: am.AgentMapData;
  nameOf: (id: string) => string;
  /** quantos ele coordena */
  leads: number;
  busy: boolean;
  error: string;
  actions: am.CardAction[];
  onGo: (pane: number, view: ChatOrTerm) => void;
  onResume: (a: am.MapAgent) => void;
  onPick: (s: Sel) => void;
  onKill: (pane: number) => void;
  onClose: () => void;
}) {
  const { use } = a;
  const joining = use.state === "entrando"; // aberto pela ponte ou aqui, ainda sem conversa registrada
  const links = data.links.filter((l) => l.a === a.id || l.b === a.id);
  const role = [a.coordinator && `Coordenado por ${nameOf(a.coordinator)}`, leads && `Coordena ${leads}`].filter(Boolean).join(". ") || "Sem coordenador";
  const none = use.state === "ok" ? "contando…" : "sem dados";
  const whole = use.all ? "" : use.state !== "ok" ? "sem dados" : use.progress ? `contando… ${use.progress}%` : "contando…";
  const row = (label: string, pick: (u: am.MapUsage) => number, fmt: (n: number) => string) => (
    <tr>
      <td>{label}</td>
      <td title={use.today && number(pick(use.today))}>{use.today ? fmt(pick(use.today)) : none}</td>
      <td title={use.all && number(pick(use.all))}>{use.all ? fmt(pick(use.all)) : whole}</td>
    </tr>
  );
  return (
    <>
      <div className="am-shd">
        <span className="am-tool" aria-hidden>
          CC
        </span>
        <div className="min-w-0">
          <h2>{a.name}</h2>
          <p>
            {am.toolPlace(a)}. {role}
          </p>
        </div>
        <CloseSide onClose={onClose} />
      </div>
      <div className="am-sbody">
        <div>
          <State s={a.state} />
          {a.pane >= 0 && (
            <div className="am-sacts">
              <Actions a={a} list={actions} busy={busy} onGo={onGo} onResume={onResume} />
            </div>
          )}
          <div className="break-words">{am.doingText(a)}</div>
          {use.title && <div className="am-hint">Assunto: {use.title}</div>}
          {a.state === "esperando" && <div className="am-callout">Responda no terminal dele.</div>}
        </div>
        {!joining && (
        <>
        <div>
          <table>
            <thead>
              <tr>
                <th aria-label="Medida" />
                <th>Hoje</th>
                <th>Conversa inteira</th>
              </tr>
            </thead>
            <tbody>
              {row("Requisições", (u) => u.requests, number)}
              {row("Tokens", am.newTokens, am.compact)}
              {row("Relidos do cache", (u) => u.cache_read, am.compact)}
            </tbody>
          </table>
          {am.noDataReason(use) && <p className="am-hint mt-1.5">{am.noDataReason(use)}</p>}
          {!!use.missing && use.state === "ok" && (
            <p className="am-hint mt-1.5">
              {use.missing === 1 ? "1 conversa anterior deste agente não foi achada; o uso dela não entra." : `${use.missing} conversas anteriores deste agente não foram achadas; o uso delas não entra.`}
            </p>
          )}
          {use.cut && <p className="am-hint mt-1.5">Há subagentes demais: nem todos entram na conta.</p>}
          <details className="am-more mt-1.5">
            <summary>O que entra na conta</summary>
            <Counted />
          </details>
        </div>
        <div>
          <h3>Últimas ações</h3>
          {use.acts?.length ? (
            <ul className="am-log">
              {[...use.acts]
                .reverse()
                .slice(0, 8)
                .map((x, i) => (
                  <li key={`${x.at}${i}`}>
                    <time>{am.whenText(x.at * 1000, data.now * 1000)}</time>
                    <span>{x.text}</span>
                  </li>
                ))}
            </ul>
          ) : (
            <p className="am-hint">{use.state === "ok" ? "Nenhuma ação registrada no fim da conversa." : "Sem dados."}</p>
          )}
        </div>
        <div>
          <h3>Mensagens com outros agentes do grupo</h3>
          {links.length ? <LinkRows links={links} nameOf={nameOf} onPick={onPick} /> : <p className="am-hint">Nenhuma mensagem nos últimos 7 dias.</p>}
        </div>
        </>
        )}
        {joining && <p className="am-hint">{stateHelp(a.state)} Os números e as mensagens aparecem depois disso.</p>}
        <details className="am-more">
          <summary>Mais informações</summary>
          <p className="am-hint">
            Pasta: {a.cwd || "ainda não se sabe"}
            {a.distro && (
              <>
                <br />
                Linux: {a.distro}
              </>
            )}
            {a.pane >= 0 && (
              <>
                <br />
                Terminal #{a.pane}
              </>
            )}
            {!!use.subagents && (
              <>
                <br />
                Registros de subagentes: {use.subagents}
              </>
            )}
          </p>
        </details>
        {error && (
          <div role="alert" className="am-callout am-callout--err">
            {error}
          </div>
        )}
      </div>
      {a.pane >= 0 ? (
        a.state !== "entrando" && (
          <div className="am-sfoot">
            <button type="button" className="am-btn am-btn--danger ml-auto" onClick={() => onKill(a.pane)}>
              Fechar
            </button>
          </div>
        )
      ) : (
        <div className="am-sfoot">
          {joining ? <span className="am-hint">O terminal dele ainda está abrindo.</span> : <Actions a={a} list={actions} busy={busy} onGo={onGo} onResume={onResume} />}
        </div>
      )}
    </>
  );
}

const Counted = () => (
  <p className="am-hint">
    “Hoje” conta desde a meia-noite. Requisição é cada resposta que o modelo deu. Tokens somam o que o agente leu de novo e o que escreveu; “relidos do cache” é o que ele já tinha lido e o modelo consultou outra vez, e fica
    fora do total. Entram a conversa de agora, as anteriores do mesmo agente (até 8, por exemplo antes de um /clear) e os subagentes dele. Não entram respostas com erro nem conversas já apagadas. Tudo é lido da conversa gravada neste
    PC; nada sai para a internet.
  </p>
);

const CloseSide = ({ onClose }: { onClose: () => void }) => (
  <button type="button" className="am-x" title="Fechar os detalhes" aria-label="Fechar os detalhes" onClick={onClose}>
    <X size={16} />
  </button>
);

function LinkRows({ links, nameOf, onPick }: { links: am.MapLink[]; nameOf: (id: string) => string; onPick: (s: Sel) => void }) {
  return (
    <>
      {links.map((l) => (
        <button key={am.linkKey(l)} type="button" className="am-link" data-link={am.linkKey(l)} onClick={() => onPick({ type: "link", id: am.linkKey(l) })}>
          <span>
            {nameOf(l.a)} e {nameOf(l.b)}
          </span>
          <span>
            {l.count}
            {l.open > 0 && (
              <>
                , <b>{am.openText(l.open)}</b>
              </>
            )}
          </span>
        </button>
      ))}
    </>
  );
}

/** As mensagens da ponte entre dois agentes; o texto só é pedido aqui. */
function TalkSide({ conn, data, link, nameOf, onClose }: { conn: Connection; data: am.AgentMapData; link: am.MapLink; nameOf: (id: string) => string; onClose: () => void }) {
  const [talk, setTalk] = useState<{ messages: am.MapMessage[]; total: number } | null>(null);
  const [err, setErr] = useState("");
  const { a, b, count, open } = link;
  useEffect(() => {
    let live = true;
    am.fetchTalk(conn, data.id, a, b)
      .then((t) => {
        if (!live) return;
        setTalk(t);
        setErr("");
      })
      .catch((e: unknown) => live && setErr(groupsError(e)));
    return () => {
      live = false;
    };
  }, [conn, data.id, a, b, count, open]);
  return (
    <>
      <div className="am-shd">
        <div className="min-w-0">
          <h2>
            {nameOf(a)} e {nameOf(b)}
          </h2>
          <p>
            {count === 1 ? "1 mensagem" : `${count} mensagens`} em 7 dias{open ? `, ${am.openText(open)}` : ""}
          </p>
        </div>
        <CloseSide onClose={onClose} />
      </div>
      <div className="am-sbody">
        {err && (
          <div role="alert" className="am-callout am-callout--err">
            {err}
          </div>
        )}
        {!talk && !err && <p className="am-hint">Lendo as mensagens…</p>}
        {talk?.messages.map((x) => (
          <article key={x.id} className={cn("am-msg", x.open && "am-msg--open")}>
            <header>
              <span>
                {nameOf(x.from)} para {nameOf(x.to)}
              </span>
              <time>{am.whenText(x.at, data.now * 1000)}</time>
            </header>
            <p>{x.text ? `${x.text}${x.cut ? "… (cortada; inteira em “Mensagens da ponte”)" : ""}` : x.secret ? "(texto não guardado: parecia ter senha)" : "(texto não guardado)"}</p>
            <em>{am.messageState(x)}</em>
          </article>
        ))}
        {talk && (
          <p className="am-hint">
            Mostrando {talk.messages.length} de {talk.total}, das mais novas para as mais antigas. “Sem resposta” é uma pergunta depois da qual o outro não mandou mais nada.
          </p>
        )}
      </div>
    </>
  );
}

function Legend({ tree }: { tree: boolean }) {
  return (
    <details className="am-legend">
      <summary>Legenda</summary>
      <div>
        {tree && (
          <span>
            <svg width="34" height="8" aria-hidden>
              <path className="am-tree" d="M0 4H34" />
            </svg>
            Coordena
          </span>
        )}
        <span>
          <svg width="34" height="10" aria-hidden>
            <path className="am-wire" strokeWidth="2" d="M0 5H34" />
          </svg>
          Poucas mensagens
        </span>
        <span>
          <svg width="34" height="10" aria-hidden>
            <path className="am-wire" strokeWidth="7" d="M0 5H34" />
          </svg>
          Muitas mensagens
        </span>
        <span>
          <svg width="34" height="10" aria-hidden>
            <path className="am-wire am-wire--open" strokeWidth="3" d="M0 5H34" />
          </svg>
          Há pergunta sem resposta
        </span>
        <span>Arraste um agente, ou selecione e use as setas. A roda do mouse aproxima e afasta.</span>
      </div>
    </details>
  );
}

/**
 * O mapa em tela cheia de um grupo (agent_map.go). Só pergunta ao Studio enquanto está aberto e à
 * vista; em tela estreita, vira uma lista.
 */
export function AgentMap({
  conn,
  group,
  busy,
  error,
  act,
  esc,
  onBack,
  onClose,
  onGoToPane,
  hasChat,
  onKill,
  renderAdd,
}: {
  conn: Connection;
  group: { id: string; name: string };
  busy: boolean;
  /** o erro da última ação */
  error: { where: string; text: string } | null;
  act: Act;
  esc: ReturnType<typeof escStack>;
  onBack: () => void;
  onClose: () => void;
  /** view = em que visão mostrar o terminal */
  onGoToPane: (pane: number, view?: ChatOrTerm) => void;
  /** o terminal tem a visão Chat */
  hasChat: (pane: number) => boolean;
  onKill: (pane: number) => void;
  /** o seletor de "Adicionar agentes" (AgentGroups.tsx); added = entraram no grupo */
  renderAdd: (cancel: () => void, added: () => void) => React.ReactNode;
}) {
  const win = useWindowState();
  const [data, setData] = useState<am.AgentMapData | null>(null);
  const [err, setErr] = useState("");
  const [sel, setSel] = useState<Sel>(null);
  const [showTree, setShowTree] = useState(true);
  const [saved, setSaved] = useState(() => am.savedPositions(localStorage, group.id));
  const [drag, setDrag] = useState<{ id: string; at: am.Pt } | null>(null);
  const [view, setView] = useState<am.View>({ x: 0, y: 0, k: 1 });
  const [panning, setPanning] = useState(false);
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [narrow, setNarrow] = useState(() => window.innerWidth < NARROW);
  const userMoved = useRef(false);
  const body = useRef<HTMLDivElement>(null);
  const viewEl = useRef<HTMLDivElement>(null);
  const moved = useRef(false);

  const picked = sel?.type === "node" ? sel.id : "";
  const pickedRef = useRef(picked);
  pickedRef.current = picked;
  const seq = useRef(0);
  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const d = await am.fetchMap(conn, group.id, pickedRef.current);
      if (n !== seq.current) return;
      setData(d);
      setErr("");
    } catch (e) {
      if (n === seq.current) setErr(groupsError(e));
    }
  }, [conn, group.id]);
  useEffect(() => void load(), [load, picked]);
  const every = data && am.counting(data, picked) ? POLL_COUNTING : POLL;
  useEffect(() => {
    const t = window.setInterval(() => !document.hidden && void load(), every);
    return () => window.clearInterval(t);
  }, [load, every]);

  const agents = useMemo(() => data?.agents ?? [], [data]);
  const byId = useMemo(() => new Map(agents.map((a) => [a.id, a])), [agents]);
  const nameOf = useCallback((id: string) => byId.get(id)?.name ?? "agente", [byId]);
  const up = useMemo(() => am.parents(agents), [agents]);
  const kids = (id: string) => [...up.values()].filter((p) => p === id).length;

  // O desenho só é refeito quando muda quem está no grupo, quem coordena, as linhas ou uma posição.
  const shape = JSON.stringify(agents.map((a) => [a.id, a.coordinator ?? ""]));
  const linksShape = JSON.stringify((data?.links ?? []).map((l) => [l.a, l.b]));
  const who = useMemo(() => (JSON.parse(shape) as [string, string][]).map(([id, coordinator]) => ({ id, coordinator })), [shape]);
  const pairs = useMemo(() => (JSON.parse(linksShape) as [string, string][]).map(([a, b]) => ({ a, b })), [linksShape]);
  const base = useMemo(() => am.placeAll(who, saved), [who, saved]);
  const pos = useMemo(() => (drag && base[drag.id] ? { ...base, [drag.id]: drag.at } : base), [base, drag]);
  const quick = !!drag && (who.length > 12 || pairs.length > 16);
  const geo = useMemo(() => am.route(who, pos, pairs, quick), [who, pos, pairs, quick]);
  const coords = useMemo(() => (showTree ? [...new Set(geo.tree.map((t) => t.from))].map((id) => ({ x: pos[id].x + am.NODE_W / 2 - 62, y: pos[id].y + am.NODE_H + 32, w: 56, h: 16 })) : []), [geo, pos, showTree]);
  const wires = useMemo(() => {
    const by = new Map((data?.links ?? []).map((l) => [am.linkKey(l), l]));
    return geo.links.flatMap(({ link, pts }) => {
      const l = by.get(am.linkKey(link));
      return l ? [{ link: l, pts, d: am.pathD(pts) }] : [];
    });
  }, [geo, data?.links]);
  const far = am.labelScale(view.k);
  const wireSizes = wires.map((w) => `${am.linkKey(w.link)}:${w.link.count}:${w.link.open}`).join();
  // eslint-disable-next-line react-hooks/exhaustive-deps -- wireSizes resume o que importa de wires
  const labels = useMemo(() => am.placeLabels(pos, wires, far > 1 ? [] : coords, far), [geo, pos, coords, wireSizes, far]);

  // tamanho da vista, sem o painel que fica por cima em tela média
  useLayoutEffect(() => {
    const el = body.current;
    if (!el) return;
    const measure = () => {
      setNarrow(window.innerWidth < NARROW);
      const r = viewEl.current?.getBoundingClientRect();
      if (r) setSize({ w: r.width, h: r.height });
    };
    measure();
    const o = new ResizeObserver(measure);
    o.observe(el);
    if (viewEl.current) o.observe(viewEl.current);
    return () => o.disconnect();
  }, [narrow, data === null, agents.length > 0]);

  const fit = useCallback(() => {
    if (!size.w) return;
    const over = sel && window.innerWidth < 1200 ? SIDE : 0;
    const w = size.w - over;
    const h = size.h - 60;
    let v = am.fitView(pos, geo, w, h);
    const ids = sel ? (sel.type === "node" ? [sel.id] : sel.id.split("|")).filter((id) => pos[id]) : [];
    if (over && v.k < 0.75 && ids.length) {
      // painel por cima: em vez de encolher tudo, centraliza o que foi escolhido
      const cx = ids.reduce((t, id) => t + pos[id].x + am.NODE_W / 2, 0) / ids.length;
      const cy = ids.reduce((t, id) => t + pos[id].y + am.NODE_H / 2, 0) / ids.length;
      v = { k: 0.75, x: w / 2 - cx * 0.75, y: h / 2 - cy * 0.75 };
    }
    setView(v);
  }, [geo, pos, sel, size]);
  useLayoutEffect(() => {
    if (!userMoved.current && !drag) fit();
  }, [fit, drag]);

  const zoom = (f: number, cx = size.w / 2, cy = size.h / 2) => {
    userMoved.current = true;
    setView((v) => am.zoomAt(v, f, cx, cy));
  };
  const keep = (id: string, at: am.Pt) => {
    const next = { ...base, [id]: at };
    setSaved(next);
    am.savePositions(localStorage, group.id, next);
  };
  const arrange = () => {
    userMoved.current = false;
    setSaved(undefined);
    am.savePositions(localStorage, group.id, undefined);
  };

  // a roda precisa de preventDefault, que o React não permite no onWheel
  useEffect(() => {
    const el = viewEl.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if ((e.target as HTMLElement).closest(".am-legend")) return;
      e.preventDefault();
      const r = el.getBoundingClientRect();
      userMoved.current = true;
      setView((v) => am.zoomAt(v, e.deltaY < 0 ? 1.1 : 1 / 1.1, e.clientX - r.left, e.clientY - r.top));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [narrow, data === null, agents.length > 0]);

  const stopDrag = useRef<(() => void) | null>(null);
  useEffect(() => () => stopDrag.current?.(), []);
  const onPointerDown = (e: React.PointerEvent) => {
    if (e.button || (e.target as Element).closest(".am-ctrl, .am-legend, .am-lbl, .am-hit, .am-acts")) return;
    const id = (e.target as Element).closest<HTMLElement>(".am-node")?.dataset.node;
    const from = id ? pos[id] : view;
    const { clientX, clientY } = e;
    const k = view.k;
    let at: am.Pt = from;
    moved.current = false;
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - clientX;
      const dy = ev.clientY - clientY;
      if (!moved.current && Math.hypot(dx, dy) < 5) return;
      moved.current = true;
      if (id) {
        at = { x: from.x + dx / k, y: from.y + dy / k };
        setDrag({ id, at });
      } else {
        userMoved.current = true;
        setPanning(true);
        setView((v) => ({ ...v, x: from.x + dx, y: from.y + dy }));
      }
    };
    const end = (ev?: Event) => {
      stopDrag.current?.();
      setDrag(null);
      setPanning(false);
      if (id && moved.current && ev?.type === "pointerup") {
        userMoved.current = true;
        keep(id, am.settle(pos, id, at));
      }
      window.setTimeout(() => (moved.current = false)); // o clique que vem depois de arrastar não seleciona
    };
    stopDrag.current = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      stopDrag.current = null;
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.ctrlKey || e.altKey || e.metaKey || (e.target as Element).closest(".am-legend")) return;
    const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key];
    if (step) {
      e.preventDefault();
      const id = (e.target as Element).closest<HTMLElement>(".am-node")?.dataset.node;
      userMoved.current = true;
      if (!id) setView((v) => ({ ...v, x: v.x - step[0] * 60, y: v.y - step[1] * 60 }));
      else {
        const at = { x: pos[id].x + step[0] * 20, y: pos[id].y + step[1] * 20 };
        if (am.isFree(pos, id, at)) keep(id, at);
      }
    } else if (e.key === "+" || e.key === "=") zoom(1.15);
    else if (e.key === "-") zoom(1 / 1.15);
    else if (e.key === "0") {
      userMoved.current = false;
      fit();
    }
  };

  const node = sel?.type === "node" ? byId.get(sel.id) : undefined;
  const link = sel?.type === "link" ? data?.links.find((l) => am.linkKey(l) === sel.id) : undefined;
  const open = !!(node || link);
  const back = useRef<Sel>(null); // de onde o painel foi aberto, para devolver o foco
  const [last, setLast] = useState(""); // item da lista que fica com as ações depois de fechar o painel
  const closeSide = useCallback(() => {
    back.current = sel;
    if (sel?.type === "node") setLast(sel.id);
    setSel(null);
  }, [sel]);
  const closeRef = useRef(closeSide);
  closeRef.current = closeSide;
  useEffect(() => (open ? esc.push(() => closeRef.current()) : undefined), [open, esc]);
  useEffect(() => {
    const was = back.current;
    if (sel || !was) return;
    back.current = null;
    body.current?.querySelector<HTMLElement>(`button[data-${was.type}="${CSS.escape(was.id)}"]`)?.focus({ preventScroll: true });
  }, [sel]);
  // quem estava escolhido saiu do grupo
  useEffect(() => {
    if (data && sel && !open) setSel(null);
  }, [data, sel, open]);

  // "Adicionar agentes": o seletor por cima do mapa
  const [adding, setAdding] = useState(false);
  const addBtn = useRef<HTMLButtonElement>(null);
  const addBox = useRef<HTMLDivElement>(null);
  const wasAdding = useRef(false);
  const before = useRef(new Set<string>()); // quem estava no mapa ao abrir o seletor
  const [arriving, setArriving] = useState(false); // adicionados que ainda não apareceram
  const openAdd = () => {
    before.current = new Set(agents.map((a) => a.id));
    setAdding(true);
  };
  useEffect(() => (adding ? esc.push(() => setAdding(false)) : undefined), [adding, esc]);
  useEffect(() => {
    if (adding) addBox.current?.focus(); // a busca toma o foco quando a lista chega
    else if (wasAdding.current) addBtn.current?.focus();
    wasAdding.current = adding;
  }, [adding]);
  const added = () => {
    setAdding(false);
    setArriving(true);
    void load();
  };
  useEffect(() => {
    if (!arriving) return;
    const ids = Object.keys(base).filter((id) => !before.current.has(id));
    if (!ids.length) return;
    setArriving(false);
    // com posições arrumadas à mão, o lugar dos novos também fica guardado: não muda depois
    if (saved) {
      setSaved(base);
      am.savePositions(localStorage, group.id, base);
    }
    if (narrow) return void body.current?.querySelector(`button[data-node="${CSS.escape(ids[0])}"]`)?.scrollIntoView({ block: "nearest" });
    const over = sel && window.innerWidth < 1200 ? SIDE : 0;
    setView((v) => {
      const to = am.reveal(v, ids.map((id) => base[id]), size.w - over, size.h - 60);
      if (to !== v) userMoved.current = true;
      return to;
    });
  }, [arriving, base, saved, narrow, sel, size, group.id]);
  const addButton = (accent: boolean) => (
    <button ref={addBtn} type="button" className={cn("am-btn", accent && "am-btn--acc")} aria-expanded={adding} onClick={openAdd}>
      Adicionar agentes
    </button>
  );

  const actionsOf = (a: am.MapAgent) => am.cardActions(a, a.pane >= 0 && hasChat(a.pane));
  const actAndLoad: Act = (w, action, req) =>
    act(w, action, req).then((ok) => {
      void load();
      return ok;
    });
  const resume = (a: am.MapAgent) => void actAndLoad(a.id, "abrir", { group: data?.id ?? group.id, members: [a.id], force: !!a.can_force });

  // barrinha de ações junto do cartão escolhido: vai dentro do mundo (ordem do Tab) sem o zoom
  const barEl = useRef<HTMLDivElement>(null);
  const [barSize, setBarSize] = useState({ w: 0, h: 0 });
  useLayoutEffect(() => {
    const el = barEl.current;
    if (el && (el.offsetWidth !== barSize.w || el.offsetHeight !== barSize.h)) setBarSize({ w: el.offsetWidth, h: el.offsetHeight });
  });
  const barFor = (a: am.MapAgent) => {
    const list = actionsOf(a);
    const p = pos[a.id];
    if (!list.length || !p || !size.w) return null;
    // em tela média o painel fica por cima da vista
    const over = window.innerWidth < 1200 ? SIDE : 0;
    const card = { x: view.x + p.x * view.k, y: view.y + p.y * view.k, w: am.NODE_W * view.k, h: am.NODE_H * view.k };
    // quem espera você tem um halo em volta: a barrinha fica depois dele
    const at = am.actionBarAt(card, barSize, { w: size.w - over, h: size.h }, a.state === "esperando" ? 8 + 9 * view.k : 8);
    if (!at) return null;
    return (
      <div ref={barEl} role="group" aria-label={`Ações de ${a.name}`} className="am-acts" style={{ left: (at.x - view.x) / view.k, top: (at.y - view.y) / view.k, transform: `scale(${1 / view.k})` }}>
        <Actions a={a} list={list} busy={busy} onGo={onGoToPane} onResume={resume} />
      </div>
    );
  };

  // Duplo clique no cartão = terminal. O primeiro clique abre o painel e o mapa se reajusta, então o
  // segundo pode cair fora do cartão: vale o lugar e a hora do primeiro, não o que está embaixo.
  const firstClick = useRef<{ pane: number; t: number; x: number; y: number } | null>(null);
  const onDouble = (e: React.MouseEvent) => {
    const f = firstClick.current;
    firstClick.current = null;
    if (!f || !e.detail || e.timeStamp - f.t > 500 || Math.hypot(e.clientX - f.x, e.clientY - f.y) > 6) return;
    e.preventDefault();
    e.stopPropagation();
    onGoToPane(f.pane, "terminal");
  };

  const dim = (l: am.MapLink) => !!sel && (sel.type === "link" ? sel.id !== am.linkKey(l) : l.a !== sel.id && l.b !== sel.id);
  const waiting = agents.filter((a) => a.state === "esperando");
  const closed = agents.filter(canOpen).length;
  const hasTree = geo.tree.length > 0;
  const note = data?.history.off
    ? "O histórico da ponte está desligado: mensagens novas não aparecem aqui"
    : data?.history.full
      ? "Mensagens da ponte: as mais recentes (o histórico encheu antes de 7 dias)"
      : "Mensagens da ponte: últimos 7 dias";

  return (
    <div role="dialog" aria-modal="true" aria-label={`Mapa do grupo ${group.name}`} className="am fixed inset-0 z-[70] flex flex-col" onClickCapture={onDouble}>
      <TopResizeEdges state={win} />
      <header className="am-top" style={isMacTitlebar() ? { paddingLeft: 84 } : undefined}>
        <button type="button" className="am-btn shrink-0" onClick={onBack}>
          ‹ Grupos
        </button>
        <div className="min-w-0 flex-1" onMouseDown={startDrag} onDoubleClick={() => isFrameless() && winCommand("toggle")}>
          <h1 title={data?.name ?? group.name}>{data?.name ?? group.name}</h1>
          <small>Mapa do grupo</small>
        </div>
        <WindowControls state={win} onClose={onClose} closeTitle="Fechar o mapa" />
      </header>
      {data && (
        <div className="am-bar">
          {waiting.length > 0 && (
            <button type="button" className="am-alert" onClick={() => setSel({ type: "node", id: waiting[0].id })}>
              <span>{waiting.length === 1 ? `${waiting[0].name} está esperando você` : `${waiting.length} agentes estão esperando você`}</span>
            </button>
          )}
          <span>
            <b>{agents.length}</b> {agents.length === 1 ? "agente" : "agentes"}
            {groupCounts({ id: data.id, name: data.name, members: agents }).map((c) => (
              <span key={c.state}>
                , <b>{c.text.split(" ")[0]}</b> {c.text.slice(c.text.indexOf(" ") + 1)}
              </span>
            ))}
          </span>
          <span title="Desde a meia-noite. Sem o que foi relido do cache.">
            Hoje:{" "}
            {data.today ? (
              <>
                <b>{number(data.today.requests)}</b> {data.today.requests === 1 ? "requisição" : "requisições"}, <b>{am.compact(am.newTokens(data.today))}</b> tokens
                {data.no_data > 0 && ` (${data.no_data === 1 ? "1 agente" : `${data.no_data} agentes`} sem dados)`}
              </>
            ) : am.counting(data, "") ? (
              "contando…"
            ) : (
              "sem dados de uso"
            )}
          </span>
          {closed > 0 && (
            <button type="button" className={cn("am-btn", closed === agents.length && "am-btn--acc")} disabled={busy} onClick={() => void act(group.id, "abrir", { group: group.id }).then(load)}>
              Abrir grupo
            </button>
          )}
          {agents.length > 0 && addButton(false)}
          <span className="am-note">{note}</span>
        </div>
      )}
      {(err || (error && error.where !== picked && error.where !== `${group.id}:add` && !(adding && error.where === `${group.id}:novo`))) && (
        <div role="alert" className="am-callout am-callout--err mx-4 mb-2">
          {err || error?.text}
        </div>
      )}
      {!!data?.lost?.length && (
        <div className="mx-4 mb-2 space-y-2 empty:hidden">
          <LostAgents list={data.lost} onGoToPane={(pane) => onGoToPane(pane, "terminal")} />
        </div>
      )}
      <div ref={body} className="relative flex min-h-0 flex-1">
        {!data && !err && <p className="am-hint p-4">Abrindo o mapa…</p>}
        {data && !agents.length && (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 p-4">
            <p className="am-hint">Este grupo não tem agentes.</p>
            {addButton(true)}
          </div>
        )}
        {data && agents.length > 0 && narrow && (
          <div className="am-list">
            <h3>Agentes</h3>
            {am.byUrgency(agents).map((a) => (
              <Fragment key={a.id}>
                <button type="button" className={cn("am-row", `am-row--${am.nodeLook(a.state)}`, (picked || last) === a.id && "am-row--on")} data-node={a.id} onClick={() => setSel({ type: "node", id: a.id })}>
                  <Head a={a} env={`${am.toolPlace(a)}${up.has(a.id) ? `, coordenado por ${nameOf(up.get(a.id)!)}` : kids(a.id) ? `, coordena ${kids(a.id)}` : ""}`} />
                  <State s={a.state} />
                  <span className="break-words">{am.doingText(a)}</span>
                  <span className="am-use">{am.usageText(a.use)}</span>
                </button>
                {(picked || last) === a.id && (
                  <div role="group" aria-label={`Ações de ${a.name}`} className="am-racts">
                    <Actions a={a} list={actionsOf(a)} busy={busy} onGo={onGoToPane} onResume={resume} />
                  </div>
                )}
              </Fragment>
            ))}
            <h3>Mensagens entre agentes</h3>
            {data.links.length ? <LinkRows links={data.links} nameOf={nameOf} onPick={setSel} /> : <p className="am-hint">Nenhuma mensagem nos últimos 7 dias.</p>}
          </div>
        )}
        {data && agents.length > 0 && !narrow && (
          <div
            ref={viewEl}
            className={cn("am-view", panning && "am-view--pan")}
            tabIndex={0}
            role="group"
            aria-label="Mapa. Setas movem a vista, mais e menos aproximam e afastam, zero ajusta à tela."
            onPointerDown={onPointerDown}
            onKeyDown={onKeyDown}
          >
            <div className={cn("am-world", view.k < am.FAR_ZOOM && "am-far")} style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})`, "--am-z": 1 / Math.max(view.k, am.FIT_ZOOM) } as React.CSSProperties}>
              <svg aria-hidden>
                {showTree && geo.tree.map((t) => <path key={t.to} className="am-tree" d={am.pathD(t.pts)} />)}
                {wires.map(({ link: l, d }) => {
                  const id = am.linkKey(l);
                  return (
                    <g key={id} className={dim(l) ? "am-dim" : undefined}>
                      <path className={cn("am-wire", l.open > 0 && "am-wire--open", sel?.id === id && "am-wire--on")} strokeWidth={am.wireWidth(l.count)} d={d} />
                      <path className="am-hit" d={d} onClick={() => setSel({ type: "link", id })} />
                    </g>
                  );
                })}
              </svg>
              {coords.map((r) => (
                <span key={`${r.x},${r.y}`} className="am-coord" style={{ left: r.x, top: r.y }}>
                  coordena
                </span>
              ))}
              {agents.map((a) => (
                <Fragment key={a.id}>
                  <button
                    type="button"
                    data-node={a.id}
                    aria-pressed={sel?.id === a.id}
                    title={a.name}
                    className={cn("am-node", `am-node--${am.nodeLook(a.state)}`, sel?.id === a.id && "am-node--on")}
                    style={{ left: pos[a.id]?.x, top: pos[a.id]?.y }}
                    onClick={(e) => {
                      if (moved.current) return;
                      if (e.detail && a.pane >= 0) firstClick.current = { pane: a.pane, t: e.timeStamp, x: e.clientX, y: e.clientY };
                      setSel({ type: "node", id: a.id });
                    }}
                  >
                    <Head a={a} env={am.toolPlace(a)} cut />
                    <State s={a.state} />
                    <span className="am-doing am-cut">{am.doingText(a)}</span>
                    <span className="am-use am-cut">{am.usageText(a.use)}</span>
                  </button>
                  {sel?.id === a.id && barFor(a)}
                </Fragment>
              ))}
              {wires.map(({ link: l }, i) => {
                const id = am.linkKey(l);
                const r = labels[i];
                if (!r) return null;
                return (
                  <button
                    key={id}
                    type="button"
                    data-link={id}
                    className={cn("am-lbl", l.open > 0 && "am-lbl--open", sel?.id === id && "am-lbl--on", dim(l) && "am-dim")}
                    style={{ left: r.x, top: r.y, width: r.w / far, height: r.h / far, transform: far > 1 ? `scale(${far})` : undefined }}
                    aria-label={`${nameOf(l.a)} e ${nameOf(l.b)}: ${l.count === 1 ? "1 mensagem" : `${l.count} mensagens`}${l.open ? `, ${am.openText(l.open)}` : ""}`}
                    onClick={() => setSel({ type: "link", id })}
                  >
                    {l.count}
                    {l.open > 0 && far === 1 && <span>{am.openText(l.open)}</span>}
                  </button>
                );
              })}
            </div>
            <div className="am-ctrl">
              <button type="button" className="am-btn" aria-label="Afastar" title="Afastar" onClick={() => zoom(1 / 1.15)}>
                −
              </button>
              <button type="button" className="am-btn" aria-label="Aproximar" title="Aproximar" onClick={() => zoom(1.15)}>
                +
              </button>
              <button
                type="button"
                className="am-btn"
                onClick={() => {
                  userMoved.current = false;
                  fit();
                }}
              >
                Ajustar à tela
              </button>
              <button type="button" className="am-btn" title="Volta cada agente ao lugar automático" onClick={arrange}>
                Organizar
              </button>
              {hasTree && (
                <button type="button" className="am-btn" aria-pressed={!showTree} onClick={() => setShowTree(!showTree)}>
                  {showTree ? "Esconder quem coordena" : "Mostrar quem coordena"}
                </button>
              )}
            </div>
            <Legend tree={hasTree} />
          </div>
        )}
        {data && open && (
          <aside className="am-side" aria-label="Detalhes">
            {node && (
              <AgentSide
                a={node}
                data={data}
                nameOf={nameOf}
                leads={kids(node.id)}
                busy={busy}
                error={error?.where === node.id ? error.text : ""}
                actions={actionsOf(node)}
                onGo={onGoToPane}
                onResume={resume}
                onPick={setSel}
                onKill={onKill}
                onClose={closeSide}
              />
            )}
            {link && <TalkSide key={am.linkKey(link)} conn={conn} data={data} link={link} nameOf={nameOf} onClose={closeSide} />}
          </aside>
        )}
        {adding && (
          // sem role="dialog": o Esc e o Tab continuam com a janela do mapa (AgentGroups.tsx)
          <div className="absolute inset-0 z-20 flex items-start justify-center bg-black/40 p-4">
            <div ref={addBox} tabIndex={-1} data-tab-scope role="group" aria-label="Adicionar agentes" className="max-h-full w-[420px] max-w-full overflow-y-auto rounded-xl border border-border bg-bg-card p-4 text-[13px] shadow-xl">
              {renderAdd(() => setAdding(false), added)}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

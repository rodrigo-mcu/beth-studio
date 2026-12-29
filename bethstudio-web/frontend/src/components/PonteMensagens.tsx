import { useCallback, useEffect, useRef, useState } from "react";
import { MessagesSquare, Pause, Play, Search } from "lucide-react";
import type { Connection } from "@/lib/connection";
import * as pm from "@/lib/ponteMensagens";
import { cn } from "@/lib/utils";
import { AppSheet, SettingsBtn, SettingsHint, SettingsSwitch } from "./settings/SettingsUI";

type Filter = "" | "guardada" | "entregue";
interface Ask {
  title: string;
  lines: string[];
  action: string;
  /** false = só informa (nada a fazer) */
  ok: boolean;
  run: () => Promise<string>;
}

const OLD = [
  { ms: pm.HOUR, label: "mais de 1 hora" },
  { ms: pm.DAY, label: "mais de 1 dia" },
  { ms: 3 * pm.DAY, label: "mais de 3 dias" },
];

function Marked({ text, q }: { text: string; q: string }) {
  if (!q.trim()) return <>{text}</>;
  return (
    <>
      {pm.highlight(text, q).map((p, i) =>
        p.hit ? (
          <mark key={i} className="rounded-sm bg-accent/35 text-inherit">
            {p.text}
          </mark>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </>
  );
}

/**
 * Ferramentas › "Mensagens da ponte" (ponte_tela.go): buscar e ver o que os agentes trocaram,
 * apagar o que está guardado, pausar e interromper a entrega.
 */
export function PonteMensagens({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [view, setView] = useState<pm.BridgeOverview | null>(null);
  const [agent, setAgent] = useState(""); // "" = todos
  const [text, setText] = useState("");
  const [q, setQ] = useState(""); // a busca depois da pausa na digitação
  const [filter, setFilter] = useState<Filter>("");
  const [old, setOld] = useState(false);
  const [around, setAround] = useState(0);
  const [lastSearch, setLastSearch] = useState("");
  const [page, setPage] = useState<pm.BridgePage | null>(null);
  const [extra, setExtra] = useState(false); // páginas mais antigas já abertas
  const [full, setFull] = useState<Record<number, string>>({});
  const [sel, setSel] = useState<Set<number>>(new Set());
  const [ask, setAsk] = useState<Ask | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");
  const [oldMs, setOldMs] = useState(pm.DAY);
  const [round, setRound] = useState(0); // recarregar agora
  const target = useRef<HTMLLIElement>(null);
  const first = useRef(true);

  useEffect(() => {
    const t = window.setTimeout(() => setQ(text.trim()), 200);
    return () => window.clearTimeout(t);
  }, [text]);

  const loadView = useCallback(
    () =>
      pm
        .fetchOverview(conn)
        .then((v) => {
          setView(v);
          if (first.current) {
            first.current = false;
            // abre já no que está esperando entrega, se houver
            if (pm.totals(v.agents).stored) setFilter("guardada");
          }
        })
        .catch((e: unknown) => setErr(pm.bridgeError(e))),
    [conn],
  );
  useEffect(() => {
    void loadView();
    const t = window.setInterval(() => void loadView(), 5000);
    return () => window.clearInterval(t);
  }, [loadView, round]);

  const ready = view !== null;
  const query = { agent, q, state: filter, olderMs: old ? pm.DAY : 0, around };
  const key = JSON.stringify(query);
  useEffect(() => {
    if (!ready) return;
    const ctl = new AbortController();
    const load = () =>
      pm
        .fetchMessages(conn, JSON.parse(key) as pm.BridgeQuery, ctl.signal)
        .then((p) => {
          if (ctl.signal.aborted) return;
          setPage(p);
          setErr("");
        })
        .catch((e: unknown) => {
          if (!ctl.signal.aborted) setErr(pm.bridgeError(e));
        });
    setExtra(false);
    void load();
    return () => ctl.abort();
  }, [conn, key, ready, round]);
  // a lista se atualiza sozinha, menos na busca e longe do fim (a tela não pula)
  useEffect(() => {
    if (!ready || q || around || extra) return;
    const ctl = new AbortController();
    const t = window.setInterval(() => {
      pm.fetchMessages(conn, JSON.parse(key) as pm.BridgeQuery, ctl.signal)
        .then((p) => !ctl.signal.aborted && setPage(p))
        .catch(() => undefined);
    }, 5000);
    return () => {
      ctl.abort();
      window.clearInterval(t);
    };
  }, [conn, key, ready, q, around, extra, round]);
  // outra lista: a seleção não pode levar junto o que saiu da tela
  useEffect(() => setSel(new Set()), [key]);
  useEffect(() => {
    if (around && page?.messages.some((m) => m.id === around)) target.current?.scrollIntoView({ block: "center" });
  }, [around, page]);

  const agents = view?.agents ?? [];
  const cur = agents.find((a) => a.id === agent);
  const sum = pm.totals(agents);
  const msgs = page?.messages ?? [];
  const now = Date.now();
  const nameOf = (id: string) => agents.find((a) => a.id === id)?.name ?? id;

  const act = async (f: () => Promise<string>) => {
    setBusy(true);
    setErr("");
    setNote("");
    try {
      setNote(await f());
      setAsk(null);
      setSel(new Set());
    } catch (e) {
      setErr(pm.bridgeError(e));
      setAsk(null);
    } finally {
      setBusy(false);
      setRound((n) => n + 1);
    }
  };
  /** Conta primeiro, mostra a conta, e só apaga depois do clique em Apagar. */
  const askErase = async (title: string, s: pm.EraseSel) => {
    setBusy(true);
    setErr("");
    setNote("");
    try {
      const c = await pm.eraseMessages(conn, s, true);
      setAsk({
        title,
        lines: pm.confirmLines(c),
        action: "Apagar",
        ok: pm.eraseTotal(c) > 0,
        run: async () => {
          const n = pm.eraseTotal(await pm.eraseMessages(conn, s, false));
          return n === 1 ? "1 mensagem apagada." : `${n} mensagens apagadas.`;
        },
      });
    } catch (e) {
      setErr(pm.bridgeError(e));
    } finally {
      setBusy(false);
    }
  };
  const open = (m: pm.BridgeMsg) => {
    setLastSearch(text);
    setAgent(pm.conversationOf(m, agents));
    setFilter("");
    setOld(false);
    setText("");
    setQ("");
    setAround(m.id);
  };
  const pick = (id: string) => {
    setAgent(id);
    setAround(0);
    setText("");
    setQ("");
    setLastSearch("");
  };
  const older = () => {
    const last = msgs[msgs.length - 1];
    if (!last) return;
    setExtra(true);
    const k = key;
    pm.fetchMessages(conn, { ...query, around: 0, upto: last.id - 1 })
      .then((p) => k === keyRef.current && setPage((c) => (c ? { ...c, messages: [...c.messages, ...p.messages], more: p.more } : p)))
      .catch((e: unknown) => setErr(pm.bridgeError(e)));
  };
  const keyRef = useRef(key);
  keyRef.current = key;

  const tab = (id: Filter, label: string) => (
    <button
      type="button"
      aria-pressed={filter === id}
      className={cn("rounded-md px-2 py-1 text-[12px]", filter === id ? "bg-accent/20 text-accent-text" : "text-text-2 hover:bg-bg-hover")}
      onClick={() => {
        setFilter(id);
        setAround(0);
      }}
    >
      {label}
    </button>
  );

  return (
    <AppSheet title="Mensagens da ponte" icon={<MessagesSquare size={15} className="text-accent-text" />} width="xl" onClose={onClose} bodyClassName="!overflow-hidden flex flex-col">
      <div className="flex h-[74vh] min-h-0 flex-col gap-2 text-[13px]">
        <label className="flex items-center gap-2 rounded-lg border border-border bg-bg-term px-2.5">
          <Search size={14} className="shrink-0 text-text-3" />
          <input
            autoFocus
            type="text"
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              setAround(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape" && text) {
                e.stopPropagation(); // o primeiro Esc limpa a busca
                setText("");
              }
            }}
            aria-label="Buscar em todas as mensagens"
            placeholder="Buscar em todas as mensagens: texto, agente ou #número"
            className="h-9 min-w-0 flex-1 bg-transparent text-text-1 outline-none"
          />
        </label>

        <div className="flex flex-wrap items-center gap-1.5">
          {tab("", "Todas")}
          {tab("guardada", `Não entregues (${sum.stored})`)}
          {tab("entregue", `Sem leitura confirmada (${sum.unread})`)}
          <label className="ml-1 flex cursor-pointer items-center gap-1.5 text-[12px] text-text-2">
            <input
              type="checkbox"
              checked={old}
              onChange={(e) => {
                setOld(e.target.checked);
                setAround(0);
              }}
            />
            Só antigas (mais de 1 dia)
          </label>
          <span className="ml-auto" />
          {view && (
            <SettingsBtn disabled={busy} onClick={() => void act(async () => (await pm.pauseBridge(conn, "", !view.paused_all), view.paused_all ? "Ponte retomada." : "Ponte pausada."))}>
              {view.paused_all ? "Retomar a ponte" : "Pausar a ponte"}
            </SettingsBtn>
          )}
          <SettingsBtn
            disabled={busy || !view}
            onClick={() =>
              setAsk({
                title: "Interromper a ponte",
                lines: [
                  "Pausa a ponte inteira agora e cancela o que ia acordar os agentes. As mensagens que já estão nela continuam guardadas e, quando você retomar, são entregues sem acordar ninguém.",
                  "Não desfaz o que um agente já leu, nem para o que ele já está fazendo: para isso, use Esc no terminal dele.",
                ],
                action: "Interromper",
                ok: true,
                run: async () => (await pm.interruptBridge(conn), "Ponte interrompida. Retome quando quiser."),
              })
            }
          >
            Interromper…
          </SettingsBtn>
        </div>

        {view && (
          <div className="flex flex-wrap items-center gap-2" role="status">
            <span className="font-semibold text-text-1">{pm.summaryText(agents)}</span>
            {sum.stored > 0 && (
              <SettingsBtn tone="danger" disabled={busy} onClick={() => void askErase("Limpar as não entregues de todos os agentes", { waiting: true })}>
                Limpar não entregues de todos…
              </SettingsBtn>
            )}
            <span className="ml-auto flex items-center gap-1.5">
              <select className="h-7 bt-field bg-bg-term px-1 text-[12px] text-text-1" aria-label="Idade das mensagens a limpar" value={oldMs} onChange={(e) => setOldMs(Number(e.target.value))}>
                {OLD.map((o) => (
                  <option key={o.ms} value={o.ms}>
                    {o.label}
                  </option>
                ))}
              </select>
              <SettingsBtn disabled={busy} onClick={() => void askErase(`Limpar mensagens antigas (${OLD.find((o) => o.ms === oldMs)?.label})`, { older_ms: oldMs })}>
                Limpar antigas…
              </SettingsBtn>
            </span>
          </div>
        )}
        {view && !view.enabled && <SettingsHint>A ponte está desligada em Configurações › Ponte de agentes. O que está guardado continua aqui.</SettingsHint>}
        {view && (view.paused_all !== 0 || sum.pausedAgents > 0) && (
          <div className="flex items-center gap-2 rounded-md bg-status-warn/15 px-2.5 py-1.5 text-status-warn" role="status">
            <Pause size={13} className="shrink-0" />
            {view.paused_all
              ? `Ponte pausada ${pm.ageText(view.paused_all, now)}. As mensagens ficam guardadas, não vencem e não acordam ninguém. Só passam os pedidos do próprio Beth Studio (como a pausa combinada).`
              : `Entrega pausada: ${agents
                  .filter((a) => a.paused)
                  .map((a) => a.name)
                  .join(", ")}.`}
          </div>
        )}
        {view && pm.heldText(view.held) && <SettingsHint>{pm.heldText(view.held)}</SettingsHint>}
        {ask && (
          <div className="rounded-md border border-border-strong bg-bg-elev px-3 py-2" role="alertdialog" aria-label={ask.title}>
            <div className="font-semibold text-text-1">{ask.title}</div>
            {ask.lines.map((l) => (
              <p key={l} className="mt-1 text-text-2">
                {l}
              </p>
            ))}
            <div className="mt-2 flex gap-2">
              {ask.ok && (
                <SettingsBtn tone="danger" disabled={busy} onClick={() => void act(ask.run)}>
                  {ask.action}
                </SettingsBtn>
              )}
              <SettingsBtn disabled={busy} onClick={() => setAsk(null)}>
                {ask.ok ? "Cancelar" : "Fechar"}
              </SettingsBtn>
            </div>
          </div>
        )}
        {err && (
          <div className="text-status-err" role="alert">
            {err}
          </div>
        )}
        {note && (
          <div className="text-status-ok" role="status">
            {note}
          </div>
        )}

        <div className="flex min-h-0 flex-1 gap-3">
          <ul className="w-[36%] shrink-0 space-y-0.5 overflow-y-auto pr-1" aria-label="Agentes">
            <li>
              <button type="button" aria-pressed={!agent && !q} className={cn("w-full rounded-md px-2 py-1.5 text-left", !agent && !q ? "bg-accent/20 text-accent-text" : "text-text-1 hover:bg-bg-hover")} onClick={() => pick("")}>
                Todos os agentes
              </button>
            </li>
            {agents.map((a) => (
              <li key={a.id}>
                <button type="button" aria-pressed={a.id === agent && !q} className={cn("w-full rounded-md px-2 py-1.5 text-left", a.id === agent && !q ? "bg-accent/20" : "hover:bg-bg-hover")} onClick={() => pick(a.id)}>
                  <span className="flex items-center gap-1.5">
                    <span className={cn("h-2 w-2 shrink-0 rounded-full", a.online ? "bg-status-ok" : "bg-text-3/50")} title={a.online ? "ligado" : "ausente"} />
                    <span className="min-w-0 flex-1 truncate text-text-1">{a.name}</span>
                    {a.paused ? <Pause size={11} className="shrink-0 text-status-warn" aria-label="pausado" /> : null}
                    {a.stored > 0 && (
                      <span className="shrink-0 rounded-full bg-status-warn/20 px-1.5 text-[11px] text-status-warn" title="não entregues">
                        {a.stored}
                      </span>
                    )}
                    {a.unread > 0 && (
                      <span className="shrink-0 rounded-full bg-bg-hover px-1.5 text-[11px] text-text-3" title="entregues, sem leitura confirmada">
                        {a.unread}
                      </span>
                    )}
                  </span>
                  <span className="block truncate pl-3.5 text-[11px] text-text-3" title={a.cwd}>
                    {[pm.sideText(a), a.online ? "ligado" : "ausente", a.oldest && `mais antiga ${pm.ageText(a.oldest, now)}`].filter(Boolean).join(" · ")}
                  </span>
                  {a.cwd && (
                    <span className="block truncate pl-3.5 text-[11px] text-text-3" title={a.cwd}>
                      {a.cwd}
                    </span>
                  )}
                  {a.dup && <span className="block pl-3.5 text-[11px] text-status-warn">{a.twin ? "nome repetido: há outro ligado" : "nome repetido"}</span>}
                </button>
              </li>
            ))}
          </ul>

          <div className="flex min-w-0 flex-1 flex-col gap-2">
            {cur && !q && (
              <div className="space-y-1.5">
                <div className="flex flex-wrap items-center gap-1.5">
                  <SettingsBtn
                    disabled={busy}
                    title={view?.paused_all ? "A ponte inteira está pausada: retomar só este agente não entrega nada" : undefined}
                    onClick={() => void act(async () => (await pm.pauseBridge(conn, cur.id, !cur.paused), cur.paused ? `${cur.name}: entrega retomada.` : `${cur.name}: entrega pausada.`))}
                  >
                    <span className="flex items-center gap-1">
                      {cur.paused ? <Play size={11} /> : <Pause size={11} />}
                      {cur.paused ? "Retomar este agente" : "Pausar este agente"}
                    </span>
                  </SettingsBtn>
                  {cur.stored > 0 && (
                    <SettingsBtn tone="danger" disabled={busy} onClick={() => void askErase(`Limpar as não entregues de ${cur.name}`, { agent: cur.id, waiting: true })}>
                      Limpar não entregues ({cur.stored})…
                    </SettingsBtn>
                  )}
                  {cur.stored + cur.unread > 0 && (
                    <SettingsBtn disabled={busy} onClick={() => void askErase(`Limpar a caixa de ${cur.name}`, { agent: cur.id })}>
                      Limpar a caixa toda…
                    </SettingsBtn>
                  )}
                </div>
                {cur.twin && (
                  <div className="rounded-md bg-status-warn/15 px-2.5 py-1.5 text-[12px] text-text-1">
                    Outro agente com este nome está ligado em <span className="break-all font-mono">{cur.twin_cwd || "outra pasta"}</span>
                    {cur.twin_same ? " (a mesma conversa)" : ""}. As mensagens novas vão para ele; as daqui, não.
                    {cur.stored + cur.unread > 0 && (
                      <div className="mt-1.5">
                        <SettingsBtn
                          tone="accent"
                          disabled={busy}
                          onClick={() =>
                            setAsk({
                              title: `Mover a caixa para ${cur.name} ligado`,
                              lines: [
                                `Entrega as mensagens guardadas (${cur.stored} não entregues, ${cur.unread} sem leitura confirmada) ao agente ligado em ${cur.twin_cwd || "outra pasta"}. Ele pode acordar para ler.`,
                                "Confira antes se elas ainda valem: a data vai junto com cada uma.",
                              ],
                              action: "Mover",
                              ok: true,
                              run: async () => `${(await pm.moveBox(conn, cur.id, cur.twin!)).moved} mensagem(ns) movida(s) para o que está ligado.`,
                            })
                          }
                        >
                          Mover para o que está ligado…
                        </SettingsBtn>
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}
            <div className="flex flex-wrap items-center gap-2 text-[12px] text-text-2">
              {q ? (
                <span>
                  {page ? `${page.total} ${page.total === 1 ? "resultado" : "resultados"} em todos os agentes` : "Buscando…"}
                  {page && page.total > msgs.length ? ` (mostrando ${msgs.length})` : ""}
                </span>
              ) : (
                <span className="truncate">{cur ? `Conversa de ${cur.name}` : "Todos os agentes"}</span>
              )}
              {around > 0 && lastSearch && (
                <button type="button" className="text-accent-text hover:underline" onClick={() => {
                  setText(lastSearch);
                  setAround(0);
                }}>
                  Voltar aos resultados
                </button>
              )}
              {page?.newer && (
                <button type="button" className="text-accent-text hover:underline" onClick={() => setAround(0)}>
                  Ir para as mais recentes
                </button>
              )}
              {msgs.length > 0 && (
                <label className="ml-auto flex cursor-pointer items-center gap-1.5">
                  <input type="checkbox" checked={msgs.every((m) => sel.has(m.id))} onChange={(e) => setSel(e.target.checked ? new Set(msgs.map((m) => m.id)) : new Set())} />
                  Selecionar as {msgs.length} da lista
                </label>
              )}
              {sel.size > 0 && (
                <SettingsBtn tone="danger" disabled={busy} onClick={() => void askErase("Apagar as selecionadas", { ids: [...sel] })}>
                  Apagar selecionadas ({sel.size})…
                </SettingsBtn>
              )}
            </div>
            <ul className="min-h-0 flex-1 space-y-1.5 overflow-y-auto pr-1" aria-label="Mensagens">
              {page && msgs.length === 0 && <li className="py-8 text-center text-text-3">{q ? "Nenhuma mensagem encontrada." : "Nenhuma mensagem aqui."}</li>}
              {msgs.map((m) => {
                const st = pm.stateText(m);
                const body = full[m.id] ?? m.text ?? "";
                return (
                  <li
                    key={m.id}
                    ref={m.id === around ? target : undefined}
                    className={cn("rounded-md border px-2.5 py-2", m.id === around ? "border-accent" : "border-border", q && "cursor-pointer hover:bg-bg-hover")}
                    onClick={q ? () => open(m) : undefined}
                  >
                    <div className="flex items-center gap-2">
                      <input
                        type="checkbox"
                        aria-label={`Selecionar a mensagem ${m.id}`}
                        checked={sel.has(m.id)}
                        onClick={(e) => e.stopPropagation()}
                        onChange={(e) => {
                          const n = new Set(sel);
                          if (e.target.checked) n.add(m.id);
                          else n.delete(m.id);
                          setSel(n);
                        }}
                      />
                      <span className="min-w-0 flex-1 truncate font-semibold text-text-1">
                        <Marked text={m.from} q={q} /> → <Marked text={m.to || nameOf(m.to_id)} q={q} />
                      </span>
                      <span className="shrink-0 text-[11px] text-text-3">
                        {q ? (
                          <button type="button" className="hover:underline" title="Abrir a conversa neste ponto" onClick={(e) => (e.stopPropagation(), open(m))}>
                            #{m.id}
                          </button>
                        ) : (
                          `#${m.id}`
                        )}
                      </span>
                    </div>
                    <div className="mt-0.5 flex gap-2 pl-5 text-[11px]">
                      <span className={now - m.at > pm.DAY ? "text-status-warn" : "text-text-3"}>
                        {pm.dateText(m.at)}, {pm.ageText(m.at, now)}
                      </span>
                      <span className={cn(st.tone === "warn" ? "text-status-warn" : st.tone === "info" ? "text-accent-text" : "text-text-3")}>{st.text}</span>
                    </div>
                    <div className="mt-1 max-h-72 overflow-y-auto whitespace-pre-wrap break-words pl-5 text-text-1">
                      {m.secret ? (
                        <i className="text-text-3">texto não guardado: parecia conter senha</i>
                      ) : m.state === "apagada" ? (
                        <i className="text-text-3">texto apagado</i>
                      ) : m.no_text ? (
                        <i className="text-text-3">o Studio não tem mais o texto desta mensagem</i>
                      ) : (
                        <Marked text={body} q={q} />
                      )}
                    </div>
                    {m.cut && full[m.id] === undefined && (
                      <button
                        type="button"
                        className="mt-1 pl-5 text-[12px] text-accent-text hover:underline"
                        onClick={(e) => {
                          e.stopPropagation();
                          pm.fetchText(conn, m.id)
                            .then((t) => setFull((f) => ({ ...f, [m.id]: t })))
                            .catch((x: unknown) => setErr(pm.bridgeError(x)));
                        }}
                      >
                        Ver a mensagem inteira
                      </button>
                    )}
                  </li>
                );
              })}
              {page?.more && (
                <li className="py-1 text-center">
                  <SettingsBtn onClick={older}>Mostrar mais antigas</SettingsBtn>
                </li>
              )}
            </ul>
          </div>
        </div>

        {view && (
          <div className="flex items-center gap-3 border-t border-border pt-2 text-[12px] text-text-2">
            <SettingsSwitch on={view.history} label="Guardar o histórico da ponte" disabled={busy} onChange={(on) => void act(async () => (await pm.setHistory(conn, on), on ? "Histórico ligado." : "Histórico desligado: o que já estava guardado fica até você limpar."))} />
            <span className="min-w-0 flex-1">
              Guardar o histórico por 7 dias, só neste PC ({view.history_count} {view.history_count === 1 ? "mensagem" : "mensagens"}). Mensagens que parecem ter senha entram sem o texto.
            </span>
            <SettingsBtn
              disabled={busy || view.history_count === 0}
              onClick={() =>
                setAsk({
                  title: "Limpar o histórico",
                  lines: [`Apaga do histórico as mensagens já encerradas (${view.history_count} no total hoje). As que ainda não foram entregues ou lidas continuam na caixa de cada agente.`],
                  action: "Limpar",
                  ok: true,
                  run: async () => (await pm.clearHistory(conn), "Histórico limpo."),
                })
              }
            >
              Limpar histórico…
            </SettingsBtn>
          </div>
        )}
      </div>
    </AppSheet>
  );
}

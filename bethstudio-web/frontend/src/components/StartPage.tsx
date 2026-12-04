import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { FolderTree, History, Layers, Loader2, Plus, RefreshCw, TerminalSquare } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo } from "@/lib/types";
import type { AgentState } from "@/lib/agents";
import type { RestoreEvent } from "@/lib/restoreBanner";
import * as L from "@/lib/layout";
import {
  addRestoredTabs,
  agentCounts,
  defaultLayout,
  defaultList,
  fmtUptime,
  fmtWhen,
  inTabs,
  loosePanes,
  openLoose,
  restoreSummary,
  restoreTabs,
  startTabName,
  terminalCounts,
  usefulLists,
  type LooseMode,
  type StartLayout,
  type StartView,
} from "@/lib/startPage";

const BTN = "shrink-0 rounded bg-bg-hover px-2 py-0.5 text-text-1 hover:bg-border disabled:opacity-50";
const BTN_MAIN = "shrink-0 rounded bg-accent px-2 py-0.5 font-semibold text-white hover:bg-accent-hover disabled:opacity-50";

/** estágios em que a restauração está trabalhando (as perguntas não contam) */
const RUNNING = new Set(["start", "wsl", "wsl_down", "dirs", "init", "init_timeout", "spawn", "done"]);

interface Props {
  conn: Connection;
  layout: L.Layout;
  commit: (l: L.Layout) => void;
  panes: PaneInfo[] | null;
  agents: AgentState;
  restore: RestoreEvent | null;
  restoreFinishedAt: number;
  readOnly: boolean;
  /** "Abrir um terminal novo": mostra o quadro de nova aba */
  onNewTerminal: () => void;
  /** aberta de propósito com abas já abertas: soma as restauradas às de agora, sem mexer nelas */
  onClose?: () => void;
}

/** Nenhuma aba com terminal: restaurar a organização de antes, abrir os soltos e um resumo. */
export function StartPage({ conn, layout, commit, panes, agents, restore, restoreFinishedAt, readOnly, onNewTerminal, onClose }: Props) {
  const embedded = !!onClose;
  const [view, setView] = useState<StartView | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [layoutId, setLayoutId] = useState<string | null>(null);
  const [pickTabs, setPickTabs] = useState<Set<string>>(new Set());
  const [listId, setListId] = useState<string | null>(null);
  const [pickPanes, setPickPanes] = useState<Set<number>>(new Set());
  const [working, setWorking] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  /** recriação pedida: quando a restauração terminar, monta as abas escolhidas */
  const waiting = useRef<{ layoutId: string | null; tabs: Set<string>; since: number } | null>(null);
  const [waitingOn, setWaitingOn] = useState(false);

  const live = panes ?? [];
  const alive = useMemo(() => new Set(live.map((p) => p.pane_id)), [live]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const v = await conn.api<StartView>("/api/start");
      // Studio antigo (sem a rota): a resposta não é a página de início
      if (!v || !Array.isArray(v.layouts) || !Array.isArray(v.lists) || !v.stats) throw new Error("Este Studio ainda não tem a página de início: reinicie o Studio pela bandeja.");
      v.stats.restore_log ??= [];
      setView(v);
      setErr(null);
      return v;
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
      return null;
    } finally {
      setLoading(false);
    }
  }, [conn]);

  useEffect(() => {
    void load();
  }, [load, live.length]);

  // primeira carga: escolhe a organização e a lista sugeridas
  useEffect(() => {
    if (!view || layoutId !== null) return;
    const lay = defaultLayout(view);
    setLayoutId(lay?.id ?? "");
    setPickTabs(defaultPick(lay));
    const lst = defaultList(view, lay);
    setListId(lst?.id ?? "");
    setPickPanes(new Set(lst?.missing.map((m) => m.pane_id) ?? []));
  }, [view, layoutId]);

  /** na página aberta com abas: as que já estão todas numa aba começam desmarcadas */
  const defaultPick = (c: StartLayout | null | undefined): Set<string> => {
    if (!c) return new Set();
    return new Set(c.tabs.filter((t) => !embedded || !allInTabs(t)).map((t) => t.id));
  };
  const allInTabs = (t: StartLayout["tabs"][number]) => {
    const here = t.leaves.filter((l) => l.pane >= 0);
    return here.length > 0 && inTabs(layout, t).size === here.length;
  };

  const cand = view?.layouts.find((l) => l.id === layoutId) ?? null;
  const lists = view ? usefulLists(view) : [];
  const list = lists.find((l) => l.id === listId) ?? null;
  const restoring = !!view?.stats.restoring || (!!restore && RUNNING.has(restore.stage) && restoreFinishedAt === 0);

  const apply = useCallback(
    (v: StartView, id: string | null, tabs: Set<string>, aliveNow: Set<number>) => {
      const c = v.layouts.find((l) => l.id === id);
      if (!c) return;
      if (embedded) {
        const a = addRestoredTabs(layout, c, tabs, aliveNow);
        if (a.tabs === 0) {
          setNote(a.skipped > 0 ? "Os terminais dessas abas já estão em abas abertas." : "Nenhum terminal dessas abas está no host.");
          return;
        }
        commit(a.layout);
        onClose?.();
        return;
      }
      const r = restoreTabs(layout, c, tabs, aliveNow);
      if (r.tabs === 0) {
        setNote("Nenhum terminal dessas abas está no host.");
        return;
      }
      commit(r.layout);
    },
    [layout, commit, embedded, onClose],
  );

  // a restauração pedida aqui terminou: lê de novo (o mapa era→agora mudou) e monta as abas
  useEffect(() => {
    const w = waiting.current;
    if (!w || restoreFinishedAt === 0 || restoreFinishedAt < w.since) return;
    waiting.current = null;
    setWaitingOn(false);
    void load().then((v) => {
      if (v && w.layoutId && w.tabs.size > 0) apply(v, w.layoutId, w.tabs, alive);
    });
  }, [restoreFinishedAt, load, apply, alive]);

  const pickedPanes = cand ? cand.tabs.filter((t) => pickTabs.has(t.id)).reduce((n, t) => n + t.leaves.filter((l) => l.pane >= 0).length, 0) : 0;
  const pickedTabs = cand ? cand.tabs.filter((t) => pickTabs.has(t.id)).length : 0;
  const recreate = list ? list.missing.filter((m) => pickPanes.has(m.pane_id)).length : 0;

  const restoreAll = () => {
    if (!view) return;
    setNote(null);
    setErr(null);
    if (recreate === 0) {
      apply(view, layoutId, pickTabs, alive);
      return;
    }
    setWorking(true);
    conn
      .api<{ ok: boolean; started: number }>("/api/start/recreate", { list: list!.id, panes: [...pickPanes] })
      .then((r) => {
        waiting.current = { layoutId, tabs: new Set(pickTabs), since: Date.now() };
        setWaitingOn(true);
        setNote(`Recriando ${r.started} ${r.started === 1 ? "terminal" : "terminais"}… as abas voltam quando a restauração terminar.`);
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setWorking(false));
  };

  const loose = loosePanes(layout, live);
  const openTheLoose = (mode: LooseMode) => {
    const r = openLoose(layout, loose, mode);
    if (r.left > 0) setNote(`${r.left} terminais ficaram fora (limite de ${L.MAX_LEAVES_PER_TAB} por aba e de abas); abra-os em Todos os terminais.`);
    commit(r.layout);
  };

  const toggle = <T,>(set: Set<T>, v: T, put: (s: Set<T>) => void) => {
    const n = new Set(set);
    if (n.has(v)) n.delete(v);
    else n.add(v);
    put(n);
  };

  const counts = terminalCounts(live);
  const ag = agentCounts(live, agents);
  const st = view?.stats;
  const busy = working || waitingOn || restoring;

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-4 text-[13px] text-text-1">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="bt-settings-page__title text-[22px]">{embedded ? "Página de início / restaurar abas" : "Nenhuma aba com terminal"}</div>
          <div className="bt-settings-page__sub">
            {embedded && "As abas restauradas são somadas às de agora; nada é fechado nem renomeado e terminal que já está numa aba não é duplicado. "}
            O host tem {counts.total} {counts.total === 1 ? "terminal" : "terminais"}. Ponha de volta as abas de antes, abra os que estão soltos ou comece um terminal novo.
          </div>
        </div>
        <button type="button" className={BTN} onClick={() => void load()} disabled={loading} title="Ler de novo">
          {loading ? <Loader2 size={14} className="animate-spin" /> : <RefreshCw size={14} />}
        </button>
        {embedded && (
          <button type="button" className={BTN} onClick={onClose}>
            Voltar às abas
          </button>
        )}
        {!readOnly && !embedded && (
          <button type="button" className={BTN} onClick={onNewTerminal}>
            <span className="flex items-center gap-1">
              <Plus size={14} /> Terminal novo
            </span>
          </button>
        )}
      </div>

      {err && <div className="rounded border border-status-warn/40 bg-status-warn/10 px-3 py-1.5">{err}</div>}
      {note && <div className="rounded border border-border bg-bg-card px-3 py-1.5">{note}</div>}

      <div className="grid min-h-0 gap-3 lg:grid-cols-2">
        <Section icon={<History size={15} />} title="Restaurar tudo">
          {!view ? (
            <div className="text-text-2">Lendo…</div>
          ) : view.layouts.length === 0 && lists.length === 0 ? (
            <div className="text-text-2">Não há organização de abas anterior nem terminais faltando.</div>
          ) : (
            <div className="flex flex-col gap-2">
              {view.layouts.length > 0 && (
                <label className="flex items-center gap-2">
                  <span className="w-20 shrink-0 text-text-2">Abas de</span>
                  <select
                    className="min-w-0 flex-1 rounded border border-border bg-bg-panel px-2 py-1 text-[12px]"
                    value={layoutId ?? ""}
                    onChange={(e) => {
                      const c = view.layouts.find((l) => l.id === e.target.value);
                      setLayoutId(e.target.value);
                      setPickTabs(defaultPick(c));
                    }}
                  >
                    <option value="">Nenhuma</option>
                    {view.layouts.map((l) => (
                      <option key={l.id} value={l.id}>
                        {fmtWhen(l.saved_at)} · {l.tabs.length} {l.tabs.length === 1 ? "aba" : "abas"} · {l.found} de {l.terminals} no host
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {cand && (
                <ul className="flex max-h-56 flex-col gap-0.5 overflow-auto rounded border border-border p-1">
                  {cand.tabs.map((t, i) => {
                    const found = t.leaves.filter((l) => l.pane >= 0).length;
                    const placed = embedded ? inTabs(layout, t).size : 0;
                    return (
                      <li key={t.id}>
                        <label className="flex items-start gap-2 rounded px-1 py-0.5 hover:bg-bg-hover">
                          <input type="checkbox" className="mt-0.5" checked={pickTabs.has(t.id)} onChange={() => toggle(pickTabs, t.id, setPickTabs)} />
                          <span className="min-w-0 flex-1">
                            <span className="block truncate font-medium">{startTabName(t, i)}</span>
                            <span className="block truncate text-[11px] text-text-2">
                              {t.leaves.map((l) => (l.pane >= 0 ? l.title || `#${l.pane}` : `${l.title || `#${l.old}`} (falta)`)).join(" · ")}
                            </span>
                          </span>
                          <span className="shrink-0 text-[11px] text-text-3">
                            {placed > 0 && <span className="mr-1 text-status-warn">{placed === found ? "já está numa aba" : `${placed} já em aba`}</span>}
                            {found}/{t.leaves.length}
                          </span>
                        </label>
                      </li>
                    );
                  })}
                </ul>
              )}
              {lists.length > 0 && (
                <>
                  <label className="flex items-center gap-2">
                    <span className="w-20 shrink-0 text-text-2">Recriar de</span>
                    <select
                      className="min-w-0 flex-1 rounded border border-border bg-bg-panel px-2 py-1 text-[12px]"
                      value={listId ?? ""}
                      onChange={(e) => {
                        const l = lists.find((x) => x.id === e.target.value);
                        setListId(e.target.value);
                        setPickPanes(new Set(l?.missing.map((m) => m.pane_id) ?? []));
                      }}
                    >
                      <option value="">Não recriar</option>
                      {lists.map((l) => (
                        <option key={l.id} value={l.id}>
                          {l.label} · {fmtWhen(l.saved_at)} · faltam {l.missing.length} de {l.total}
                        </option>
                      ))}
                    </select>
                  </label>
                  {list && (
                    <ul className="flex max-h-40 flex-col gap-0.5 overflow-auto rounded border border-border p-1">
                      {list.missing.map((m) => (
                        <li key={m.pane_id}>
                          <label className="flex items-center gap-2 rounded px-1 py-0.5 hover:bg-bg-hover">
                            <input type="checkbox" checked={pickPanes.has(m.pane_id)} onChange={() => toggle(pickPanes, m.pane_id, setPickPanes)} />
                            <span className="min-w-0 flex-1 truncate">{m.title || m.cwd || `#${m.pane_id}`}</span>
                            <span className="shrink-0 text-[11px] text-text-3">
                              {m.kind}
                              {m.distro ? ` · ${m.distro}` : ""}
                              {m.agent ? " · agente" : ""}
                            </span>
                          </label>
                        </li>
                      ))}
                    </ul>
                  )}
                </>
              )}
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 text-text-2">{restoreSummary(pickedTabs, pickedPanes, recreate)}</span>
                <button type="button" className={BTN_MAIN} disabled={readOnly || busy || (pickedTabs === 0 && recreate === 0)} onClick={restoreAll}>
                  {busy ? "Restaurando…" : "Restaurar"}
                </button>
              </div>
            </div>
          )}
        </Section>

        <Section icon={<Layers size={15} />} title="Terminais do host fora das abas">
          {loose.length === 0 ? (
            <div className="text-text-2">Todos os terminais do host já estão em alguma aba.</div>
          ) : (
            <div className="flex flex-col gap-2">
              <div>
                {loose.length} {loose.length === 1 ? "terminal está" : "terminais estão"} no host sem aba.
              </div>
              <div className="flex flex-wrap gap-2">
                <button type="button" className={BTN} disabled={readOnly} onClick={() => openTheLoose("one")}>
                  <span className="flex items-center gap-1">
                    <TerminalSquare size={14} /> Abrir os {loose.length} numa aba
                  </span>
                </button>
                <button type="button" className={BTN} disabled={readOnly} onClick={() => openTheLoose("folder")}>
                  <span className="flex items-center gap-1">
                    <FolderTree size={14} /> Uma aba por pasta
                  </span>
                </button>
              </div>
              <div className="text-[11px] text-text-3">Até {L.MAX_LEAVES_PER_TAB} terminais por aba; o que passar disso vai para a aba seguinte.</div>
            </div>
          )}
        </Section>

        <Section icon={<TerminalSquare size={15} />} title="Resumo">
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
            <Stat k="Terminais no host">
              {counts.total} ({counts.windows} Windows, {counts.wsl} WSL{counts.other > 0 ? `, ${counts.other} outros` : ""})
            </Stat>
            <Stat k="Agentes">
              {ag.running} rodando, {ag.waiting} esperando você
            </Stat>
            {st?.procs ? (
              <Stat k="Windows">
                {st.procs} processos, {st.consoles ?? 0} consoles
              </Stat>
            ) : null}
            <Stat k="Host no ar">
              {fmtUptime(st?.uptime_sec)}
              {st?.host_started ? ` (desde ${fmtWhen(st.host_started)})` : ""}
            </Stat>
            <Stat k="Última restauração">
              {st?.last_restore
                ? `${fmtWhen(st.last_restore.at)}: ${st.last_restore.recreated} de ${st.last_restore.total} recriados` +
                  (st.last_restore.failed ? `, ${st.last_restore.failed} falharam` : "") +
                  (st.last_restore.pending ? `, ${st.last_restore.pending} aguardando a pasta` : "")
                : "nenhuma neste host"}
              {st?.restoring ? " · uma restauração está em andamento" : ""}
            </Stat>
          </dl>
        </Section>

        <Section icon={<History size={15} />} title="Registro da restauração">
          {!st || st.restore_log.length === 0 ? (
            <div className="text-text-2">Nada registrado.</div>
          ) : (
            <ul className="flex flex-col gap-0.5 font-mono text-[11px] text-text-2">
              {st.restore_log
                .slice()
                .reverse()
                .map((l, i) => (
                  <li key={i} className="truncate" title={l.text}>
                    <span className="text-text-3">{fmtWhen(l.at)}</span> {l.text}
                  </li>
                ))}
            </ul>
          )}
        </Section>
      </div>
    </div>
  );
}

function Section({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <section className="bt-settings-panel flex min-w-0 flex-col gap-2 !p-3">
      <div className="bt-settings-label flex items-center gap-1.5 !mx-0 !mb-0">
        {icon}
        {title}
      </div>
      {children}
    </section>
  );
}

function Stat({ k, children }: { k: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-text-2">{k}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  );
}

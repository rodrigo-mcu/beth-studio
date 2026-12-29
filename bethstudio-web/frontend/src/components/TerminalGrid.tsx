import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AppWindow, Bot, Columns2, Eye, FolderOpen, LayoutGrid, Loader2, Network, Search, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo } from "@/lib/types";
import type { Layout } from "@/lib/layout";
import { canOpen, fetchGroups, groupAction, groupsError, pollEvery, resumeLabel, type AgentGroup, type GroupRequest } from "@/lib/agentGroups";
import { awayMembers, inGroup, tagGroups, buildCards, gridBadge, onScreenPanes, facetKindChips, facetStateCounts, filterCards, previewLines, toggleChip, type GridCard, type GridFilter, type GridKind } from "@/lib/termGrid";
import { AgentBadge, KindIcon } from "./KindIcon";
import { cn } from "@/lib/utils";
import { SettingsBtn, SettingsSwitch } from "./settings/SettingsUI";
import { QuotaResumeChip } from "./QuotaResumeChip";

interface Props {
  conn: Connection;
  panes: PaneInfo[];
  layout: Layout;
  /** ordem dos grupos da barra lateral (Configurações). A grade não grava o filtro dela. */
  kindOrder?: string[] | null;
  /** algo cobre o palco (página inicial): nenhum terminal está na tela */
  stageHidden?: boolean;
  onOpen: (c: GridCard) => void;
  onOpenBeside: (c: GridCard) => void;
  onClose: () => void;
  /** abre "Continuar agentes parados pelo limite" */
  onLimit?: () => void;
  /** abre o mapa do grupo; ausente = sem grupos de agentes aqui (celular, só leitura) */
  onMap?: (group: string) => void;
}

const REFRESH_MS = 3000;

const FILTERS: { id: GridFilter; label: string; hint: string }[] = [
  { id: "all", label: "Todos", hint: "Todos os terminais" },
  { id: "tab", label: "Em abas", hint: "Terminais que estão numa aba aberta" },
  { id: "hidden", label: "Sem aba", hint: "Em abas fechadas ou fora de qualquer aba (continuam rodando)" },
  { id: "gone", label: "Encerrados", hint: "Terminais que terminaram e ainda aparecem numa aba" },
];

/** Popup com todos os terminais em grade: print da tela, nome, tipo, pasta e aba, com busca. */
const chipFocus = "focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent";

export function TerminalGrid({ conn, panes, layout, kindOrder, stageHidden, onOpen, onOpenBeside, onClose, onLimit, onMap }: Props) {
  // grupos de agentes: um pedido ao abrir; só quem tem grupo é consultado de novo
  const [groups, setGroups] = useState<AgentGroup[]>([]);
  const [group, setGroup] = useState("");
  const [busy, setBusy] = useState(false);
  const [groupErr, setGroupErr] = useState("");
  const groupsOn = !!onMap;
  const loadGroups = useCallback(
    () =>
      fetchGroups(conn)
        .then((g) => setGroups((old) => (JSON.stringify(old) === JSON.stringify(g) ? old : g)))
        .catch(() => undefined),
    [conn],
  );
  useEffect(() => {
    if (groupsOn) void loadGroups();
  }, [groupsOn, loadGroups]);
  const every = groups.length ? pollEvery(groups) : 0;
  useEffect(() => {
    if (!every) return;
    const t = window.setInterval(() => !document.hidden && void loadGroups(), every);
    return () => window.clearInterval(t);
  }, [every, loadGroups]);
  const picked = groups.find((g) => g.id === group);
  const groupDo = (body: GroupRequest) => {
    setBusy(true);
    setGroupErr("");
    groupAction(conn, "abrir", body)
      .then(loadGroups)
      .catch((e: unknown) => setGroupErr(groupsError(e)))
      .finally(() => setBusy(false));
  };

  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<GridFilter>("all");
  const [kind, setKind] = useState<GridKind>("all");
  const [withScreen, setWithScreen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [shots, setShots] = useState<Map<number, string>>(new Map());
  const inputRef = useRef<HTMLInputElement>(null);
  useEffect(() => inputRef.current?.focus(), []);

  useEffect(() => {
    let stop = false;
    const load = () => {
      setLoading(true);
      conn
        .api<{ panes: Record<string, string> }>("/api/content", { pane_ids: [] })
        .then((r) => {
          if (stop) return;
          const m = new Map<number, string>();
          for (const [k, v] of Object.entries(r.panes)) m.set(Number(k), v);
          setShots(m);
        })
        .catch(() => undefined)
        .finally(() => !stop && setLoading(false));
    };
    load();
    const iv = window.setInterval(load, REFRESH_MS);
    return () => {
      stop = true;
      window.clearInterval(iv);
    };
  }, [conn]);

  const all = useMemo(() => tagGroups(buildCards(panes, layout, onScreenPanes(layout, stageHidden)), groups), [panes, layout, stageHidden, groups]);
  const cards = useMemo(() => inGroup(all, picked?.id ?? ""), [all, picked?.id]);
  const screens = useMemo(() => {
    const m = new Map(shots);
    for (const c of all) {
      const live = conn.lastScreenText(c.pane);
      if (live) m.set(c.pane, live);
    }
    return m;
  }, [shots, all, conn]);
  const counts = useMemo(() => facetStateCounts(cards, kind, query, screens, withScreen), [cards, kind, query, screens, withScreen]);
  const kindChips = useMemo(() => facetKindChips(cards, filter, query, screens, withScreen, kindOrder, kind), [cards, filter, query, screens, withScreen, kindOrder, kind]);
  const shown = useMemo(() => filterCards(cards, filter, query, screens, withScreen, kind), [cards, filter, query, screens, withScreen, kind]);
  const away = picked ? awayMembers(picked, filter, kind, query) : [];
  const clearFilters = () => {
    setGroup("");
    setQuery("");
    setFilter("all");
    setKind("all");
  };

  return (
    <div className="bt-modal fixed inset-0 z-[80] flex items-start justify-center bg-black/50 pt-[4vh] backdrop-blur-xl" onMouseDown={onClose}>
      <div
        className="bt-sheet bt-dialog flex h-[min(88vh,920px)] w-[min(1100px,96vw)] flex-col overflow-hidden"
        role="dialog"
        aria-modal="true"
        aria-label="Todos os terminais"
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
          if (e.key === "Enter" && shown[0] && (e.target as Element).tagName === "INPUT") onOpen(shown[0]);
        }}
      >
        <div className="bt-sheet__chrome">
          <LayoutGrid size={16} className="text-accent-text" />
          <div className="bt-sheet__title">Todos os terminais</div>
          <button type="button" className="bt-sheet__close" title="Fechar (Esc)" aria-label="Fechar" onClick={onClose}>
            <X size={15} />
          </button>
        </div>

        <div className="flex shrink-0 flex-col gap-3 border-b border-border/70 bg-bg-card px-4 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex min-w-[220px] flex-1 items-center gap-1.5 bt-field bg-bg-term px-2.5 focus-within:border-accent">
              <Search size={14} className="shrink-0 text-text-3" />
              <input
                ref={inputRef}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={groups.length ? "Buscar por nome, pasta, tipo, aba, grupo ou #número…" : "Buscar por nome, pasta, tipo, aba ou #número…"}
                className="h-9 min-w-0 flex-1 bg-transparent text-[13px] text-text-1 outline-none placeholder:text-text-3"
              />
              {loading && <Loader2 size={13} className="shrink-0 animate-spin text-text-3" />}
              {query && (
                <button type="button" className={cn("shrink-0 rounded p-0.5 text-text-3 hover:text-text-1", chipFocus)} title="Limpar busca" onClick={() => setQuery("")}>
                  <X size={14} />
                </button>
              )}
            </div>
            <label className="flex cursor-pointer select-none items-center gap-2 text-[12px] text-text-2" title="A busca também olha o texto que está na tela de cada terminal">
              <SettingsSwitch on={withScreen} onChange={setWithScreen} label="Buscar também na tela" />
              Buscar também na tela
            </label>
            {onLimit && (
              <SettingsBtn title="Continuar os Claudes que pararam porque o limite de uso acabou" onClick={onLimit}>
                Continuar parados pelo limite…
              </SettingsBtn>
            )}
          </div>

          <div className="bt-term-grid-seg" role="group" aria-label="Estado do terminal">
            {FILTERS.map((f) => (
              <button
                key={f.id}
                type="button"
                title={f.hint}
                aria-pressed={filter === f.id}
                onClick={() => setFilter(toggleChip(filter, f.id, "all"))}
                className={cn("bt-term-grid-seg__btn", chipFocus, filter === f.id && "bt-term-grid-seg__btn--on")}
              >
                {f.label}
                <span className="bt-term-grid-seg__n">{counts[f.id]}</span>
              </button>
            ))}
          </div>

          {all.length + groups.length > 0 && (
            <div className={cn("flex flex-wrap items-center gap-1.5", groups.length > 0 && "max-h-[68px] overflow-y-auto p-0.5")} role="group" aria-label={groups.length ? "Tipo de terminal e grupo" : "Tipo de terminal"}>
              {kindChips.map((chip) => (
                <button
                  key={chip.id}
                  type="button"
                  aria-pressed={kind === chip.id}
                  title={chip.id === "all" ? "Todos os tipos" : `Mostrar ${chip.label} (clique de novo para tirar)`}
                  onClick={() => setKind(toggleChip(kind, chip.id, "all"))}
                  className={cn(
                    "inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-[12px]",
                    chipFocus,
                    kind === chip.id ? "bg-accent-soft font-medium text-text-1 ring-1 ring-accent/40" : "text-text-2 hover:bg-bg-hover hover:text-text-1",
                  )}
                >
                  {chip.id === "agent" && <Bot size={12} aria-hidden="true" />}
                  {chip.label}
                  <span className={cn("tabular-nums text-[11px]", kind === chip.id ? "text-text-2" : "text-text-3")}>{chip.count}</span>
                </button>
              ))}
              {groups.length > 0 && <span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />}
              {groups.map((g) => {
                const on = picked?.id === g.id;
                const n = filterCards(inGroup(all, g.id), filter, query, screens, withScreen, kind).length + awayMembers(g, filter, kind, query).length;
                return (
                  <button
                    key={g.id}
                    type="button"
                    aria-pressed={on}
                    title={on ? `Grupo ${g.name} (clique de novo para tirar)` : `Mostrar só o grupo ${g.name}`}
                    onClick={() => (setGroupErr(""), setGroup(toggleChip(group, g.id, "")))}
                    className={cn("inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-[12px]", chipFocus, on ? "bg-accent-soft font-medium text-text-1 ring-1 ring-accent/40" : "text-text-2 hover:bg-bg-hover hover:text-text-1")}
                  >
                    <Network size={12} className="shrink-0" aria-hidden="true" />
                    <span className="max-w-[180px] truncate">{g.name}</span>
                    <span className={cn("tabular-nums text-[11px]", on ? "text-text-2" : "text-text-3")}>{n}</span>
                  </button>
                );
              })}
            </div>
          )}
          {/* fora da fileira que rola: com muitos grupos, os botões continuam à vista */}
          {picked && (
            <div className="flex justify-end gap-1.5">
              <SettingsBtn onClick={() => onMap?.(picked.id)}>Abrir mapa</SettingsBtn>
              {picked.members.some(canOpen) && (
                <SettingsBtn tone="accent" disabled={busy} onClick={() => groupDo({ group: picked.id })}>
                  Abrir grupo
                </SettingsBtn>
              )}
            </div>
          )}
        </div>

        <div className="bt-sheet__body !pt-3">
          {groupErr && (
            <p role="alert" className="mb-2 text-[12px] text-status-err">
              {groupErr}
            </p>
          )}
          {shown.length === 0 && away.length > 0 ? null : shown.length === 0 ? (
            <div className="px-3 py-14 text-center text-[13px] text-text-2">
              {cards.length === 0 ? (
                "Nenhum terminal aberto."
              ) : (
                <>
                  <p>Nenhum terminal encontrado.</p>
                  <div className="mt-3 flex justify-center">
                    <SettingsBtn onClick={clearFilters}>Limpar filtros</SettingsBtn>
                  </div>
                </>
              )}
            </div>
          ) : (
            <ul className="grid grid-cols-[repeat(auto-fill,minmax(248px,1fr))] gap-3">
              {shown.map((c, i) => (
                <Card key={`${c.state}-${c.pane}-${i}`} c={c} lines={previewLines(screens.get(c.pane))} first={!!query.trim() && i === 0} onOpen={onOpen} onBeside={onOpenBeside} onGroup={setGroup} />
              ))}
            </ul>
          )}
          {picked && away.length > 0 && (
            <section aria-label="Agentes fechados do grupo" className={shown.length ? "mt-4" : undefined}>
              <h3 className="mb-2 text-[12px] font-semibold text-text-2">Sem terminal ({away.length})</h3>
              <ul className="grid grid-cols-[repeat(auto-fill,minmax(248px,1fr))] gap-3">
                {away.map((m) => (
                  <li key={m.id} className="flex items-center gap-2 rounded-lg border border-dashed border-border-strong px-2.5 py-2">
                    <span className="min-w-0 flex-1 truncate text-[13px] text-text-1" title={m.name}>
                      {m.name}
                    </span>
                    <SettingsBtn disabled={busy || !canOpen(m)} title={m.note} onClick={() => groupDo({ group: picked.id, members: [m.id], force: !!m.can_force })}>
                      {resumeLabel(m)}
                    </SettingsBtn>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </div>
    </div>
  );
}

function Card({ c, lines, first, onOpen, onBeside, onGroup }: { c: GridCard; lines: string[]; first: boolean; onOpen: (c: GridCard) => void; onBeside: (c: GridCard) => void; onGroup: (id: string) => void }) {
  const gone = c.state === "gone";
  return (
    <li>
      <div
        role="button"
        tabIndex={0}
        onClick={() => onOpen(c)}
        onKeyDown={(e) => e.key === "Enter" && onOpen(c)}
        title={
          gone
            ? "Terminal encerrado: leva até a aba dele"
            : c.state === "closed"
              ? "Reabre a aba fechada com este terminal"
              : c.state === "loose"
                ? "Abre numa aba nova"
                : "Vai até este terminal"
        }
        className={cn(
          "group flex cursor-pointer flex-col overflow-hidden bt-term-grid-card",
          first && "bt-term-grid-card--focus",
          gone && "opacity-60",
        )}
      >
        <div className="h-[104px] overflow-hidden bg-bg-term px-2.5 py-2 font-mono text-[10px] leading-[13px] text-text-2">
          {lines.length ? (
            lines.map((l, i) => (
              <div key={i} className="truncate whitespace-pre">
                {l}
              </div>
            ))
          ) : (
            <div className="flex h-full items-center justify-center font-sans text-[11px] text-text-3">{gone ? "encerrado" : "sem texto na tela"}</div>
          )}
        </div>
        <div className="flex items-start gap-2 border-t border-border/70 px-2.5 py-2">
          {c.info && <KindIcon pane={c.info} size={14} className="mt-0.5" />}
          <div className="min-w-0 flex-1">
            <div className={cn("flex items-center gap-1 text-[13px] text-text-1", gone && "line-through decoration-text-3")}>
              <span className="truncate font-medium">{c.title}</span>
              {(c.info?.agent_name || c.info?.agent) && <AgentBadge name={c.info?.agent_name} />}
              <span className="ml-auto flex shrink-0 items-center gap-1">
                {gridBadge(c) === "Na tela" && (
                  <span className="inline-flex items-center gap-0.5 rounded-full bg-accent-soft px-1.5 text-[10px] leading-4 text-accent-text" title="Este terminal está na tela agora (aba ativa)">
                    <Eye size={10} aria-hidden="true" />
                    Na tela
                  </span>
                )}
                {gridBadge(c) === "Em aba" && (
                  <span className="inline-flex items-center gap-0.5 rounded-full bg-status-ok/15 px-1.5 text-[10px] leading-4 text-status-ok" title="Este terminal está numa aba aberta da barra de abas">
                    <AppWindow size={10} aria-hidden="true" />
                    Em aba
                  </span>
                )}
                <QuotaResumeChip pane={c.pane} />
                <span className="text-[10px] tabular-nums text-text-3">#{c.pane}</span>
              </span>
            </div>
            {c.path && (
              <div className="mt-0.5 flex items-center gap-1 truncate text-[11px] text-text-2" title={c.path}>
                <FolderOpen size={11} className="shrink-0 text-text-3" />
                <span className="truncate">{c.path}</span>
              </div>
            )}
            <div className="mt-0.5 flex items-center gap-1 text-[11px] text-text-3">
              <span className="min-w-0 flex-1 truncate">
                {c.kindLabel && <>{c.kindLabel} · </>}
                {c.where}
              </span>
              {c.group && (
                <button
                  type="button"
                  className={cn("inline-flex max-w-[45%] shrink-0 items-center gap-0.5 rounded-full bg-bg-hover px-1.5 text-[10px] leading-4 text-text-2 hover:text-text-1", chipFocus)}
                  title={`Mostrar só o grupo ${c.group.name}`}
                  onClick={(e) => (e.stopPropagation(), onGroup(c.group!.id))}
                  onKeyDown={(e) => e.stopPropagation()}
                >
                  <Network size={9} className="shrink-0" aria-hidden="true" />
                  <span className="truncate">{c.group.name}</span>
                </button>
              )}
            </div>
          </div>
          {!gone && (
            <button
              type="button"
              className="shrink-0 rounded-lg p-1.5 text-text-3 opacity-0 hover:bg-bg-hover hover:text-text-1 group-hover:opacity-100 group-focus-within:opacity-100"
              title="Abrir ao lado do terminal em foco"
              onClick={(e) => {
                e.stopPropagation();
                onBeside(c);
              }}
            >
              <Columns2 size={14} />
            </button>
          )}
        </div>
      </div>
    </li>
  );
}

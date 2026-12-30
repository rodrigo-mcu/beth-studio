import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { ChevronRight, FolderOpen, Loader2, Lock, Network, Plus, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  agentsText,
  bridgeMark,
  canOpen,
  coordinatorChoices,
  escStack,
  findAgents,
  folderName,
  fetchGroups,
  fetchNewPlaces,
  fetchOpenAgents,
  groupAction,
  groupCounts,
  groupDrawing,
  groupsError,
  groupSummary,
  guestChoices,
  nameInGroup,
  openNewAgent,
  pickedFolder,
  pollEvery,
  shortPath,
  stateHelp,
  stateText,
  stateTone,
  trapTab,
  type AgentGroup,
  type GroupAction,
  type GroupMember,
  type GroupRequest,
  type NewPlace,
  type OpenAgent,
  type StateTone,
} from "@/lib/agentGroups";
import { explorerStart } from "@/lib/agents";
import { cn } from "@/lib/utils";
import { AgentMap } from "./AgentMap";
import { LostAgents } from "./LostAgents";
import { AppSheet, SettingsBtn, SettingsHint, SettingsSwitch } from "./settings/SettingsUI";

const TONE: Record<StateTone, string> = {
  ok: "text-status-ok",
  warn: "text-status-warn",
  err: "text-status-err",
  busy: "text-status-busy",
  quiet: "text-text-2",
  open: "text-accent-text",
  off: "text-text-2", // text-3 não chega a 4,5:1; "fechado" se distingue pela marca tracejada
};

const FIELD = "w-full rounded-lg border border-border bg-bg-term px-2.5 py-1.5 text-[13px] text-text-1 outline-none focus:border-accent";

type Failure = { where: string; text: string } | null;

/** O erro aparece junto de onde a ação aconteceu; e o Esc fecha de dentro para fora. */
const Screen = createContext<{ fail: Failure; clearFail: () => void; esc: ReturnType<typeof escStack> }>({ fail: null, clearFail: () => {}, esc: escStack() });

function ActionError({ where }: { where: string }) {
  const { fail } = useContext(Screen);
  const ref = useRef<HTMLDivElement>(null);
  const text = fail?.where === where ? fail.text : "";
  // com chaves: no Chromium novo scrollIntoView devolve uma Promise, que o React chamaria como limpeza
  useEffect(() => {
    ref.current?.scrollIntoView({ block: "nearest" });
  }, [text]);
  if (!text) return null;
  return (
    <div ref={ref} role="alert" className="rounded-lg bg-status-err/15 px-2.5 py-2 text-[12px] text-text-1">
      {text}
    </div>
  );
}

/** Enquanto `open`, o Esc chama `close` em vez de fechar a janela. */
function useEscLayer(open: boolean, close: () => void) {
  const { esc } = useContext(Screen);
  const latest = useRef(close);
  latest.current = close;
  useEffect(() => (open ? esc.push(() => latest.current()) : undefined), [open, esc]);
}

function StateMark({ state, text }: { state: GroupMember["state"]; text: string }) {
  return (
    <span title={stateHelp(state)} className={cn("inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[12px] font-semibold", TONE[stateTone(state)])}>
      {state === "abrindo" ? (
        <Loader2 size={10} className="animate-spin" />
      ) : (
        <i className={cn("h-2 w-2", state === "fechado" ? "rounded-[2px] border border-dashed border-current" : "rounded-full bg-current")} />
      )}
      {text}
    </span>
  );
}

const placeText = (m: { cwd: string; side: string; distro?: string }) => (m.side === "wsl" ? `${m.cwd} · WSL${m.distro ? ` ${m.distro}` : ""}` : m.cwd);

/** Desenho pequeno de quem coordena quem. */
function GroupShape({ group }: { group: AgentGroup }) {
  const draw = groupDrawing(group);
  if (!draw) return null;
  const byId = new Map(group.members.map((m) => [m.id, m]));
  return (
    <svg viewBox={`0 0 ${draw.width} ${draw.height}`} className="block w-full shrink-0" style={{ height: draw.height }} role="img" aria-label="Quem coordena quem">
      {draw.lines.map((l) => (
        <path key={l.id} d={l.d} fill="none" className="text-text-3" stroke="currentColor" strokeOpacity={0.7} />
      ))}
      {draw.boxes.map((n) => {
        const m = byId.get(n.id)!;
        const closed = m.state === "fechado";
        return (
          <g key={n.id} className={TONE[stateTone(m.state)]}>
            <title>{`${m.name}: ${stateText(m.state)}`}</title>
            <rect
              x={n.x - draw.boxW / 2}
              y={n.y - draw.boxH / 2}
              width={draw.boxW}
              height={draw.boxH}
              rx={Math.min(4, draw.boxH / 3)}
              fill={closed ? "transparent" : "currentColor"}
              stroke={closed ? "currentColor" : "none"}
              strokeDasharray={closed ? "3 2" : undefined}
            />
          </g>
        );
      })}
    </svg>
  );
}

/** Escolher agentes abertos, para um grupo novo, um que já existe, ou para liberar de fora (guestsOf). */
function AgentPicker({
  conn,
  groups,
  group,
  guestsOf,
  picked,
  onPick,
  focusSearch,
}: {
  conn: Connection;
  groups: AgentGroup[];
  group?: string;
  guestsOf?: AgentGroup;
  picked: number[];
  onPick: (panes: number[]) => void;
  /** a busca aparece sempre, e já com o foco */
  focusSearch?: boolean;
}) {
  const [list, setList] = useState<OpenAgent[] | null>(null);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  useEscLayer(q !== "", () => setQ(""));
  useEffect(() => {
    fetchOpenAgents(conn)
      .then(setList)
      .catch((e: unknown) => setErr(groupsError(e)));
  }, [conn]);
  if (err)
    return (
      <div role="alert" className="text-status-err">
        {err}
      </div>
    );
  if (!list)
    return (
      <div className="flex items-center gap-2 text-text-2">
        <Loader2 size={13} className="animate-spin" /> Procurando os agentes abertos…
      </div>
    );
  const free = guestsOf ? guestChoices(guestsOf, list) : list.filter((a) => !group || a.group !== group);
  if (!free.length)
    return <SettingsHint className="!text-text-2">{list.length ? (guestsOf ? "Nenhum outro agente aberto para liberar." : "Todos os agentes abertos já estão neste grupo.") : group ? "Nenhum Claude aberto agora para adicionar." : "Nenhum Claude aberto agora. Abra os agentes nos terminais e volte aqui."}</SettingsHint>;
  const shown = findAgents(free, q);
  const chosen = free.filter((a) => picked.includes(a.pane)).length;
  return (
    <div>
      <div className="mb-1 flex items-baseline justify-between gap-2">
        <span className="font-semibold text-text-1">Escolha os agentes</span>
        {chosen > 0 && <span className="text-[12px] text-text-2">{chosen === 1 ? "1 escolhido" : `${chosen} escolhidos`}</span>}
      </div>
      {(focusSearch || free.length > 5) && (
        <input
          autoFocus={focusSearch}
          className={cn(FIELD, "mb-1.5")}
          value={q}
          placeholder="Buscar agente por nome ou pasta"
          aria-label="Buscar agente por nome ou pasta"
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.preventDefault(); // não cria o grupo no meio da busca
          }}
        />
      )}
      {!shown.length && <p className="px-2 py-1 text-text-2">Nenhum agente com “{q.trim()}”.</p>}
    <ul className="max-h-[38vh] space-y-1 overflow-y-auto">
      {shown.map((a) => {
        const from = a.group ? groups.find((g) => g.id === a.group)?.name : "";
        return (
          <li key={a.pane}>
            <label className="flex cursor-pointer items-start gap-2 rounded-lg px-2 py-1 hover:bg-bg-hover">
              <input
                type="checkbox"
                className="mt-1 shrink-0"
                checked={picked.includes(a.pane)}
                onChange={(e) => onPick(e.target.checked ? [...picked, a.pane] : picked.filter((p) => p !== a.pane))}
              />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-text-1" title={a.name}>
                  {a.name}
                </span>
                <span className="block truncate text-[11px] text-text-2" title={placeText(a)}>
                  {placeText({ ...a, cwd: shortPath(a.cwd) })}
                </span>
                {from && !guestsOf && <span className="block text-[11px] text-status-warn">Está em “{from}”. Se entrar aqui, sai de lá.</span>}
                {from && guestsOf && <span className="block text-[11px] text-text-2">Está em “{from}” e continua lá.</span>}
              </span>
            </label>
          </li>
        );
      })}
    </ul>
    </div>
  );
}

type Act = (where: string, action: GroupAction, body: GroupRequest) => Promise<boolean>;
/** o terminal do agente novo abriu */
type Opened = (pane: number, name: string) => void;

/** "Abrir um agente novo": lado, pasta, nome e, se há mais de um, qual Claude. */
function NewAgentForm({ conn, group, onOpened, onFail, onBack }: { conn: Connection; group: AgentGroup; onOpened: Opened; onFail: (text: string) => void; onBack: () => void }) {
  const { clearFail } = useContext(Screen);
  const [places, setPlaces] = useState<NewPlace[] | null>(null);
  const [err, setErr] = useState("");
  const [placeId, setPlaceId] = useState("");
  const [cwd, setCwd] = useState("");
  const [name, setName] = useState("");
  const [claude, setClaude] = useState("");
  const [opening, setOpening] = useState(false);
  const [picking, setPicking] = useState(false);
  const folder = useRef<HTMLInputElement>(null);
  const choose = (p?: NewPlace) => {
    setPlaceId(p?.id ?? "");
    setCwd(p?.folder ?? "");
    setClaude(p?.claude ?? "");
  };
  useEffect(() => {
    let live = true;
    fetchNewPlaces(conn, group.id)
      .then((r) => {
        if (!live) return;
        setPlaces(r.places);
        choose(r.places.find((p) => p.id === r.place) ?? r.places[0]);
      })
      .catch((e: unknown) => live && setErr(groupsError(e)));
    return () => {
      live = false;
    };
  }, [conn, group.id]);
  const place = places?.find((p) => p.id === placeId);
  const auto = folderName(cwd);
  const repeated = nameInGroup(group, name.trim() || auto);
  const ready = !!place && !!cwd.trim() && !opening;
  const browse = () => {
    if (!place || picking) return;
    setPicking(true);
    clearFail();
    const initial = explorerStart(cwd);
    conn
      .api<{ picked: boolean; path?: string }>("/api/pick-folder", initial ? { initial } : {})
      .then((r) => r.picked && r.path && setCwd(pickedFolder(place, r.path)))
      .catch((e: unknown) => onFail(groupsError(e)))
      .finally(() => setPicking(false));
  };
  const open = () => {
    if (!place || !ready) return;
    setOpening(true);
    clearFail();
    // continua mesmo se a pessoa fechar o formulário: o terminal já foi pedido
    openNewAgent(conn, group.id, { place: place.id, cwd: cwd.trim(), name: name.trim(), claude })
      .then((r) => onOpened(r.pane, r.name))
      .catch((e: unknown) => {
        setOpening(false);
        onFail(groupsError(e));
        folder.current?.focus();
      });
  };
  const label = "block font-semibold text-text-1";
  return (
    <form
      className="space-y-2.5"
      aria-label="Abrir um agente novo"
      onSubmit={(e) => {
        e.preventDefault();
        open();
      }}
    >
      <div className={label}>Abrir um agente novo</div>
      {err && (
        <div role="alert" className="text-status-err">
          {err}
        </div>
      )}
      {!places && !err && (
        <div className="flex items-center gap-2 text-text-2">
          <Loader2 size={13} className="animate-spin" /> Vendo onde dá para abrir…
        </div>
      )}
      {place && places && (
        <>
          {places.length > 1 && (
            <label className="block space-y-1">
              <span className={label}>Onde</span>
              <select className={FIELD} value={place.id} disabled={opening} onChange={(e) => choose(places.find((p) => p.id === e.target.value))}>
                {places.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.label}
                  </option>
                ))}
              </select>
            </label>
          )}
          <div className="space-y-1">
            <label className={label} htmlFor="novo-agente-pasta">
              Pasta
            </label>
            <div className="flex gap-2">
              <input
                id="novo-agente-pasta"
                ref={folder}
                autoFocus
                className={cn(FIELD, "min-w-0 flex-1")}
                value={cwd}
                maxLength={1024}
                readOnly={opening} // desligado, perderia o foco
                spellCheck={false}
                placeholder={place.side === "windows" ? "C:\\…" : "/home/…"}
                onChange={(e) => (clearFail(), setCwd(e.target.value))}
              />
              <SettingsBtn title="Escolher a pasta" disabled={picking || opening} onClick={browse}>
                {picking ? <Loader2 size={13} className="animate-spin" /> : <FolderOpen size={13} />}
                Procurar…
              </SettingsBtn>
            </div>
            {place.folders.some((f) => f !== cwd) && (
              <ul className="flex flex-wrap items-baseline gap-1 text-[12px] text-text-2" aria-label="Pastas do grupo e dos terminais abertos">
                <li>Sugestões:</li>
                {place.folders
                  .filter((f) => f !== cwd)
                  .map((f) => (
                    <li key={f} className="max-w-full">
                      <button type="button" title={f} disabled={opening} className="max-w-full truncate rounded-lg px-2 py-0.5 text-[12px] text-text-2 hover:bg-bg-hover hover:text-text-1" onClick={() => (clearFail(), setCwd(f))}>
                        {shortPath(f)}
                      </button>
                    </li>
                  ))}
              </ul>
            )}
          </div>
          <label className="block space-y-1">
            <span className={label}>
              Nome do agente <span className="font-normal text-text-2">(opcional)</span>
            </span>
            <input className={FIELD} value={name} maxLength={60} readOnly={opening} placeholder={auto} onChange={(e) => setName(e.target.value)} />
            {repeated && <span className="block text-[12px] text-status-warn">Já há “{name.trim() || auto}” neste grupo. Dê outro nome para não confundir.</span>}
          </label>
          {place.claudes.length > 1 && (
            <label className="block space-y-1">
              <span className={label}>Qual Claude</span>
              <select className={FIELD} value={claude} disabled={opening} onChange={(e) => setClaude(e.target.value)}>
                {place.claudes.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.label}
                  </option>
                ))}
              </select>
            </label>
          )}
        </>
      )}
      <ActionError where={`${group.id}:novo`} />
      <div className="flex justify-end gap-2">
        <SettingsBtn onClick={onBack}>Voltar</SettingsBtn>
        {/* Enter em qualquer campo abre: um botão de enviar, com o visual dos outros */}
        <button type="submit" className="bt-settings-btn bt-settings-btn--accent" disabled={!ready}>
          {opening && <Loader2 size={13} className="animate-spin" />}
          {opening ? "Abrindo…" : "Abrir"}
        </button>
      </div>
    </form>
  );
}

/** "Adicionar agentes", no cartão do grupo e no mapa dele (onCancel = o mapa, que abre por cima). */
function AddAgents({
  conn,
  groups,
  group,
  act,
  busy,
  picked,
  onPick,
  onAdded,
  onOpened,
  onFail,
  onCancel,
}: {
  conn: Connection;
  groups: AgentGroup[];
  group: string;
  act: Act;
  busy: boolean;
  picked: number[];
  onPick: (panes: number[]) => void;
  onAdded: () => void;
  onOpened: Opened;
  onFail: (text: string) => void;
  onCancel?: () => void;
}) {
  const { clearFail } = useContext(Screen);
  useEffect(() => clearFail, [clearFail]); // o erro some com o seletor
  const [fresh, setFresh] = useState(false); // "Abrir um agente novo"
  const freshBtn = useRef<HTMLSpanElement>(null);
  const back = () => {
    clearFail();
    setFresh(false);
  };
  useEscLayer(fresh, back);
  const wasFresh = useRef(false);
  useEffect(() => {
    if (!fresh && wasFresh.current) freshBtn.current?.querySelector("button")?.focus();
    wasFresh.current = fresh;
  }, [fresh]);
  const own = groups.find((g) => g.id === group);
  const add = (
    <SettingsBtn tone="accent" disabled={busy || !picked.length} onClick={() => void act(`${group}:add`, "adicionar", { group, panes: picked }).then((ok) => ok && onAdded())}>
      Adicionar{picked.length ? ` (${picked.length})` : ""}
    </SettingsBtn>
  );
  return (
    <>
    {fresh && own && <NewAgentForm conn={conn} group={own} onOpened={(pane, name) => (onOpened(pane, name), onAdded())} onFail={onFail} onBack={back} />}
    <div className={cn("space-y-2", fresh && "hidden")}>
      <span ref={freshBtn} className="block">
        <SettingsBtn onClick={() => (clearFail(), setFresh(true))}>
          <Plus size={13} /> Abrir um agente novo
        </SettingsBtn>
      </span>
      <AgentPicker conn={conn} groups={groups} group={group} picked={picked} onPick={onPick} focusSearch={!!onCancel} />
      {onCancel ? (
        <div className="flex justify-end gap-2">
          <SettingsBtn onClick={onCancel}>Cancelar</SettingsBtn>
          {add}
        </div>
      ) : (
        add
      )}
      <ActionError where={`${group}:add`} />
    </div>
    </>
  );
}

/** A escolha recomeça vazia cada vez que o mapa abre o seletor. */
function MapAddAgents(props: Omit<Parameters<typeof AddAgents>[0], "picked" | "onPick">) {
  const [picked, setPicked] = useState<number[]>([]);
  return <AddAgents {...props} picked={picked} onPick={setPicked} />;
}

function MemberRow({ group, m, act, busy, onGoToPane }: { group: AgentGroup; m: GroupMember; act: Act; busy: boolean; onGoToPane: (pane: number) => void }) {
  return (
    <li className="border-t border-border py-1.5 first:border-t-0">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-text-1" title={placeText(m)}>
          {m.name}
        </span>
        <StateMark state={m.state} text={stateText(m.state)} />
        {m.pane >= 0 ? (
          <SettingsBtn title={`Ir para o terminal #${m.pane}`} onClick={() => onGoToPane(m.pane)}>
            Ver
          </SettingsBtn>
        ) : (
          canOpen(m) && (
            <SettingsBtn disabled={busy} onClick={() => void act(m.id, "abrir", { group: group.id, members: [m.id], force: !!m.can_force })}>
              {m.can_force ? "Abrir mesmo assim" : m.state === "falhou" ? "Tentar de novo" : "Abrir"}
            </SettingsBtn>
          )
        )}
      </div>
      {m.note && <div className={cn("text-[12px]", m.state === "falhou" ? "text-status-err" : "text-text-2")}>{m.note}</div>}
      <ActionError where={m.id} />
    </li>
  );
}

/** "Ponte só dentro deste grupo" e, com ela ligada, quem de fora pode falar com ele. */
function GroupBridge({ conn, group, groups, act, busy }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean }) {
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const [picked, setPicked] = useState<number[]>([]);
  const guests = group.guests ?? [];
  const where = `${group.id}:ponte`;
  useEscLayer(picking, () => setPicking(false));
  const label = "Ponte só dentro deste grupo";
  return (
    <div className="space-y-1.5 border-t border-border pt-2.5">
      <div className="flex items-center justify-between gap-3">
        <span className="text-text-1">{label}</span>
        <SettingsSwitch on={!!group.bridge_only} label={label} disabled={busy} onChange={(on) => void act(where, "ponte", { group: group.id, on })} />
      </div>
      <SettingsHint className="!text-text-2">Os agentes deste grupo só trocam mensagens entre si. Desligado, qualquer agente fala com qualquer um.</SettingsHint>
      <ActionError where={where} />
      {group.bridge_only && (
        <>
          <button type="button" className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1" aria-expanded={open} onClick={() => setOpen(!open)}>
            <ChevronRight size={12} className={cn("transition-transform", open && "rotate-90")} /> Quem de fora pode falar com este grupo ({guests.length || "ninguém"})
          </button>
          {open && (
            <div className="space-y-2 pl-4">
              {guests.map((x) => (
                <div key={x.id} className="flex items-start gap-2 text-[12px]">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-text-1" title={placeText(x)}>
                      {x.name} {x.pane < 0 && <span className="text-[11px] text-text-2">(fechado)</span>}
                    </span>
                    {x.other && <span className="block text-[11px] text-status-warn">O grupo dele, “{x.other}”, também está fechado. Libere lá os agentes deste grupo que vão falar com ele.</span>}
                  </span>
                  <button
                    type="button"
                    className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
                    title="Não deixar mais falar com este grupo"
                    aria-label={`Bloquear ${x.name}`}
                    disabled={busy}
                    onClick={() => void act(where, "bloquear", { group: group.id, member: x.id })}
                  >
                    <X size={13} />
                  </button>
                </div>
              ))}
              {picking && <AgentPicker conn={conn} groups={groups} guestsOf={group} picked={picked} onPick={setPicked} />}
              <div className="flex gap-2">
                {picking && (
                  <SettingsBtn
                    tone="accent"
                    disabled={busy || !picked.length}
                    onClick={() =>
                      void act(where, "liberar", { group: group.id, panes: picked }).then((ok) => {
                        if (!ok) return;
                        setPicked([]);
                        setPicking(false);
                      })
                    }
                  >
                    Liberar{picked.length ? ` (${picked.length})` : ""}
                  </SettingsBtn>
                )}
                <SettingsBtn
                  onClick={() => {
                    setPicked([]);
                    setPicking(!picking);
                  }}
                >
                  {picking ? "Cancelar" : "Liberar um agente"}
                </SettingsBtn>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}

/** Uma linha de "Editar": nome, quem coordena e "tirar do grupo", com confirmação ali mesmo. */
function EditRow({ group, m, act, busy }: { group: AgentGroup; m: GroupMember; act: Act; busy: boolean }) {
  const [sure, setSure] = useState(false);
  useEscLayer(sure, () => setSure(false));
  const where = `${group.id}:${m.id}`;
  const boss = group.members.find((c) => c.id === m.coordinator);
  return (
    <div className="space-y-1 text-[12px]">
      <div className="flex items-start gap-2">
        <span className="min-w-0 flex-1 break-words text-text-1" title={m.name}>
          {m.name}
        </span>
        <button
          type="button"
          className="shrink-0 rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
          title="Tirar do grupo (o terminal continua aberto)"
          aria-label={`Tirar ${m.name} do grupo`}
          disabled={busy}
          onClick={() => setSure(true)}
        >
          <X size={13} />
        </button>
      </div>
      {group.members.length > 1 && (
        <select
          className="w-full min-w-0 rounded-lg border border-border bg-bg-term px-1.5 py-1 text-[12px] text-text-1"
          aria-label={`Quem coordena ${m.name}`}
          title={boss ? `Coordenado por ${boss.name}` : "Sem coordenador"}
          disabled={busy}
          value={m.coordinator ?? ""}
          onChange={(e) => void act(where, "coordenador", { group: group.id, member: m.id, coordinator: e.target.value })}
        >
          <option value="">sem coordenador</option>
          {coordinatorChoices(group, m.id).map((c) => (
            <option key={c.id} value={c.id}>
              coordenado por {c.name}
            </option>
          ))}
        </select>
      )}
      {sure && (
        <div className="flex flex-wrap items-center gap-2 rounded-lg bg-bg-hover px-2.5 py-2">
          <span className="min-w-0 flex-1 basis-40 text-text-1">Tirar do grupo? O terminal e a conversa continuam.</span>
          <SettingsBtn tone="danger" disabled={busy} onClick={() => void act(where, "remover", { group: group.id, member: m.id })}>
            Tirar
          </SettingsBtn>
          <SettingsBtn onClick={() => setSure(false)}>Cancelar</SettingsBtn>
        </div>
      )}
      <ActionError where={where} />
    </div>
  );
}

/** "Editar grupo": nome, quem coordena quem, tirar agentes, ponte só no grupo, apagar. */
function GroupEditor({ conn, group, groups, act, busy }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean }) {
  const [name, setName] = useState(group.name);
  const [sure, setSure] = useState(false);
  useEffect(() => setName(group.name), [group.name]);
  useEscLayer(sure, () => setSure(false));
  const rename = () => {
    if (name.trim() && name.trim() !== group.name) void act(`${group.id}:nome`, "renomear", { group: group.id, name });
  };
  return (
    <div className="space-y-2.5">
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          rename();
        }}
      >
        <input className={FIELD} value={name} maxLength={60} aria-label="Nome do grupo" title={name} onChange={(e) => setName(e.target.value)} />
        <SettingsBtn disabled={busy || !name.trim() || name.trim() === group.name} onClick={rename}>
          Renomear
        </SettingsBtn>
      </form>
      <ActionError where={`${group.id}:nome`} />
      {group.members.map((m) => (
        <EditRow key={m.id} group={group} m={m} act={act} busy={busy} />
      ))}
      <GroupBridge conn={conn} group={group} groups={groups} act={act} busy={busy} />
      <div className="flex flex-wrap items-center gap-2">
        {sure ? (
          <>
            <span className="text-[12px] text-text-2">Apagar “{group.name}”? Os terminais e as conversas ficam.</span>
            <SettingsBtn tone="danger" disabled={busy} onClick={() => void act(`${group.id}:apagar`, "apagar", { group: group.id })}>
              Apagar
            </SettingsBtn>
            <SettingsBtn onClick={() => setSure(false)}>Cancelar</SettingsBtn>
          </>
        ) : (
          <SettingsBtn onClick={() => setSure(true)}>Apagar grupo</SettingsBtn>
        )}
      </div>
      <ActionError where={`${group.id}:apagar`} />
    </div>
  );
}

function GroupCard({ conn, group, groups, act, busy, onGoToPane, onMap, onOpened, onFail }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean; onGoToPane: (pane: number) => void; onMap: () => void; onOpened: Opened; onFail: (text: string) => void }) {
  const s = groupSummary(group);
  const attention = s.opening || group.members.some((m) => m.state === "falhou");
  const [open, setOpen] = useState<boolean | null>(null); // null = decide sozinho
  const [panel, setPanel] = useState<"" | "add" | "edit">("");
  const [picked, setPicked] = useState<number[]>([]);
  const shown = open ?? (attention || !!group.pending?.some((m) => m.state === "abrindo"));
  const anyone = group.members.length + (group.pending?.length ?? 0) > 0;
  const { clearFail } = useContext(Screen);
  const toggle = (p: "add" | "edit") => {
    clearFail();
    setPanel(panel === p ? "" : p);
  };
  useEscLayer(panel !== "", () => setPanel(""));
  return (
    <article
      className={cn(
        "flex flex-col gap-3 rounded-xl border p-4",
        s.failed
          ? "border-status-err bg-bg-card ring-1 ring-status-err"
          : s.waiting
            ? "border-status-warn bg-bg-card ring-1 ring-status-warn"
            : s.allClosed
              ? "border-dashed border-border-strong"
              : "border-border bg-bg-card",
      )}
      aria-label={`Grupo ${group.name}`}
    >
      <div className="min-w-0">
        <h3 className="truncate text-[15px] font-semibold text-text-1" title={group.name}>
          {group.name}
        </h3>
        <div className="text-[12px] text-text-2">{group.members.length ? agentsText(group.members.length) : "Sem agentes"}</div>
        {bridgeMark(group) && (
          <div className="mt-0.5 flex items-center gap-1 text-[11px] text-text-2">
            <Lock size={11} /> {bridgeMark(group)}
          </div>
        )}
      </div>
      <GroupShape group={group} />
      {anyone && (
        <div className="flex flex-wrap gap-x-3.5 gap-y-1.5">
          {groupCounts({ ...group, members: [...group.members, ...(group.pending ?? [])] }).map((c) => (
            <StateMark key={c.state} state={c.state} text={c.text} />
          ))}
        </div>
      )}
      {s.callout && (
        <div
          role="status"
          className={cn("rounded-lg px-2.5 py-2 text-[12px]", s.opening ? "bg-bg-hover text-text-2" : s.failed ? "bg-status-err/15 text-text-1" : s.waiting ? "bg-status-warn/15 text-text-1" : "bg-bg-hover text-text-2")}
        >
          {s.callout}
        </div>
      )}
      {anyone && (
        <div>
          <button type="button" className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1" aria-expanded={shown} onClick={() => setOpen(!shown)}>
            <ChevronRight size={12} className={cn("transition-transform", shown && "rotate-90")} /> Agentes
          </button>
          {shown && (
            <ul className="mt-1">
              {group.members.map((m) => (
                <MemberRow key={m.id} group={group} m={m} act={act} busy={busy} onGoToPane={onGoToPane} />
              ))}
              {group.pending?.map((m) => (
                <li key={m.id} className="flex flex-wrap items-center gap-x-2 py-1.5 text-[12px]" title={stateHelp(m.state)}>
                  <StateMark state={m.state} text={stateText(m.state)} />
                  <span className="min-w-0 truncate text-text-1">{m.name}</span>
                  {m.state === "abrindo" && m.note && <span className="text-text-2">{m.note}</span>}
                  {group.members.some((x) => x.id === m.coordinator) && <span className="text-text-2">aberto por {group.members.find((x) => x.id === m.coordinator)!.name}</span>}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {panel === "add" && (
        <AddAgents
          conn={conn}
          groups={groups}
          group={group.id}
          act={act}
          busy={busy}
          picked={picked}
          onPick={setPicked}
          onAdded={() => {
            setPicked([]);
            setPanel("");
          }}
          onOpened={onOpened}
          onFail={onFail}
        />
      )}
      {panel === "edit" && <GroupEditor conn={conn} group={group} groups={groups} act={act} busy={busy} />}
      <div className="mt-auto space-y-2">
        <ActionError where={group.id} />
        {panel !== "add" && <ActionError where={`${group.id}:novo`} />}
        <LostAgents list={group.lost} onGoToPane={onGoToPane} />
        <div className="flex flex-wrap gap-2">
        {anyone && (
          <span className="contents" data-map={group.id}>
            <SettingsBtn tone={s.closed ? "neutral" : "accent"} title="Os agentes em tela cheia: o que cada um está fazendo, o uso de hoje e as mensagens entre eles" onClick={onMap}>
              Abrir mapa
            </SettingsBtn>
          </span>
        )}
        {group.members.length > 0 && (
          <SettingsBtn
            tone={s.closed ? "accent" : "neutral"}
            disabled={busy || !s.closed}
            title={s.closed ? undefined : s.opening ? "Abrindo…" : "Os agentes já estão abertos"}
            onClick={() => void act(group.id, "abrir", { group: group.id })}
          >
            Abrir grupo
          </SettingsBtn>
        )}
          <SettingsBtn onClick={() => toggle("add")}>{panel === "add" ? "Cancelar" : "Adicionar agentes"}</SettingsBtn>
          <SettingsBtn onClick={() => toggle("edit")}>{panel === "edit" ? "Pronto" : "Editar"}</SettingsBtn>
        </div>
      </div>
    </article>
  );
}

/**
 * "Grupos de agentes" (agent_groups.go). O Studio faz tudo no Go: fechar esta janela não
 * interrompe "Abrir grupo", e abrir de novo mostra o andamento.
 */
export function AgentGroups({ conn, initialMap, onGoToPane, hasChat, onKill, onOpened, onClose }: { conn: Connection; initialMap?: string; onGoToPane: (pane: number, view?: "chat" | "terminal") => void; hasChat: (pane: number) => boolean; onKill: (pane: number) => void; /** um agente novo abriu neste terminal: falta a aba dele */ onOpened: Opened; onClose: () => void }) {
  const [groups, setGroups] = useState<AgentGroup[] | null>(null);
  const [err, setErr] = useState(""); // falha ao ler os grupos
  const [fail, setFail] = useState<Failure>(null); // falha de uma ação
  const [esc] = useState(escStack);
  const root = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [picked, setPicked] = useState<number[]>([]);
  const [mapOf, setMapOf] = useState(initialMap ?? ""); // o grupo com o mapa aberto
  const seq = useRef(0); // a resposta atrasada de uma leitura não cobre a mais nova

  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const g = await fetchGroups(conn);
      if (n !== seq.current) return;
      setGroups(g);
      setErr("");
    } catch (e) {
      if (n === seq.current) setErr(groupsError(e));
    }
  }, [conn]);
  // com o mapa aberto, quem pergunta é ele (menos ao abrir já no mapa: falta saber o nome do grupo)
  useEffect(() => void ((mapOf && groups) || load()), [load, mapOf, groups === null]);
  const every = pollEvery(groups);
  useEffect(() => {
    if (mapOf) return;
    const t = window.setInterval(() => void load(), every);
    return () => window.clearInterval(t);
  }, [load, every, mapOf]);

  const act: Act = useCallback(
    async (where, action, body) => {
      setBusy(true);
      setFail(null);
      try {
        await groupAction(conn, action, body);
        await load();
        return true;
      } catch (e) {
        setFail({ where, text: groupsError(e) });
        return false;
      } finally {
        setBusy(false);
      }
    },
    [conn, load],
  );

  const empty = groups !== null && groups.length === 0;
  const form = creating || empty;
  const create = () =>
    void act("novo", "criar", { name, panes: picked }).then((ok) => {
      if (!ok) return;
      setCreating(false);
      setName("");
      setPicked([]);
    });
  const list = useMemo(() => groups ?? [], [groups]);
  const clearFail = useCallback(() => setFail(null), []);
  const failNew = (group: string) => (text: string) => setFail({ where: `${group}:novo`, text });
  const openedNew: Opened = (pane, name) => {
    onOpened(pane, name);
    void load();
  };
  const screen = useMemo(() => ({ fail, clearFail, esc }), [fail, clearFail, esc]);
  const cancelNew = () => {
    setFail(null);
    setCreating(false);
  };
  useEffect(() => (creating && !empty ? esc.push(() => setCreating(false)) : undefined), [creating, empty, esc]);

  const shownMap = mapOf ? groups?.find((g) => g.id === mapOf) : undefined;
  useEffect(() => (mapOf ? esc.push(() => setMapOf("")) : undefined), [mapOf, esc]);
  const wasMap = useRef("");
  const opener = useRef<HTMLElement | null>(null); // o foco de antes de esta tela abrir
  useEffect(() => {
    if (mapOf) wasMap.current = mapOf;
    else if (wasMap.current) {
      root.current?.querySelector<HTMLElement>(`[data-map="${CSS.escape(wasMap.current)}"] button`)?.focus();
      wasMap.current = "";
    }
  }, [mapOf]);

  // Foco, Esc e Tab só desta janela. No documento, porque o foco cai no <body> quando o
  // botão em que ele estava some da tela.
  useEffect(() => {
    const dialog = root.current?.closest<HTMLElement>('[role="dialog"]') ?? root.current?.querySelector<HTMLElement>('[role="dialog"]');
    if (!dialog) return;
    opener.current ??= document.activeElement as HTMLElement | null;
    const before = opener.current;
    dialog.tabIndex = -1;
    if (!dialog.contains(document.activeElement)) dialog.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" && e.key !== "Tab") return;
      const target = e.target as HTMLElement;
      const other = target.closest?.('[role="dialog"], [role="alertdialog"]');
      if (other && other !== dialog) return; // outra janela por cima cuida das próprias teclas
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (!esc.pop()) close.current();
        else dialog.focus();
        return;
      }
      const scope = dialog.querySelector<HTMLElement>("[data-tab-scope]") ?? dialog; // seletor aberto por cima
      const items = [...scope.querySelectorAll<HTMLElement>("button, input, select, textarea, summary, [tabindex]")].filter(
        (el) => el.tabIndex >= 0 && !(el as HTMLButtonElement).disabled && el.getClientRects().length > 0,
      );
      const to = trapTab(items.length, items.indexOf(document.activeElement as HTMLElement), e.shiftKey);
      e.stopPropagation();
      if (to === null) return;
      e.preventDefault();
      items[to].focus();
    };
    document.addEventListener("keydown", onKey, true);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      if (before?.isConnected) before.focus();
    };
  }, [esc, shownMap?.id]); // o mapa é outra janela, no lugar desta

  if (shownMap)
    return (
      <Screen.Provider value={screen}>
      <div ref={root} className="contents">
        <AgentMap
          key={shownMap.id}
          conn={conn}
          group={shownMap}
          busy={busy}
          error={fail}
          act={act}
          esc={esc}
          onBack={() => setMapOf("")}
          onClose={onClose}
          onGoToPane={onGoToPane}
          hasChat={hasChat}
          onKill={onKill}
          renderAdd={(cancel, added) => <MapAddAgents conn={conn} groups={list} group={shownMap.id} act={act} busy={busy} onCancel={cancel} onAdded={added} onOpened={openedNew} onFail={failNew(shownMap.id)} />}
        />
      </div>
      </Screen.Provider>
    );
  return (
    <Screen.Provider value={screen}>
    <AppSheet
      title="Grupos de agentes"
      icon={<Network size={15} className="text-accent-text" />}
      width="xl"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-end gap-2">
          {creating && !empty && <SettingsBtn onClick={cancelNew}>Cancelar</SettingsBtn>}
          {form ? (
            <SettingsBtn tone="accent" disabled={busy || !name.trim()} onClick={create}>
              Criar grupo
            </SettingsBtn>
          ) : (
            <SettingsBtn disabled={!groups} onClick={() => setCreating(true)}>
              <span className="inline-flex items-center gap-1">
                <Plus size={13} /> Novo grupo
              </span>
            </SettingsBtn>
          )}
        </div>
      }
    >
      <div ref={root} className="space-y-3 text-[13px]">
        {err && (
          <div role="alert" className="text-status-err">
            {err}
          </div>
        )}
        {groups === null && !err && (
          <div className="flex items-center gap-2 text-text-2">
            <Loader2 size={13} className="animate-spin" /> Lendo os grupos…
          </div>
        )}
        {form && (
          <form
            className="space-y-2.5"
            onSubmit={(e) => {
              e.preventDefault();
              if (name.trim() && !busy) create();
            }}
          >
            <SettingsHint className="!text-text-2">
              Um grupo reúne os agentes que trabalham juntos. Depois de reiniciar o PC, um clique em “Abrir grupo” reabre cada um na pasta dele e na mesma conversa. Por enquanto, só o Claude Code.
            </SettingsHint>
            <label className="block space-y-1">
              <span className="block font-semibold text-text-1">Nome do grupo</span>
              <input autoFocus className={FIELD} value={name} maxLength={60} placeholder="Ex.: Administrativo" onChange={(e) => setName(e.target.value)} />
            </label>
            <ActionError where="novo" />
            <AgentPicker conn={conn} groups={list} picked={picked} onPick={setPicked} />
          </form>
        )}
        {!form && !empty && groups !== null && (
          <header>
            <h2 className="text-[20px] font-bold tracking-tight text-text-1">Seus grupos</h2>
            <p className="text-text-2">Cada grupo reúne os terminais de agentes que trabalham juntos.</p>
          </header>
        )}
        {!form && (
          <div className="grid items-start gap-3.5 [grid-template-columns:repeat(auto-fill,minmax(min(310px,100%),1fr))]">
            {list.map((g) => (
              <GroupCard key={g.id} conn={conn} group={g} groups={list} act={act} busy={busy} onGoToPane={onGoToPane} onMap={() => { setFail(null); setMapOf(g.id); }} onOpened={openedNew} onFail={failNew(g.id)} />
            ))}
          </div>
        )}
      </div>
    </AppSheet>
    </Screen.Provider>
  );
}

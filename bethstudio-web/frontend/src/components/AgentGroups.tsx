import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronRight, Loader2, Lock, Network, Plus, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  agentsText,
  bridgeMark,
  canOpen,
  coordinatorChoices,
  fetchGroups,
  fetchOpenAgents,
  groupAction,
  groupCounts,
  groupsError,
  groupSummary,
  groupTree,
  guestChoices,
  pollEvery,
  stateText,
  stateTone,
  type AgentGroup,
  type GroupAction,
  type GroupMember,
  type GroupRequest,
  type OpenAgent,
  type StateTone,
} from "@/lib/agentGroups";
import { cn } from "@/lib/utils";
import { AppSheet, SettingsBtn, SettingsHint, SettingsSwitch } from "./settings/SettingsUI";

const TONE: Record<StateTone, string> = {
  ok: "text-status-ok",
  warn: "text-status-warn",
  err: "text-status-err",
  busy: "text-status-busy",
  quiet: "text-text-2",
  off: "text-text-3",
};

const FIELD = "w-full rounded-lg border border-border bg-bg-term px-2.5 py-1.5 text-[13px] text-text-1 outline-none focus:border-accent";

function StateMark({ state, text }: { state: GroupMember["state"]; text: string }) {
  return (
    <span className={cn("inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[12px] font-semibold", TONE[stateTone(state)])}>
      {state === "abrindo" ? (
        <Loader2 size={10} className="animate-spin" />
      ) : (
        <i className={cn("h-2 w-2 rounded-full", state === "fechado" ? "border-[1.5px] border-current" : "bg-current")} />
      )}
      {text}
    </span>
  );
}

const placeText = (m: { cwd: string; side: string; distro?: string }) => (m.side === "wsl" ? `${m.cwd} · WSL${m.distro ? ` ${m.distro}` : ""}` : m.cwd);

/** Desenho pequeno de quem coordena quem. */
function GroupShape({ group }: { group: AgentGroup }) {
  const nodes = groupTree(group);
  if (!nodes.length) return null;
  const X = (v: number) => v * 280;
  const Y = (v: number) => 10 + v * 52;
  const tone = (id: string) => TONE[stateTone(group.members.find((m) => m.id === id)!.state)];
  return (
    <svg viewBox="0 0 280 72" className="block h-[72px] w-full" role="img" aria-label="Quem coordena quem">
      {nodes.map((n) => n.parent && <line key={n.id} x1={X(n.parent.x)} y1={Y(n.parent.y)} x2={X(n.x)} y2={Y(n.y)} className="text-text-3" stroke="currentColor" strokeOpacity={0.5} />)}
      {nodes.map((n) => (
        <circle key={n.id} cx={X(n.x)} cy={Y(n.y)} r={6} className={tone(n.id)} fill="currentColor" />
      ))}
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
}: {
  conn: Connection;
  groups: AgentGroup[];
  group?: string;
  guestsOf?: AgentGroup;
  picked: number[];
  onPick: (panes: number[]) => void;
}) {
  const [list, setList] = useState<OpenAgent[] | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    fetchOpenAgents(conn)
      .then(setList)
      .catch((e: unknown) => setErr(groupsError(e)));
  }, [conn]);
  if (err) return <div className="text-status-err">{err}</div>;
  if (!list)
    return (
      <div className="flex items-center gap-2 text-text-2">
        <Loader2 size={13} className="animate-spin" /> Procurando os agentes abertos…
      </div>
    );
  const free = guestsOf ? guestChoices(guestsOf, list) : list.filter((a) => !group || a.group !== group);
  if (!free.length)
    return <SettingsHint>{list.length ? (guestsOf ? "Nenhum outro agente aberto para liberar." : "Todos os agentes abertos já estão neste grupo.") : "Nenhum Claude aberto agora. Abra os agentes nos terminais e volte aqui."}</SettingsHint>;
  return (
    <ul className="max-h-[38vh] space-y-1 overflow-y-auto">
      {free.map((a) => {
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
                <span className="block truncate text-text-1">
                  {a.name} <span className="text-[11px] text-text-3">#{a.pane}</span>
                </span>
                <span className="block truncate text-[11px] text-text-3" title={a.cwd}>
                  {placeText(a)}
                </span>
                {from && !guestsOf && <span className="block text-[11px] text-status-warn">Está em “{from}”. Se entrar aqui, sai de lá.</span>}
                {from && guestsOf && <span className="block text-[11px] text-text-3">Está em “{from}” e continua lá.</span>}
              </span>
            </label>
          </li>
        );
      })}
    </ul>
  );
}

type Act = (action: GroupAction, body: GroupRequest) => Promise<boolean>;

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
            <SettingsBtn disabled={busy} onClick={() => void act("abrir", { group: group.id, members: [m.id], force: !!m.can_force })}>
              {m.can_force ? "Abrir mesmo assim" : m.state === "falhou" ? "Tentar de novo" : "Abrir"}
            </SettingsBtn>
          )
        )}
      </div>
      {m.note && <div className={cn("text-[12px]", m.state === "falhou" ? "text-status-err" : "text-text-2")}>{m.note}</div>}
    </li>
  );
}

/** "Ponte só dentro deste grupo" e, com ela ligada, quem de fora pode falar com ele. */
function GroupBridge({ conn, group, groups, act, busy }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean }) {
  const [open, setOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const [picked, setPicked] = useState<number[]>([]);
  const guests = group.guests ?? [];
  const label = "Ponte só dentro deste grupo";
  return (
    <div className="space-y-1.5 border-t border-border pt-2.5">
      <div className="flex items-center justify-between gap-3">
        <span className="text-text-1">{label}</span>
        <SettingsSwitch on={!!group.bridge_only} label={label} disabled={busy} onChange={(on) => void act("ponte", { group: group.id, on })} />
      </div>
      <SettingsHint>Os agentes deste grupo só trocam mensagens entre si. Desligado, qualquer agente fala com qualquer um.</SettingsHint>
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
                      {x.name} {x.pane >= 0 ? <span className="text-[11px] text-text-3">#{x.pane}</span> : <span className="text-[11px] text-text-3">fechado</span>}
                    </span>
                    {x.other && <span className="block text-[11px] text-status-warn">O grupo dele, “{x.other}”, também está fechado. Libere lá os agentes deste grupo que vão falar com ele.</span>}
                  </span>
                  <button
                    type="button"
                    className="rounded p-1 text-text-3 hover:bg-bg-hover hover:text-text-1"
                    title="Não deixar mais falar com este grupo"
                    aria-label={`Bloquear ${x.name}`}
                    disabled={busy}
                    onClick={() => void act("bloquear", { group: group.id, member: x.id })}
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
                      void act("liberar", { group: group.id, panes: picked }).then((ok) => {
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

/** "Editar grupo": nome, quem coordena quem, tirar agentes, ponte só no grupo, apagar. */
function GroupEditor({ conn, group, groups, act, busy }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean }) {
  const [name, setName] = useState(group.name);
  const [sure, setSure] = useState(false);
  const rename = () => {
    if (name.trim() && name.trim() !== group.name) void act("renomear", { group: group.id, name });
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
        <input className={FIELD} value={name} maxLength={60} aria-label="Nome do grupo" onChange={(e) => setName(e.target.value)} />
        <SettingsBtn disabled={busy || !name.trim() || name.trim() === group.name} onClick={rename}>
          Renomear
        </SettingsBtn>
      </form>
      {group.members.map((m) => (
        <div key={m.id} className="flex items-center gap-2 text-[12px]">
          <span className="min-w-0 flex-1 truncate text-text-1">{m.name}</span>
          {group.members.length > 1 && (
            <select
              className="max-w-[45%] rounded-lg border border-border bg-bg-term px-1.5 py-1 text-[12px] text-text-1"
              aria-label={`Quem coordena ${m.name}`}
              disabled={busy}
              value={m.coordinator ?? ""}
              onChange={(e) => void act("coordenador", { group: group.id, member: m.id, coordinator: e.target.value })}
            >
              <option value="">sem coordenador</option>
              {coordinatorChoices(group, m.id).map((c) => (
                <option key={c.id} value={c.id}>
                  coordenado por {c.name}
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            className="rounded p-1 text-text-3 hover:bg-bg-hover hover:text-text-1"
            title="Tirar do grupo (o terminal continua aberto)"
            aria-label={`Tirar ${m.name} do grupo`}
            disabled={busy}
            onClick={() => void act("remover", { group: group.id, member: m.id })}
          >
            <X size={13} />
          </button>
        </div>
      ))}
      <GroupBridge conn={conn} group={group} groups={groups} act={act} busy={busy} />
      <div className="flex flex-wrap items-center gap-2">
        {sure ? (
          <>
            <span className="text-[12px] text-text-2">Apagar “{group.name}”? Os terminais e as conversas ficam.</span>
            <SettingsBtn tone="danger" disabled={busy} onClick={() => void act("apagar", { group: group.id })}>
              Apagar
            </SettingsBtn>
            <SettingsBtn onClick={() => setSure(false)}>Cancelar</SettingsBtn>
          </>
        ) : (
          <SettingsBtn onClick={() => setSure(true)}>Apagar grupo</SettingsBtn>
        )}
      </div>
    </div>
  );
}

function GroupCard({ conn, group, groups, act, busy, onGoToPane }: { conn: Connection; group: AgentGroup; groups: AgentGroup[]; act: Act; busy: boolean; onGoToPane: (pane: number) => void }) {
  const s = groupSummary(group);
  const attention = s.opening || group.members.some((m) => m.state === "falhou");
  const [open, setOpen] = useState<boolean | null>(null); // null = decide sozinho
  const [panel, setPanel] = useState<"" | "add" | "edit">("");
  const [picked, setPicked] = useState<number[]>([]);
  const shown = open ?? attention;
  return (
    <article
      className={cn(
        "flex flex-col gap-3 rounded-xl border p-4",
        s.waiting ? "border-status-warn bg-bg-card" : s.allClosed ? "border-dashed border-border-strong" : "border-border bg-bg-card",
      )}
      aria-label={`Grupo ${group.name}`}
    >
      <div className="min-w-0">
        <h3 className="truncate text-[15px] font-semibold text-text-1" title={group.name}>
          {group.name}
        </h3>
        <div className="text-[12px] text-text-2">{group.members.length ? agentsText(group.members.length) : "Sem agentes"}</div>
        {bridgeMark(group) && (
          <div className="mt-0.5 flex items-center gap-1 text-[11px] text-text-3">
            <Lock size={11} /> {bridgeMark(group)}
          </div>
        )}
      </div>
      <GroupShape group={group} />
      {group.members.length > 0 && (
        <div className="flex flex-wrap gap-x-3.5 gap-y-1.5">
          {groupCounts(group).map((c) => (
            <StateMark key={c.state} state={c.state} text={c.text} />
          ))}
        </div>
      )}
      {s.callout && (
        <div role="status" className={cn("rounded-lg px-2.5 py-2 text-[12px]", s.waiting && !s.opening ? "bg-status-warn/15 text-text-1" : "bg-bg-hover text-text-2")}>
          {s.callout}
        </div>
      )}
      {group.members.length > 0 && (
        <div>
          <button type="button" className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1" aria-expanded={shown} onClick={() => setOpen(!shown)}>
            <ChevronRight size={12} className={cn("transition-transform", shown && "rotate-90")} /> Agentes
          </button>
          {shown && (
            <ul className="mt-1">
              {group.members.map((m) => (
                <MemberRow key={m.id} group={group} m={m} act={act} busy={busy} onGoToPane={onGoToPane} />
              ))}
            </ul>
          )}
        </div>
      )}
      {panel === "add" && (
        <div className="space-y-2">
          <AgentPicker conn={conn} groups={groups} group={group.id} picked={picked} onPick={setPicked} />
          <SettingsBtn
            tone="accent"
            disabled={busy || !picked.length}
            onClick={() =>
              void act("adicionar", { group: group.id, panes: picked }).then((ok) => {
                if (!ok) return;
                setPicked([]);
                setPanel("");
              })
            }
          >
            Adicionar{picked.length ? ` (${picked.length})` : ""}
          </SettingsBtn>
        </div>
      )}
      {panel === "edit" && <GroupEditor key={group.name} conn={conn} group={group} groups={groups} act={act} busy={busy} />}
      <div className="mt-auto flex flex-wrap gap-2">
        {group.members.length > 0 && (
          <SettingsBtn
            tone={s.closed ? "accent" : "neutral"}
            disabled={busy || !s.closed}
            title={s.closed ? undefined : s.opening ? "Abrindo…" : "Os agentes já estão abertos"}
            onClick={() => void act("abrir", { group: group.id })}
          >
            Abrir grupo
          </SettingsBtn>
        )}
        <SettingsBtn onClick={() => setPanel(panel === "add" ? "" : "add")}>{panel === "add" ? "Cancelar" : "Adicionar agentes"}</SettingsBtn>
        <SettingsBtn onClick={() => setPanel(panel === "edit" ? "" : "edit")}>{panel === "edit" ? "Pronto" : "Editar"}</SettingsBtn>
      </div>
    </article>
  );
}

/**
 * "Grupos de agentes" (agent_groups.go). O Studio faz tudo no Go: fechar esta janela não
 * interrompe "Abrir grupo", e abrir de novo mostra o andamento.
 */
export function AgentGroups({ conn, onGoToPane, onClose }: { conn: Connection; onGoToPane: (pane: number) => void; onClose: () => void }) {
  const [groups, setGroups] = useState<AgentGroup[] | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState("");
  const [picked, setPicked] = useState<number[]>([]);
  const seq = useRef(0); // a resposta atrasada de uma leitura não cobre a mais nova

  const load = useCallback(async () => {
    const n = ++seq.current;
    try {
      const g = await fetchGroups(conn);
      if (n === seq.current) setGroups(g);
    } catch (e) {
      if (n === seq.current) setErr(groupsError(e));
    }
  }, [conn]);
  useEffect(() => void load(), [load]);
  const every = pollEvery(groups);
  useEffect(() => {
    const t = window.setInterval(() => void load(), every);
    return () => window.clearInterval(t);
  }, [load, every]);

  const act: Act = useCallback(
    async (action, body) => {
      setBusy(true);
      setErr("");
      try {
        await groupAction(conn, action, body);
        await load();
        return true;
      } catch (e) {
        setErr(groupsError(e));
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
    void act("criar", { name, panes: picked }).then((ok) => {
      if (!ok) return;
      setCreating(false);
      setName("");
      setPicked([]);
    });
  const list = useMemo(() => groups ?? [], [groups]);

  return (
    <AppSheet
      title="Grupos de agentes"
      icon={<Network size={15} className="text-accent-text" />}
      width="xl"
      onClose={onClose}
      footer={
        <div className="flex items-center justify-end gap-2">
          {creating && !empty && <SettingsBtn onClick={() => setCreating(false)}>Cancelar</SettingsBtn>}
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
      <div className="space-y-3 text-[13px]">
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
            <SettingsHint>
              Um grupo reúne os agentes que trabalham juntos. Depois de reiniciar o PC, um clique em “Abrir grupo” reabre cada um na pasta dele e na mesma conversa. Por enquanto, só o Claude Code.
            </SettingsHint>
            <input autoFocus className={FIELD} value={name} maxLength={60} placeholder="Nome do grupo" aria-label="Nome do grupo" onChange={(e) => setName(e.target.value)} />
            <AgentPicker conn={conn} groups={list} picked={picked} onPick={setPicked} />
          </form>
        )}
        {!form && (
          <div className="grid items-start gap-3.5 [grid-template-columns:repeat(auto-fill,minmax(min(310px,100%),1fr))]">
            {list.map((g) => (
              <GroupCard key={g.id} conn={conn} group={g} groups={list} act={act} busy={busy} onGoToPane={onGoToPane} />
            ))}
          </div>
        )}
      </div>
    </AppSheet>
  );
}

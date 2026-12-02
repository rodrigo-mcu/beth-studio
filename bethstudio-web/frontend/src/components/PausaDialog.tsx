import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Loader2, PauseCircle } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import {
  clock,
  histText,
  loadPausaMinutes,
  PAUSA_MINUTES,
  pausaActive,
  resumeText,
  savePausaMinutes,
  statusText,
  waitCounts,
  type PausaAgent,
  type PausaPane,
  type PausaView,
  type Tone,
} from "@/lib/pausa";
import { AppSheet, SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel } from "./settings/SettingsUI";

// "Reiniciar com pausa combinada" (pausa.go, docs/superpowers/specs/2026-12-02-pausa-combinada-design.md).
// A janela só mostra e pede: quem avisa, espera, salva, reinicia e retoma é o Studio.

const TONE: Record<Tone, string> = {
  ok: "text-status-ok",
  warn: "text-status-warn",
  err: "text-status-err",
  muted: "text-text-3",
};

const PHASE_LABEL: Record<string, string> = { running: "rodando", ready: "pronto", waiting: "aguardando você" };

export function PausaDialog({
  conn,
  panes,
  onClose,
}: {
  conn: Connection;
  /** os terminais com agente e a fase de cada um agora (relido a cada atualização) */
  panes: () => PausaPane[];
  onClose: () => void;
}) {
  const [view, setView] = useState<PausaView | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [minutes, setMinutes] = useState(loadPausaMinutes);
  const [confirming, setConfirming] = useState(false);
  const panesRef = useRef(panes);
  panesRef.current = panes;
  const stageRef = useRef<string>("");
  stageRef.current = view?.stage ?? "";

  const refresh = useCallback(() => {
    conn
      .api<PausaView>("/api/pausa")
      .then((v) => {
        setView(v);
        setErr(null);
      })
      .catch((e: Error) => setErr(e.message));
  }, [conn]);

  // a cada 1,5 s: estado da pausa e, na espera, a fase de cada terminal (pronto
  // pelo arquivo de handoff precisa saber que o agente parou)
  useEffect(() => {
    refresh();
    const t = window.setInterval(() => {
      refresh();
      if (stageRef.current === "aguardando") {
        const phases: Record<number, string> = {};
        for (const p of panesRef.current()) phases[p.pane] = p.phase;
        void conn.api("/api/pausa/phases", { phases }).catch(() => undefined);
      }
    }, 1500);
    return () => window.clearInterval(t);
  }, [conn, refresh]);

  const act = async (path: string, body: unknown = {}) => {
    setBusy(true);
    try {
      setView(await conn.api<PausaView>(`/api/pausa/${path}`, body));
      setErr(null);
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  const stage = view?.stage ?? "";
  const fresh = !view || !pausaActive(stage);
  const ended = stage === "concluida" || stage === "cancelada";
  const close = () => {
    if (ended) void conn.api("/api/pausa/close", {}).catch(() => undefined);
    onClose();
  };

  const live = fresh && !ended ? panes() : [];
  const running = live.filter((p) => p.phase === "running").length;

  const footer = (
    <>
      {stage === "aguardando" && (
        <>
          <SettingsBtn disabled={busy} onClick={() => void act("cancel")}>
            Cancelar
          </SettingsBtn>
          <div className="flex-1" />
          <SettingsBtn disabled={busy} onClick={() => void act("more")}>
            Esperar mais {view?.minutes} min
          </SettingsBtn>
        </>
      )}
      {stage === "confirmar" && (
        <>
          <SettingsBtn disabled={busy} onClick={() => void act("cancel")}>
            Cancelar
          </SettingsBtn>
          <div className="flex-1" />
          {!confirming ? (
            <SettingsBtn tone="danger" disabled={busy || (view?.blockers ?? 0) > 0} onClick={() => setConfirming(true)}>
              Reiniciar o host…
            </SettingsBtn>
          ) : (
            <>
              <SettingsBtn onClick={() => setConfirming(false)}>Não</SettingsBtn>
              <SettingsBtn
                tone="danger"
                disabled={busy}
                onClick={() => {
                  setConfirming(false);
                  void act("restart", { confirm: true });
                }}
              >
                Sim, reiniciar agora
              </SettingsBtn>
            </>
          )}
        </>
      )}
      {(fresh || ended || stage === "retomando" || stage === "reiniciando") && (
        <>
          <div className="flex-1" />
          <SettingsBtn onClick={close}>{fresh && !ended ? "Fechar" : "Fechar a janela"}</SettingsBtn>
          {fresh && !ended && (
            <SettingsBtn
              tone="accent"
              disabled={busy || !view || !view.supervised || live.length === 0}
              onClick={() => {
                savePausaMinutes(minutes);
                void act("start", { minutes, panes: live });
              }}
            >
              {running > 0 ? "Avisar e esperar" : "Seguir"}
            </SettingsBtn>
          )}
        </>
      )}
    </>
  );

  return (
    <AppSheet title="Reiniciar com pausa combinada" icon={<PauseCircle size={15} />} onClose={close} width="lg" footer={footer}>
      <div className="space-y-3">
        {err && <SettingsPanel className="border-status-err/40 bg-status-err/10 text-[12px] text-status-err">{err}</SettingsPanel>}
        {view?.error && <SettingsPanel className="border-status-err/40 bg-status-err/10 text-[12px] text-status-err">{view.error}</SettingsPanel>}
        {view?.note && <SettingsHint>{view.note}</SettingsHint>}
        {!view ? (
          <div className="flex items-center gap-2 text-[12px] text-text-2">
            <Loader2 size={13} className="animate-spin" /> Lendo…
          </div>
        ) : fresh && !ended ? (
          <StartStep view={view} panes={live} minutes={minutes} setMinutes={setMinutes} />
        ) : (
          <RunStep view={view} busy={busy} act={act} />
        )}
      </div>
    </AppSheet>
  );
}

function StartStep({ view, panes, minutes, setMinutes }: { view: PausaView; panes: PausaPane[]; minutes: number; setMinutes: (n: number) => void }) {
  return (
    <>
      <SettingsHint>
        O Studio pede a cada agente que está <b>rodando</b> que termine o passo atual, grave onde parou num arquivo de handoff e responda
        PRONTO. Os parados e os que aguardam você não recebem nada. Depois confere a receita dos terminais e as conversas, e só reinicia o host
        quando você confirmar. No fim, recria os terminais, retoma as sessões e manda quem estava trabalhando continuar.
      </SettingsHint>
      {!view.supervised && <Warn>Esta janela não supervisiona o host: a pausa combinada só funciona no Studio principal.</Warn>}
      {!view.ponte_on && <Warn>A ponte de agentes está desligada (Configurações &gt; Ponte de agentes): nenhum agente vai receber o pedido.</Warn>}
      <SettingsHint>
        Um agente no meio de um turno só lê o pedido quando o turno acaba e o &quot;Ouvir sozinho&quot; da ponte acorda a sessão. Sem isso, ou
        sem a ponte (Codex, Grok, terminal comum), ele aparece como sem resposta e você decide.
      </SettingsHint>
      <SettingsGroup>
        {panes.length === 0 ? (
          <div className="px-3.5 py-3 text-[12px] text-text-2">Nenhum terminal com agente agora.</div>
        ) : (
          panes.map((p) => (
            <div key={p.pane} className="flex items-center gap-2 border-b border-border/40 px-3.5 py-2 last:border-b-0">
              <span className="w-10 shrink-0 font-mono text-[11px] text-text-3">#{p.pane}</span>
              <span className="min-w-0 flex-1 truncate text-[13px] text-text-1">{p.label}</span>
              <span className={cn("text-[12px]", p.phase === "running" ? "text-status-warn" : "text-text-3")}>
                {PHASE_LABEL[p.phase] ?? p.phase}
                {p.phase === "running" ? ": recebe o pedido" : ": só será retomado"}
              </span>
            </div>
          ))
        )}
      </SettingsGroup>
      <div className="flex flex-wrap items-center gap-2 text-[12px] text-text-2">
        Prazo para os agentes responderem:
        {PAUSA_MINUTES.map((m) => (
          <button
            key={m}
            type="button"
            className={cn("bt-settings-btn", m === minutes && "bt-settings-btn--accent")}
            onClick={() => setMinutes(m)}
            aria-pressed={m === minutes}
          >
            {m} min
          </button>
        ))}
      </div>
    </>
  );
}

function Warn({ children }: { children: React.ReactNode }) {
  return (
    <SettingsPanel className="flex items-start gap-2 border-status-warn/40 bg-status-warn/10">
      <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-warn" />
      <span className="text-[12px] text-text-1">{children}</span>
    </SettingsPanel>
  );
}

const STAGE_TEXT: Record<string, string> = {
  aguardando: "1. Esperando os agentes pararem",
  confirmar: "2. Salvo e conferido: falta você confirmar o reinício",
  reiniciando: "3. Reiniciando o host…",
  retomando: "4. Recriando os terminais e retomando as sessões",
  concluida: "Pronto: o host reiniciou e as sessões foram retomadas",
  cancelada: "Cancelada: os agentes avisados foram liberados",
};

function RunStep({ view, busy, act }: { view: PausaView; busy: boolean; act: (path: string, body?: unknown) => Promise<void> }) {
  const c = waitCounts(view.agents);
  const missing = view.recipe_missing ?? [];
  const recipeRed = (view.recipe_none || missing.length > 0) && !view.recipe_ok;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 text-[13px] font-semibold text-text-1">
        {(view.stage === "reiniciando" || view.stage === "retomando") && <Loader2 size={13} className="animate-spin" />}
        {STAGE_TEXT[view.stage] ?? view.stage}
        {view.stage === "aguardando" && (
          <span className="font-normal text-text-2">
            · {c.pronto} pronto{c.pronto === 1 ? "" : "s"}, {c.terminando} terminando, {c.semResposta} sem resposta · prazo {clock(view.remaining_sec)}
          </span>
        )}
      </div>
      <SettingsGroup>
        {view.agents.length === 0 && <div className="px-3.5 py-3 text-[12px] text-text-2">Nenhum agente nesta pausa.</div>}
        {view.agents.map((a) => (
          <AgentRow key={a.pane} a={a} view={view} busy={busy} act={act} />
        ))}
      </SettingsGroup>
      {view.stage === "confirmar" && (
        <>
          <SettingsPanel className={cn("space-y-1 text-[12px]", recipeRed && "border-status-err/40 bg-status-err/10")}>
            {view.recipe_none ? (
              <div className="text-status-err">Não há receita dos terminais: depois do reinício eles não seriam recriados.</div>
            ) : (
              <div className="text-text-1">
                Receita dos terminais: {view.recipe_panes} terminais, cópia em <span className="font-mono text-[11px]">{view.recipe_copy}</span>
              </div>
            )}
            {missing.length > 0 && (
              <div className="text-status-err">Terminais vivos fora da receita (não voltariam): {missing.map((p) => `#${p}`).join(", ")}</div>
            )}
            {recipeRed && (
              <SettingsBtn disabled={busy} onClick={() => void act("accept", { pane: -1 })}>
                Seguir mesmo assim
              </SettingsBtn>
            )}
            {(view.pending_new ?? []).length > 0 && (
              <div className="text-text-2">A subida do host vai aplicar: {(view.pending_new ?? []).join(", ")}</div>
            )}
          </SettingsPanel>
          {view.blockers > 0 ? (
            <Warn>Há {view.blockers} item(ns) em vermelho. Decida cada um antes de reiniciar.</Warn>
          ) : (
            <SettingsHint>
              Reiniciar o host fecha todos os terminais e os recria a partir da receita. Os agentes acima voltam retomados.
            </SettingsHint>
          )}
        </>
      )}
      {(view.stage === "retomando" || view.stage === "concluida") && (view.applied ?? []).length > 0 && (
        <SettingsHint>Atualização aplicada na subida: {(view.applied ?? []).join(", ")}</SettingsHint>
      )}
    </>
  );
}

function AgentRow({ a, view, busy, act }: { a: PausaAgent; view: PausaView; busy: boolean; act: (path: string, body?: unknown) => Promise<void> }) {
  const st = statusText(a);
  const hist = view.stage === "confirmar" || view.stage === "retomando" || view.stage === "concluida" ? histText(a) : null;
  const res = view.stage === "retomando" || view.stage === "concluida" ? resumeText(a) : null;
  const decide = view.stage === "aguardando" && (a.status === "terminando" || a.status === "sem_resposta" || a.status === "sem_ponte");
  return (
    <div className="space-y-0.5 border-b border-border/40 px-3.5 py-2 last:border-b-0">
      <div className="flex items-center gap-2">
        <span className="w-10 shrink-0 font-mono text-[11px] text-text-3">#{a.new_pane != null && a.new_pane >= 0 ? a.new_pane : a.pane}</span>
        <span className="min-w-0 flex-1 truncate text-[13px] text-text-1">
          {a.label}
          {a.side === "wsl" && <span className="ml-1 text-[11px] text-text-3">WSL</span>}
        </span>
        <span className={cn("text-[12px]", TONE[st.tone])}>{st.text}</span>
        {decide && (
          <SettingsBtn disabled={busy} onClick={() => void act("skip", { pane: a.pane })}>
            Continuar sem esse
          </SettingsBtn>
        )}
      </div>
      {a.handoff && <div className="truncate pl-12 font-mono text-[11px] text-text-3">{a.handoff}</div>}
      {a.reply && <div className="truncate pl-12 text-[11px] text-text-2">resposta: {a.reply}</div>}
      {hist && (
        <div className={cn("flex items-center gap-2 pl-12 text-[11px]", TONE[hist.tone])}>
          {hist.text}
          {hist.red && view.stage === "confirmar" && (
            <SettingsBtn disabled={busy} onClick={() => void act("accept", { pane: a.pane })}>
              Seguir mesmo assim
            </SettingsBtn>
          )}
        </div>
      )}
      {res && <div className="pl-12 text-[11px] text-text-2">{res}</div>}
    </div>
  );
}

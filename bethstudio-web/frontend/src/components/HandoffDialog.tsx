import { useEffect, useRef, useState } from "react";
import { AlertTriangle, FileText, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { agentHandoff, bigSessionText, handoffNext, type PaneUsage } from "@/lib/paneUsage";
import { AppSheet, SettingsBtn, SettingsHint, SettingsPanel } from "./settings/SettingsUI";

/** Quanto esperar o PRONTO antes de perguntar de novo (o botão Seguir vale antes). */
export const HANDOFF_WAIT_MS = 5 * 60 * 1000;
const POLL_MS = 2000;

type Stage = "ask" | "asking" | "waiting" | "missing" | "timeout" | "continuing" | "done" | "error";

/**
 * "Nova sessão com handoff" (session_handoff.go): pede ao Claude para gravar o
 * HANDOFF e responder PRONTO, espera, digita /clear e a primeira mensagem da
 * sessão nova. Nada é digitado antes do clique.
 */
export function HandoffDialog({
  conn,
  pane,
  usage,
  working,
  onDone,
  onClose,
}: {
  conn: Connection;
  pane: number;
  usage: PaneUsage | undefined;
  /** o agente parece estar trabalhando (tela) */
  working: boolean;
  onDone: (msg: string) => void;
  onClose: () => void;
}) {
  const [stage, setStage] = useState<Stage>("ask");
  const [error, setError] = useState("");
  const [path, setPath] = useState("");
  const [elapsed, setElapsed] = useState(0);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const alive = useRef(true);
  useEffect(() => () => void (alive.current = false), []);
  useEffect(() => cancelRef.current?.focus(), [stage]);
  const a = usage?.agent;

  const fail = (e: unknown) => {
    if (!alive.current) return;
    setError(e instanceof Error ? e.message : String(e));
    setStage("error");
  };

  const proceed = async (forced: boolean) => {
    setStage("continuing");
    try {
      const r = await agentHandoff(conn, pane, "continue", { forced });
      if (!alive.current) return;
      if (!r.ok) return fail(r.error || "Não deu certo.");
      setStage("done");
      onDone("Sessão nova aberta com o handoff");
    } catch (e) {
      fail(e);
    }
  };

  // espera o PRONTO
  useEffect(() => {
    if (stage !== "waiting") return;
    const started = Date.now();
    let busy = false;
    const id = window.setInterval(() => {
      if (busy) return;
      const ms = Date.now() - started;
      setElapsed(ms);
      if (ms >= HANDOFF_WAIT_MS) {
        window.clearInterval(id);
        setStage("timeout");
        return;
      }
      busy = true;
      agentHandoff(conn, pane, "check")
        .then((r) => {
          if (!alive.current) return;
          if (!r.ok) return fail(r.error || "Não deu certo.");
          const next = handoffNext(r);
          if (next === "continue") {
            window.clearInterval(id);
            void proceed(false);
          } else if (next === "missing") {
            window.clearInterval(id);
            setStage("missing");
          }
        })
        .catch(fail)
        .finally(() => (busy = false));
    }, POLL_MS);
    return () => window.clearInterval(id);
  }, [stage]);

  const start = async () => {
    setStage("asking");
    try {
      const r = await agentHandoff(conn, pane, "ask", { interrupt: working });
      if (!alive.current) return;
      if (!r.ok) return fail(r.error || "Não deu certo.");
      setPath(r.path ?? "");
      setStage("waiting");
    } catch (e) {
      fail(e);
    }
  };

  const cancel = () => {
    if (stage === "waiting" || stage === "missing" || stage === "timeout") {
      void agentHandoff(conn, pane, "cancel").catch(() => undefined);
    }
    onClose();
  };

  const busy = stage === "asking" || stage === "continuing";
  const canSkip = stage === "waiting" || stage === "missing" || stage === "timeout";
  return (
    <AppSheet
      title="Nova sessão com handoff"
      icon={<FileText size={15} className="text-status-warn" />}
      onClose={busy ? () => undefined : cancel}
      width="sm"
      footer={
        <>
          <div className="flex-1" />
          <button ref={cancelRef} type="button" className="bt-settings-btn" disabled={busy} onClick={stage === "done" ? onClose : cancel}>
            {stage === "done" || stage === "error" ? "Fechar" : "Cancelar"}
          </button>
          {stage === "ask" && (
            <SettingsBtn tone="accent" disabled={!a?.resume} onClick={() => void start()}>
              Pedir o handoff
            </SettingsBtn>
          )}
          {busy && (
            <SettingsBtn tone="accent" disabled onClick={() => undefined}>
              <Loader2 size={12} className="mr-1 inline animate-spin" />
              {stage === "asking" ? "Pedindo…" : "Abrindo a sessão nova…"}
            </SettingsBtn>
          )}
          {canSkip && (
            <SettingsBtn tone={stage === "waiting" ? undefined : "accent"} onClick={() => void proceed(true)}>
              Seguir sem esperar
            </SettingsBtn>
          )}
        </>
      }
    >
      <div className="space-y-3">
        {a && usage?.big_session && <SettingsHint>{bigSessionText(a)}. Retomar fica pesado; uma sessão nova começa leve.</SettingsHint>}
        {stage === "ask" && (
          <SettingsHint>
            O Studio pede ao Claude para gravar onde parou, pendências e decisões num arquivo HANDOFF na pasta do projeto e responder PRONTO.
            Com o PRONTO, digita <span className="font-mono">/clear</span> e pede à sessão nova para ler o arquivo e continuar. A conversa
            antiga continua salva.
          </SettingsHint>
        )}
        {working && stage === "ask" && (
          <SettingsPanel className="flex items-start gap-2 border-status-warn/40 bg-status-warn/10">
            <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-warn" />
            <span className="text-[12px] text-text-1">O Claude parece estar trabalhando. O handoff interrompe (Esc) a resposta em andamento antes de pedir.</span>
          </SettingsPanel>
        )}
        {path && (
          <SettingsPanel className="space-y-1">
            <div className="text-[11px] text-text-3">Arquivo do handoff</div>
            <div className="select-text break-all font-mono text-[12px] text-text-1">{path}</div>
          </SettingsPanel>
        )}
        {stage === "waiting" && (
          <SettingsHint>
            <Loader2 size={12} className="mr-1 inline animate-spin" />
            Esperando o Claude responder PRONTO ({Math.floor(elapsed / 1000)} s).
          </SettingsHint>
        )}
        {stage === "missing" && (
          <SettingsPanel className="flex items-start gap-2 border-status-warn/40 bg-status-warn/10">
            <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-warn" />
            <span className="text-[12px] text-text-1">O Claude respondeu PRONTO, mas o arquivo não apareceu. Confira no terminal antes de seguir.</span>
          </SettingsPanel>
        )}
        {stage === "timeout" && (
          <SettingsPanel className="flex items-start gap-2 border-status-warn/40 bg-status-warn/10">
            <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-warn" />
            <span className="text-[12px] text-text-1">
              O Claude não respondeu PRONTO em {HANDOFF_WAIT_MS / 60000} min. Confira no terminal: seguir digita /clear e a primeira mensagem
              mesmo assim.
            </span>
          </SettingsPanel>
        )}
        {stage === "done" && <SettingsHint>Pronto. A sessão nova vai ler o arquivo acima e continuar de onde parou.</SettingsHint>}
        {stage === "error" && <SettingsPanel className="border-status-err/40 bg-status-err/10 text-[12px] text-text-1">{error}</SettingsPanel>}
      </div>
    </AppSheet>
  );
}

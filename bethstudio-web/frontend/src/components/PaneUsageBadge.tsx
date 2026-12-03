import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Gauge, Loader2, RotateCw } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { agentTitle, cpuText, isBigSession, memText, restartAgent, usageTooltip, type PaneUsage } from "@/lib/paneUsage";
import { cn } from "@/lib/utils";
import { AppSheet, SettingsBtn, SettingsHint, SettingsPanel } from "./settings/SettingsUI";

/**
 * Indicador discreto de CPU e memória do terminal (soma da árvore de
 * processos, Windows e WSL), no cabeçalho do terminal. Com o agente pesado
 * fica em destaque e, se o Studio sabe a sessão, oferece "Reiniciar sessão".
 * Com a conversa do Claude grande (o .jsonl passou do limite), também fica
 * em destaque e oferece "Nova sessão com handoff" (HandoffDialog).
 */
export function PaneUsageBadge({
  usage,
  heavy,
  readOnly,
  onRestart,
  onHandoff,
}: {
  usage: PaneUsage;
  heavy: boolean;
  readOnly: boolean;
  onRestart: () => void;
  onHandoff?: () => void;
}) {
  const big = isBigSession(usage);
  const canHandoff = big && !readOnly && !!onHandoff;
  // conversa grande: retomar não resolve; o handoff vem no lugar do Reiniciar
  const canRestart = heavy && !canHandoff && !readOnly && !!usage.agent?.resume;
  const warn = heavy || big;
  return (
    <span
      className={cn(
        "flex shrink-0 items-center gap-1 rounded-full px-1.5 py-0.5 font-mono text-[11px]",
        warn ? "bg-status-warn/15 text-status-warn ring-1 ring-status-warn/40" : "text-text-3",
      )}
      title={usageTooltip(usage, heavy)}
      data-no-drag
    >
      {warn && <Gauge size={11} className="shrink-0" />}
      {cpuText(usage.cpu)} · {memText(usage.mem)}
      {canRestart && (
        <button
          className="ml-0.5 rounded-full px-1.5 font-sans font-semibold hover:bg-status-warn/20"
          title={`Sai do ${agentTitle(usage.agent!.agent)}, limpa o terminal e retoma a mesma conversa`}
          onClick={onRestart}
        >
          Reiniciar sessão
        </button>
      )}
      {canHandoff && (
        <button
          className="ml-0.5 rounded-full px-1.5 font-sans font-semibold hover:bg-status-warn/20"
          title="Pede ao Claude um arquivo HANDOFF com onde parou, limpa a conversa (/clear) e continua numa sessão nova"
          onClick={onHandoff}
        >
          Nova sessão com handoff
        </button>
      )}
    </span>
  );
}

type Stage = "ask" | "running" | "stuck" | "error";

/** "Reiniciar sessão": confirma, sai do agente, limpa o terminal e retoma. */
export function RestartSessionDialog({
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
  const cancelRef = useRef<HTMLButtonElement>(null);
  useEffect(() => cancelRef.current?.focus(), [stage]);
  const a = usage?.agent;
  const name = a ? agentTitle(a.agent) : "agente";

  const run = async (force: boolean) => {
    setStage("running");
    try {
      const r = await restartAgent(conn, pane, { force, interrupt: working && !force });
      if (r.ok) {
        onDone(r.note ? `Sessão retomada. ${r.note}` : "Sessão retomada no terminal limpo");
        onClose();
        return;
      }
      if (r.stuck) {
        setStage("stuck");
        return;
      }
      setError(r.error || "Não deu certo.");
      setStage("error");
    } catch (e) {
      setError((e as Error).message);
      setStage("error");
    }
  };

  const busy = stage === "running";
  return (
    <AppSheet
      title={`Reiniciar a sessão do ${name}?`}
      icon={<RotateCw size={15} className="text-status-warn" />}
      onClose={busy ? () => undefined : onClose}
      width="sm"
      footer={
        <>
          <div className="flex-1" />
          <button ref={cancelRef} type="button" className="bt-settings-btn" disabled={busy} onClick={onClose}>
            {stage === "error" ? "Fechar" : "Cancelar"}
          </button>
          {stage === "ask" && (
            <SettingsBtn tone="accent" disabled={!a?.resume} onClick={() => void run(false)}>
              Reiniciar sessão
            </SettingsBtn>
          )}
          {stage === "running" && (
            <SettingsBtn tone="accent" disabled onClick={() => undefined}>
              <Loader2 size={12} className="mr-1 inline animate-spin" />
              Saindo do {name}…
            </SettingsBtn>
          )}
          {stage === "stuck" && (
            <SettingsBtn tone="danger" onClick={() => void run(true)}>
              Forçar e retomar
            </SettingsBtn>
          )}
        </>
      }
    >
      <div className="space-y-3">
        {a && (
          <SettingsHint>
            Agora: {a.name} com {cpuText(a.cpu)} de CPU e {memText(a.mem)}
            {usage ? ` (terminal inteiro: ${cpuText(usage.cpu)}, ${memText(usage.mem)})` : ""}.
          </SettingsHint>
        )}
        <SettingsHint>
          O Studio digita /exit, espera o {name} terminar, limpa o terminal (tela e histórico) e digita{" "}
          <span className="font-mono">claude --resume {a?.session ?? "…"}</span> na pasta da sessão. A conversa continua a mesma; só o
          processo é novo.
        </SettingsHint>
        {working && stage === "ask" && (
          <SettingsPanel className="flex items-start gap-2 border-status-warn/40 bg-status-warn/10">
            <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-warn" />
            <span className="text-[12px] text-text-1">
              O {name} parece estar trabalhando. Reiniciar interrompe (Esc) a resposta em andamento antes de sair.
            </span>
          </SettingsPanel>
        )}
        {stage === "stuck" && (
          <SettingsPanel className="flex items-start gap-2 border-status-err/40 bg-status-err/10">
            <AlertTriangle size={14} className="mt-0.5 shrink-0 text-status-err" />
            <span className="text-[12px] text-text-1">
              O {name} não saiu em 10 s. Forçar encerra o processo dele (o que não foi salvo na conversa se perde) e depois retoma a
              sessão.
            </span>
          </SettingsPanel>
        )}
        {stage === "error" && <SettingsPanel className="border-status-err/40 bg-status-err/10 text-[12px] text-text-1">{error}</SettingsPanel>}
      </div>
    </AppSheet>
  );
}

import { useState } from "react";
import type { Connection } from "@/lib/connection";
import { actOnPending, answerRestoreInit, type InitAnswer, type PendingAction, type RestoreBannerInfo } from "@/lib/restoreBanner";

const BTN = "shrink-0 rounded bg-bg-hover px-2 py-0.5 text-text-1 hover:bg-border disabled:opacity-50";
const BTN_MAIN = "shrink-0 rounded bg-accent px-2 py-0.5 font-semibold text-white hover:bg-accent-hover disabled:opacity-50";

/** Faixa no alto do Studio durante e depois da restauração dos terminais. */
export function RestoreBanner({
  conn,
  info,
  onDismiss,
  onShowPane,
}: {
  conn: Connection;
  info: RestoreBannerInfo;
  onDismiss: () => void;
  /** foca um terminal (o do init, quando ele passou do tempo) */
  onShowPane?: (pane: number) => void;
}) {
  const [open, setOpen] = useState(false);
  const [working, setWorking] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const failed = info.details.length > 0;
  const pending = info.pending ?? [];
  const attention = failed || pending.length > 0 || !!info.ask || !!info.reopen || !!info.saved || !!info.initTimeout || !!info.wslDown;

  /** Uma ação por vez: o botão fica parado até a resposta, e o erro aparece na faixa. */
  const run = (f: () => Promise<unknown>) => {
    setWorking(true);
    setErr(null);
    f()
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setWorking(false));
  };
  const answer = (distro: string, a: InitAnswer) => run(() => answerRestoreInit(conn, distro, a));
  const act = (paneId: number, a: PendingAction) => run(() => actOnPending(conn, paneId, a));

  return (
    <div
      role="status"
      className={
        "shrink-0 border-b px-3 py-1.5 text-[13px] text-text-1 " +
        (attention ? "border-status-warn/40 bg-status-warn/10" : "border-border bg-bg-card")
      }
    >
      {info.steps && info.steps.current >= 0 && (
        <ol className="mb-1 flex flex-wrap items-center gap-1 text-[11px]" aria-label="Etapas da restauração">
          {info.steps.labels.map((l, i) => {
            const cur = info.steps!.current;
            const state = i < cur ? "done" : i === cur ? "now" : "next";
            return (
              <li
                key={l}
                className={
                  "flex items-center gap-1 rounded-full px-2 py-0.5 " +
                  (state === "done" ? "bg-status-ok/15 text-status-ok" : state === "now" ? "bg-accent/15 font-semibold text-accent-text" : "bg-bg-hover text-text-3")
                }
                aria-current={state === "now" ? "step" : undefined}
              >
                {state === "done" ? "✓" : state === "now" ? <span className="h-2 w-2 animate-pulse rounded-full bg-accent" /> : i + 1}
                {l}
              </li>
            );
          })}
        </ol>
      )}
      <div className="flex items-center gap-3">
        {info.busy && <span className="h-3 w-3 shrink-0 animate-spin rounded-full border-2 border-text-3/30 border-t-accent" />}
        <span className="min-w-0 flex-1">{info.text}</span>
        {info.ask && (
          <>
            <button className={BTN_MAIN} disabled={working} onClick={() => answer(info.ask!.distro, "run")}>
              Executar
            </button>
            <button className={BTN} disabled={working} onClick={() => answer(info.ask!.distro, "skip")}>
              Agora não
            </button>
          </>
        )}
        {info.reopen && (
          <>
            <button className={BTN_MAIN} disabled={working} onClick={() => answer(info.reopen!.distro, "reopen")}>
              Reabrir
            </button>
            <button className={BTN} disabled={working} onClick={() => answer(info.reopen!.distro, "discard")}>
              Não reabrir
            </button>
          </>
        )}
        {info.saved && (
          <>
            <button className={BTN_MAIN} disabled={working} onClick={() => answer("", "restore_saved")}>
              Restaurar
            </button>
            <button className={BTN} disabled={working} onClick={() => answer("", "discard_saved")}>
              Descartar
            </button>
          </>
        )}
        {info.init && (
          <button
            className={BTN}
            disabled={working}
            title="Segue com a restauração sem esperar o init terminar"
            onClick={() => answer(info.init!.distro, "continue")}
          >
            Continuar assim mesmo
          </button>
        )}
        {info.wslDown && (
          <>
            <button
              className={BTN_MAIN}
              disabled={working}
              title="Espera o WSL subir de novo; depois segue com a pergunta do init e abre os terminais"
              onClick={() => answer(info.wslDown!.distro, "retry_wsl")}
            >
              Tentar de novo
            </button>
            <button
              className={BTN}
              disabled={working}
              title="Para de esperar; os terminais WSL ficam guardados na lista para abrir depois"
              onClick={() => answer(info.wslDown!.distro, "giveup_wsl")}
            >
              Desistir
            </button>
          </>
        )}
        {info.initTimeout && (
          <>
            <button
              className={BTN_MAIN}
              disabled={working}
              title="Espera o init de novo pelo mesmo tempo; os terminais abrem quando ele terminar"
              onClick={() => answer(info.initTimeout!.distro, "wait")}
            >
              Esperar mais
            </button>
            <button
              className={BTN}
              disabled={working}
              title="Abre os terminais WSL agora, sem esperar o init terminar"
              onClick={() => answer(info.initTimeout!.distro, "continue")}
            >
              Abrir os terminais assim mesmo
            </button>
            {info.initTimeout.pane !== undefined && onShowPane && (
              <button className={BTN} disabled={working} title="Mostra o terminal em que o init está rodando" onClick={() => onShowPane(info.initTimeout!.pane!)}>
                Ver o terminal do init
              </button>
            )}
          </>
        )}
        {failed && (
          <button className="shrink-0 text-accent hover:underline" onClick={() => setOpen((v) => !v)}>
            {open ? "Esconder detalhes" : "Ver detalhes"}
          </button>
        )}
        {!info.busy && !info.ask && !info.reopen && !info.saved && !info.initTimeout && !info.wslDown && (
          <button className="shrink-0 text-text-2 hover:text-text-1" onClick={onDismiss}>
            Fechar
          </button>
        )}
      </div>
      {err && <div className="mt-1 text-status-err">{err}</div>}
      {failed && open && (
        <ul className="mt-1 list-disc pl-6 text-text-2">
          {info.details.map((d, i) => (
            <li key={i}>{d}</li>
          ))}
        </ul>
      )}
      {pending.length > 0 && (
        <ul className="mt-1 space-y-1">
          {pending.map((p) => (
            <li key={p.pane_id} className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 flex-1 truncate" title={p.cwd}>
                <b>{p.title || `Terminal ${p.pane_id}`}</b> <span className="text-text-2">— {p.cwd}</span>
                {p.keep && <span className="ml-2 text-text-3">(guardado)</span>}
              </span>
              <button className={BTN_MAIN} disabled={working} title="Confere a pasta de novo e abre o terminal se ela já existir" onClick={() => act(p.pane_id, "retry")}>
                Continuar tentando
              </button>
              <button className={BTN} disabled={working || !!p.keep} title="Para de tentar sozinho; o terminal continua guardado" onClick={() => act(p.pane_id, "keep")}>
                Guardar
              </button>
              <button className={BTN} disabled={working} title="Abre o terminal na pasta padrão do WSL em vez da pasta que falta" onClick={() => act(p.pane_id, "default")}>
                Abrir na pasta padrão
              </button>
              <button className={BTN} disabled={working} title="Esquece este terminal (apaga a receita dele)" onClick={() => act(p.pane_id, "discard")}>
                Descartar
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

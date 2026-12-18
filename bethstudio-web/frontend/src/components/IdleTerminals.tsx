import { useCallback, useEffect, useMemo, useState } from "react";
import { AlertTriangle, ChevronDown, ChevronRight, Moon } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { killConfirmed } from "@/lib/killFlow";
import { shortCwd } from "@/lib/panes";
import { cn } from "@/lib/utils";
import {
  consolesText,
  defaultSelection,
  dismissProcsAlert,
  fetchIdle,
  hibernateIdle,
  idleText,
  memText,
  procsText,
  selectionTotals,
  splitIdle,
  type IdleList,
  type IdlePane,
} from "@/lib/idlePanes";
import { AppSheet, SettingsBtn, SettingsHint, SettingsPanel } from "./settings/SettingsUI";

/**
 * "Terminais parados" (idle_panes.go): o destino do aviso de processos demais.
 * Uma linha por terminal do host, parado há mais tempo primeiro; quem está
 * trabalhando fica à parte, no fim. Hibernar usa o mesmo mecanismo de
 * "Hibernar agentes parados"; Fechar pede confirmação aqui mesmo e manda o kill
 * de "Encerrar terminal…". Nada é fechado sem clique.
 */
export function IdleTerminals({
  conn,
  labelOf,
  onClosed,
  onGoToPane,
  onClose,
}: {
  conn: Connection;
  /** nome da aba/terminal como a barra mostra ("" = usa o título do host) */
  labelOf?: (pane: number) => string;
  /** depois do kill confirmado: tira o terminal da aba */
  onClosed?: (pane: number) => void;
  onGoToPane?: (pane: number) => void;
  onClose: () => void;
}) {
  const [data, setData] = useState<IdleList | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [sel, setSel] = useState<Set<number>>(new Set());
  const [picked, setPicked] = useState(false); // a pessoa já mexeu na seleção
  const [confirm, setConfirm] = useState<number[] | null>(null);
  const [busy, setBusy] = useState<Set<number>>(new Set());
  const [msgs, setMsgs] = useState<Record<number, string>>({});
  const [showWorking, setShowWorking] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  const load = useCallback(() => {
    fetchIdle(conn)
      .then((d) => {
        setData(d);
        setErr(null);
        setNow(Date.now());
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, [conn]);

  useEffect(() => {
    load();
    const t = window.setInterval(load, 5000);
    return () => window.clearInterval(t);
  }, [load]);

  const { idle, working } = useMemo(() => splitIdle(data?.panes ?? []), [data]);

  // seleção inicial: parados há 1 h ou mais; some quem saiu da lista
  useEffect(() => {
    if (!data) return;
    const alive = new Set(data.panes.map((p) => p.pane));
    setSel((cur) => {
      if (!picked) return defaultSelection(idle, Date.now());
      const next = new Set([...cur].filter((p) => alive.has(p)));
      return next.size === cur.size ? cur : next;
    });
  }, [data, idle, picked]);

  const all = data?.panes ?? [];
  const tot = selectionTotals(all, sel);
  const toggle = (pane: number) => {
    setPicked(true);
    setSel((cur) => {
      const n = new Set(cur);
      if (n.has(pane)) n.delete(pane);
      else n.add(pane);
      return n;
    });
  };
  const name = (p: IdlePane) => labelOf?.(p.pane) || p.title || `Terminal ${p.pane}`;
  const setBusyPane = (pane: number, on: boolean) =>
    setBusy((cur) => {
      const n = new Set(cur);
      if (on) n.add(pane);
      else n.delete(pane);
      return n;
    });

  const hibernate = async (panes: number[]) => {
    for (const pane of panes) {
      setBusyPane(pane, true);
      try {
        await hibernateIdle(conn, pane);
        setMsgs((m) => ({ ...m, [pane]: "Hibernando: o Claude sai e volta quando você abrir o terminal." }));
      } catch (e) {
        setMsgs((m) => ({ ...m, [pane]: `Não hibernou: ${e instanceof Error ? e.message : String(e)}` }));
      } finally {
        setBusyPane(pane, false);
      }
    }
    load();
  };

  const closeNow = (panes: number[]) => {
    for (const pane of panes) {
      killConfirmed(conn, pane);
      onClosed?.(pane);
    }
    setConfirm(null);
    setPicked(true);
    setSel((cur) => new Set([...cur].filter((p) => !panes.includes(p))));
    window.setTimeout(load, 1500);
  };

  const selHib = all.filter((p) => sel.has(p.pane) && p.hibernate).map((p) => p.pane);
  const confirmList = confirm ? all.filter((p) => confirm.includes(p.pane)) : [];
  const confirmTot = selectionTotals(confirmList, new Set(confirm ?? []));

  const row = (p: IdlePane) => {
    const on = sel.has(p.pane);
    const isBusy = busy.has(p.pane);
    return (
      <li key={p.pane} className={cn("rounded border border-border bg-bg-panel p-2", on && "border-accent/60")}>
        <div className="flex items-center gap-2">
          <input
            type="checkbox"
            className="shrink-0"
            checked={on}
            aria-label={`Selecionar ${name(p)}`}
            onChange={() => toggle(p.pane)}
          />
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-baseline gap-2">
              <button
                type="button"
                className="min-w-0 truncate text-left font-semibold text-text-1 hover:underline"
                title={onGoToPane ? "Ir para o terminal" : undefined}
                onClick={() => onGoToPane?.(p.pane)}
              >
                {name(p)}
              </button>
              <span className="shrink-0 text-[12px] text-text-2">{p.what}</span>
              <span
                className={cn(
                  "shrink-0 text-[12px]",
                  p.state === "esperando" ? "text-status-warn" : p.state === "trabalhando" ? "text-status-ok" : "text-text-2",
                )}
              >
                · {idleText(p, now)}
              </span>
            </div>
            <div className="truncate text-[11px] text-text-3" title={p.cwd}>
              {p.cwd ? shortCwd(p.cwd, 5) : "pasta desconhecida"} · {procsText(p.procs)}
              {p.consoles > 0 ? `, ${consolesText(p.consoles)}` : ""} · {memText(p.mem)}
            </div>
            {msgs[p.pane] && <div className="mt-0.5 text-[11px] text-text-2">{msgs[p.pane]}</div>}
          </div>
          {p.agent && p.state !== "hibernado" && (
            <SettingsBtn
              disabled={!p.hibernate || isBusy}
              title={p.hibernate ? "Fecha o Claude e retoma a conversa quando você abrir o terminal" : `Não dá para hibernar: ${p.hib_why ?? ""}`}
              onClick={() => void hibernate([p.pane])}
            >
              Hibernar
            </SettingsBtn>
          )}
          <SettingsBtn tone="danger" disabled={isBusy} onClick={() => setConfirm([p.pane])}>
            Fechar
          </SettingsBtn>
        </div>
      </li>
    );
  };

  return (
    <AppSheet title="Terminais parados" icon={<Moon size={15} className="text-text-2" />} onClose={onClose} width="lg">
      <div className="space-y-3 text-[13px]">
        {data?.alert && (
          <SettingsPanel className={cn("flex items-start gap-2", data.alert.urgent ? "border-status-err/40 bg-status-err/10" : "border-status-warn/40 bg-status-warn/10")}>
            <AlertTriangle size={14} className={cn("mt-0.5 shrink-0", data.alert.urgent ? "text-status-err" : "text-status-warn")} />
            <span className="min-w-0 flex-1 text-[12px] text-text-1">
              <b>{data.alert.title}</b>
              <span className="block text-text-2">{data.alert.text}</span>
            </span>
            <SettingsBtn
              title="Tira o aviso do sino até o próximo"
              onClick={() =>
                void dismissProcsAlert(conn)
                  .then(load)
                  .catch(() => undefined)
              }
            >
              Dispensar aviso
            </SettingsBtn>
          </SettingsPanel>
        )}
        {data && (
          <div className="space-y-2">
            <div className="text-[14px] text-text-1">
              <b>{procsText(data.procs)}</b> e <b>{consolesText(data.consoles)}</b> abertos no computador.
              {tot.count > 0 && (
                <>
                  {" "}
                  Fechar os selecionados libera ~<b>{procsText(tot.procs)}</b>
                  {tot.consoles > 0 ? ` (${consolesText(tot.consoles)})` : ""}.
                </>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <SettingsBtn tone="danger" disabled={tot.count === 0} onClick={() => setConfirm([...sel])}>
                Fechar selecionados{tot.count > 0 ? ` (${tot.count})` : ""}
              </SettingsBtn>
              <SettingsBtn
                disabled={selHib.length === 0}
                title="Só os Claude que podem hibernar agora"
                onClick={() => void hibernate(selHib)}
              >
                Hibernar selecionados{selHib.length > 0 ? ` (${selHib.length})` : ""}
              </SettingsBtn>
              <span className="text-[11px] text-text-3">Nada é fechado sem você pedir.</span>
            </div>
          </div>
        )}
        {confirm && confirmList.length > 0 && (
          <SettingsPanel className="space-y-2 border-status-err/40 bg-status-err/10">
            <div className="font-semibold text-text-1">
              Fechar {confirmList.length === 1 ? `"${name(confirmList[0])}"` : `${confirmList.length} terminais`}?
            </div>
            <div className="text-[12px] text-text-1">
              O terminal e tudo o que ele abriu são encerrados (libera ~{procsText(confirmTot.procs)}).
              {confirmTot.agents > 0 && (
                <>
                  {" "}
                  <b>
                    {confirmTot.agents === 1 ? "Há um agente" : `Há ${confirmTot.agents} agentes`} entre eles: a conversa fica gravada, mas o que
                    estiver em andamento para.
                  </b>
                </>
              )}
            </div>
            <div className="flex gap-2">
              <SettingsBtn onClick={() => setConfirm(null)}>Cancelar</SettingsBtn>
              <SettingsBtn tone="danger" onClick={() => closeNow(confirm)}>
                Fechar {confirmList.length === 1 ? "terminal" : `${confirmList.length} terminais`}
              </SettingsBtn>
            </div>
          </SettingsPanel>
        )}
        {err && <div className="text-status-err">{err}</div>}
        {!data && !err && <SettingsHint>Carregando…</SettingsHint>}
        {data && idle.length === 0 && working.length === 0 && <SettingsHint>Nenhum terminal aberto.</SettingsHint>}
        {idle.length > 0 && <ul className="max-h-[52vh] space-y-1.5 overflow-y-auto pr-1">{idle.map(row)}</ul>}
        {working.length > 0 && (
          <div>
            <button
              type="button"
              className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1"
              aria-expanded={showWorking}
              onClick={() => setShowWorking((v) => !v)}
            >
              {showWorking ? <ChevronDown size={13} /> : <ChevronRight size={13} />}
              Agente trabalhando ({working.length}) — melhor não fechar
            </button>
            {showWorking && <ul className="mt-1.5 space-y-1.5">{working.map(row)}</ul>}
          </div>
        )}
        <SettingsHint>
          "Parado" é desde a última vez que o terminal usou o processador ou, com agente, desde que ele terminou o turno. Hibernar fecha o Claude
          e retoma a mesma conversa quando você abrir o terminal.
        </SettingsHint>
      </div>
    </AppSheet>
  );
}

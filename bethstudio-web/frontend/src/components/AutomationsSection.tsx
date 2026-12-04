import { useCallback, useEffect, useState } from "react";
import { Pencil, Play, Trash2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  AUTO_AGENTS,
  WEEKDAYS,
  describePrecheck,
  describeSchedule,
  formatWhen,
  newAutomation,
  resultLabel,
  validateAutomation,
  type AutoView,
  type Automation,
} from "@/lib/automations";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Retomar sessões > Automações agendadas (automations.go). Desligadas por padrão.

const input = "min-w-0 rounded border border-border bg-bg-term px-2 py-1 text-[12px]";

export function AutomationsSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<AutoView | null>(null);
  const [draft, setDraft] = useState<Automation | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const post = useCallback(
    (path: string, body: unknown, ok?: string) =>
      conn
        .api<AutoView>(`/api/automations${path}`, body)
        .then((v) => {
          setView(v);
          setErr(null);
          if (ok) onMessage(ok);
          return true;
        })
        .catch((e: unknown) => {
          setErr(e instanceof Error ? e.message : String(e));
          return false;
        }),
    [conn, onMessage],
  );

  useEffect(() => {
    const load = () =>
      conn
        .api<AutoView>("/api/automations")
        .then(setView)
        .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
    void load();
    const t = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(t);
  }, [conn]);

  if (!view) return <SettingsHint>{err ?? "Carregando as automações…"}</SettingsHint>;
  const firstShell = view.shells.find((s) => s.id.startsWith("wsl."))?.id ?? view.shells[0]?.id ?? "pwsh";
  const isWsl = (id: string) => id.startsWith("wsl.") || id.startsWith("container.");

  const save = () => {
    if (!draft) return;
    const bad = validateAutomation(draft);
    if (bad) {
      setErr(bad);
      return;
    }
    void post("/save", { item: draft }, "Automação salva").then((okay) => okay && setDraft(null));
  };
  const set = (patch: Partial<Automation>) => setDraft((d) => (d ? { ...d, ...patch } : d));

  return (
    <>
      <SettingsSectionLabel>Automações agendadas</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Automações agendadas"
          hint="Roda um prompt sozinho em horário fixo: abre um terminal com o agente escolhido, na pasta escolhida, e digita o prompt."
        >
          <SettingsSwitch on={view.enabled} onChange={(v) => void post("/enabled", { enabled: v }, v ? "Automações ligadas" : "Automações desligadas")} label="Automações agendadas" />
        </SettingsRow>
        {view.enabled && (
          <SettingsRow label="Limite de execuções por hora" hint="Somando todas as automações. Passou disso, a execução é pulada.">
            <input
              type="number"
              min={1}
              max={60}
              className={input + " w-16"}
              value={view.max_per_hour}
              onChange={(e) => void post("/enabled", { enabled: view.enabled, max_per_hour: Number(e.target.value) || view.max_per_hour })}
            />
          </SettingsRow>
        )}
      </SettingsGroup>
      <SettingsHint>
        Atenção: o <b>precheck por comando</b> e o <b>comando do agente</b> são comandos seus e rodam neste PC com as suas permissões; escreva só o que você
        confia. O prompt é só texto: o Studio nunca executa nada que venha da resposta do agente. O prompt só é digitado depois que o Studio reconhece o agente
        no terminal. O Studio precisa estar aberto (ou na bandeja) para a agenda andar; com o PC com processos demais (nível urgente) nada dispara.
      </SettingsHint>

      {view.items.length === 0 && !draft && <SettingsHint>Nenhuma automação ainda.</SettingsHint>}
      <div className="space-y-2">
        {view.items.map((a) => (
          <SettingsPanel key={a.id} className="flex items-start gap-3 text-[12px]">
            <div className="min-w-0 flex-1">
              <div className="font-medium text-text-1">
                {a.name} <span className="font-normal text-text-3">· {AUTO_AGENTS.find((x) => x.id === a.agent)?.label ?? a.agent}</span>
                {view.running.includes(a.id) && <span className="ml-2 text-accent">rodando…</span>}
              </div>
              <div className="text-text-2">
                {describeSchedule(a.schedule)} · {describePrecheck(a.precheck)}
              </div>
              <div className="truncate font-mono text-text-3" title={a.cwd}>
                {a.cwd || "(pasta padrão do shell)"}
              </div>
              {view.enabled && a.enabled && view.next[a.id] ? <div className="text-text-3">Próxima: {formatWhen(view.next[a.id])}</div> : null}
            </div>
            <SettingsSwitch on={a.enabled} onChange={(v) => void post("/toggle", { id: a.id, enabled: v })} label={`Ligar ${a.name}`} />
            <SettingsBtn onClick={() => void post("/run", { id: a.id }, "Executando…")} title="Executar agora (respeita trava, limite por hora e interruptor)">
              <Play size={12} className="mr-1 inline" />
              Executar agora
            </SettingsBtn>
            <button type="button" className="rounded p-1.5 text-text-2 hover:bg-bg-hover" title="Editar" onClick={() => (setDraft({ ...a }), setErr(null))}>
              <Pencil size={14} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-text-2 hover:bg-bg-hover hover:text-status-err"
              title="Apagar"
              onClick={() => {
                if (window.confirm(`Apagar a automação "${a.name}"?`)) void post("/delete", { id: a.id }, "Automação apagada");
              }}
            >
              <Trash2 size={14} />
            </button>
          </SettingsPanel>
        ))}
      </div>

      {!draft && (
        <div className="mt-2">
          <SettingsBtn onClick={() => (setDraft(newAutomation(firstShell)), setErr(null))}>Nova automação</SettingsBtn>
        </div>
      )}

      {draft && (
        <SettingsPanel className="mt-2 grid grid-cols-1 gap-2 text-[12px] sm:grid-cols-2">
          <input className={input} placeholder="Nome (ex.: Revisar PRs da manhã)" value={draft.name} onChange={(e) => set({ name: e.target.value })} />
          <select className={input} value={draft.agent} onChange={(e) => set({ agent: e.target.value })}>
            {AUTO_AGENTS.map((a) => (
              <option key={a.id} value={a.id}>
                {a.label}
              </option>
            ))}
          </select>
          <select className={input} value={draft.shell_id} onChange={(e) => set({ shell_id: e.target.value })}>
            {!view.shells.some((s) => s.id === draft.shell_id) && <option value={draft.shell_id}>{draft.shell_id}</option>}
            {view.shells.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </select>
          <input
            className={input + " font-mono"}
            placeholder={isWsl(draft.shell_id) ? "Pasta de trabalho (ex.: /home/…)" : "Pasta de trabalho (ex.: C:\\repo\\projeto)"}
            value={draft.cwd ?? ""}
            spellCheck={false}
            onChange={(e) => set({ cwd: e.target.value })}
          />
          <textarea
            className={input + " sm:col-span-2"}
            rows={4}
            placeholder="Prompt enviado ao agente (só texto)"
            value={draft.prompt}
            onChange={(e) => set({ prompt: e.target.value })}
          />
          <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <span className="text-text-2">Quando:</span>
            <select
              className={input}
              value={draft.schedule.kind}
              onChange={(e) => {
                const kind = e.target.value as Automation["schedule"]["kind"];
                set({ schedule: kind === "every" ? { kind, every_min: 60 } : kind === "cron" ? { kind, cron: "0 9 * * 1-5" } : { kind, time: "09:00", days: kind === "weekly" ? [1, 2, 3, 4, 5] : [] } });
              }}
            >
              <option value="daily">Todo dia</option>
              <option value="weekly">Dias da semana</option>
              <option value="every">A cada N minutos</option>
              <option value="cron">Cron (5 campos)</option>
            </select>
            {draft.schedule.kind === "every" && (
              <input
                type="number"
                min={1}
                className={input + " w-20"}
                value={draft.schedule.every_min ?? 60}
                onChange={(e) => set({ schedule: { kind: "every", every_min: Number(e.target.value) } })}
              />
            )}
            {(draft.schedule.kind === "daily" || draft.schedule.kind === "weekly") && (
              <input
                type="time"
                className={input}
                value={draft.schedule.time ?? "09:00"}
                onChange={(e) => set({ schedule: { ...draft.schedule, time: e.target.value } })}
              />
            )}
            {draft.schedule.kind === "weekly" &&
              WEEKDAYS.map((d, i) => {
                const on = draft.schedule.days?.includes(i) ?? false;
                return (
                  <label key={d} className="flex items-center gap-1">
                    <input
                      type="checkbox"
                      checked={on}
                      onChange={() => set({ schedule: { ...draft.schedule, days: on ? draft.schedule.days?.filter((x) => x !== i) : [...(draft.schedule.days ?? []), i] } })}
                    />
                    {d}
                  </label>
                );
              })}
            {draft.schedule.kind === "cron" && (
              <input
                className={input + " w-48 font-mono"}
                value={draft.schedule.cron ?? ""}
                spellCheck={false}
                onChange={(e) => set({ schedule: { kind: "cron", cron: e.target.value } })}
              />
            )}
            <span className="text-text-3">(fuso deste PC)</span>
          </div>
          <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
            <span className="text-text-2">Antes de rodar:</span>
            <select className={input} value={draft.precheck.kind} onChange={(e) => set({ precheck: { kind: e.target.value as Automation["precheck"]["kind"] } })}>
              <option value="none">Nada</option>
              <option value="command">Comando que deve sair com código 0</option>
              <option value="folder_free">Só se nenhum terminal usa a pasta</option>
              <option value="agent_idle">Só se o agente dessa pasta estiver ocioso</option>
            </select>
            {draft.precheck.kind === "command" && (
              <input
                className={input + " min-w-[16rem] flex-1 font-mono"}
                placeholder="ex.: git diff --quiet (roda neste PC, comando seu)"
                value={draft.precheck.command ?? ""}
                spellCheck={false}
                onChange={(e) => set({ precheck: { ...draft.precheck, command: e.target.value } })}
              />
            )}
          </div>
          <div className="flex flex-wrap items-center gap-3 sm:col-span-2">
            <label className="flex items-center gap-1">
              <input type="checkbox" checked={!!draft.reuse} onChange={(e) => set({ reuse: e.target.checked })} />
              Reaproveitar um terminal do agente, nessa pasta, que esteja esperando
            </label>
            <label className="flex items-center gap-1">
              Se o Studio estiver fechado no horário, rodar uma vez até
              <input
                type="number"
                min={0}
                max={1440}
                className={input + " w-16"}
                value={draft.catchup_min ?? 0}
                onChange={(e) => set({ catchup_min: Number(e.target.value) || 0 })}
              />
              min depois (0 = nunca)
            </label>
            <input
              className={input + " min-w-[12rem] flex-1 font-mono"}
              placeholder="Comando do agente (opcional, padrão: o nome do agente)"
              value={draft.command ?? ""}
              spellCheck={false}
              onChange={(e) => set({ command: e.target.value })}
            />
          </div>
          <div className="flex gap-2 sm:col-span-2">
            <SettingsBtn tone="accent" onClick={save}>
              Salvar
            </SettingsBtn>
            <SettingsBtn onClick={() => (setDraft(null), setErr(null))}>Cancelar</SettingsBtn>
          </div>
        </SettingsPanel>
      )}
      {err && <div className="mt-1 text-[12px] text-status-err">{err}</div>}

      <SettingsSectionLabel>Histórico de execuções</SettingsSectionLabel>
      {view.history.length === 0 ? (
        <SettingsHint>Nada executado ainda.</SettingsHint>
      ) : (
        <SettingsPanel className="space-y-1 text-[12px]">
          {view.history.map((r) => (
            <div key={r.id} className="flex gap-2">
              <span className="w-24 shrink-0 text-text-3">{formatWhen(r.at)}</span>
              <span className={r.result === "ok" ? "text-accent" : r.result === "falhou" ? "text-status-err" : "text-text-2"}>{resultLabel(r)}</span>
              <span className="truncate text-text-1">{r.name}</span>
              <span className="min-w-0 flex-1 truncate text-text-3" title={r.detail}>
                {r.detail}
              </span>
            </div>
          ))}
          <div className="pt-1">
            <SettingsBtn onClick={() => void post("/clear-history", {}, "Histórico limpo")}>Limpar histórico</SettingsBtn>
          </div>
        </SettingsPanel>
      )}
    </>
  );
}

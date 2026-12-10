import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { hibBlockLines, type HibView } from "@/lib/hibernate";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Sessões e processos > Hibernar agentes parados (hibernate.go). Desligado por padrão.
export function HibernateSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<HibView | null>(null);
  const [minutes, setMinutes] = useState("30");

  useEffect(() => {
    conn
      .api<HibView>("/api/hibernate")
      .then((v) => {
        setView(v);
        setMinutes(String(v.settings.minutes ?? 30));
      })
      .catch(() => setView(null));
  }, [conn]);

  // com a opção ligada, o resumo de "por que não hibernou" se atualiza enquanto a seção está aberta
  const on = !!view?.settings.on;
  useEffect(() => {
    if (!on) return;
    const t = window.setInterval(() => {
      conn
        .api<HibView>("/api/hibernate")
        .then((v) => setView(v))
        .catch(() => undefined);
    }, 10000);
    return () => window.clearInterval(t);
  }, [conn, on]);

  const s = view?.settings ?? {};
  const blocks = view ? hibBlockLines(view) : [];
  const diag = view?.diag;
  const save = (next: { on?: boolean; minutes?: number; no_claude?: boolean }, msg?: string) => {
    const body = { on: !!s.on, minutes: s.minutes ?? 30, no_claude: !!s.no_claude, ...next };
    conn
      .api<HibView>("/api/hibernate/settings", body)
      .then((v) => {
        setView(v);
        setMinutes(String(v.settings.minutes ?? 30));
        if (msg) onMessage(msg);
      })
      .catch((e: Error) => onMessage(e.message));
  };
  const commitMinutes = () => {
    const n = Math.round(Number(minutes));
    if (!Number.isFinite(n) || n < 5 || n > 1440) {
      setMinutes(String(s.minutes ?? 30));
      onMessage("Use de 5 a 1440 minutos.");
      return;
    }
    if (n !== s.minutes) save({ minutes: n }, `Hiberna depois de ${n} min parado`);
  };

  return (
    <>
      <SettingsSectionLabel>Hibernar agentes parados</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Hibernar agentes parados"
          hint="Um agente que terminou o turno, não espera nada de você e não está na tela sai depois de um tempo parado, para liberar memória. O terminal continua; ao abrir o terminal, o Studio volta a mesma sessão."
        >
          <SettingsSwitch
            on={!!s.on}
            disabled={view === null}
            onChange={(v) => save({ on: v }, v ? "Hibernar agentes parados: ligado" : "Hibernar agentes parados: desligado")}
            label="Hibernar agentes parados"
          />
        </SettingsRow>
        {s.on && (
          <>
            <SettingsRow label="Minutos parado antes de hibernar" hint="De 5 a 1440 (padrão 30).">
              <input
                type="number"
                min={5}
                max={1440}
                className="w-20 min-w-0 rounded border border-border bg-bg-term px-2 py-1 text-right text-[12px]"
                value={minutes}
                onChange={(e) => setMinutes(e.target.value)}
                onBlur={commitMinutes}
                onKeyDown={(e) => e.key === "Enter" && commitMinutes()}
                aria-label="Minutos parado antes de hibernar"
              />
            </SettingsRow>
            <SettingsRow label="Claude Code" hint="Volta com claude --resume e as mesmas opções (modelo, permissões).">
              <SettingsSwitch on={!s.no_claude} onChange={(v) => save({ no_claude: !v })} label="Hibernar o Claude Code" />
            </SettingsRow>
            <SettingsRow label="Codex" hint="Ainda não: o Studio não sabe qual sessão do Codex roda em cada terminal, então não teria como voltar.">
              <SettingsSwitch on={false} disabled onChange={() => undefined} label="Hibernar o Codex (indisponível)" />
            </SettingsRow>
            <SettingsRow label="Hibernados agora" hint="Terminais com o agente fora, esperando você abrir.">
              <span className="text-text-2">{view?.count ?? 0}</span>
            </SettingsRow>
            {diag && (
              <SettingsRow
                label="Por que não hibernaram"
                hint={`${diag.agents} terminais com agente; ${diag.ok} sem bloqueio agora${
                  diag.counting ? `, ${diag.counting} contando o tempo (o mais antigo há ${diag.oldest_min} min)` : ""
                }. Atualiza a cada 10 s.`}
              >
                <ul className="m-0 list-none p-0 text-right text-[12px] text-text-2" aria-label="Terminais por motivo de não hibernar">
                  {blocks.length === 0 && <li>nenhum bloqueio</li>}
                  {blocks.map((b) => (
                    <li key={b.reason + (b.detail ?? "")} title={b.detail}>
                      {b.reason}: {b.n}
                      {b.detail && <span className="text-text-3"> ({b.detail})</span>}
                    </li>
                  ))}
                </ul>
              </SettingsRow>
            )}
          </>
        )}
      </SettingsGroup>
      <SettingsHint>
        Só hiberna com tudo confirmado: o turno acabou (na tela e na conversa gravada), nada digitado na caixa, nenhum pedido de permissão,
        nenhum comando, subagente ou servidor rodando debaixo do agente, nenhuma mensagem na fila ou na ponte para ele, e ninguém olhando o terminal
        (janela principal, janela destacada, celular, Studio remoto ou chat). O agente sai com /exit; se não voltar ao shell em 60 s, o Studio desiste
        e avisa. Ao abrir o terminal (ou chegar mensagem pela fila ou pela ponte), o Studio digita o comando de Retomar sessões com as opções originais
        e espera o agente voltar; enquanto isso o terminal não aceita digitação (Ctrl+C passa). No máximo 2 por minuto. Para um terminal nunca
        hibernar, use "Nunca hibernar este terminal" no menu do terminal (botão direito).
      </SettingsHint>
    </>
  );
}

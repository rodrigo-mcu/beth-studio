import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { formatUSD } from "@/lib/voicePipeline";
import { parseLimit } from "@/lib/iaChat";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSwitch } from "./settings/SettingsUI";

interface Admin {
  ligado: boolean;
  gasto: { mes: string; limite_usd: number; gasto_usd: number; reservado_usd: number };
  gasto_erro?: string;
  conversas: number;
  pasta: string;
  provedores: { id: string; nome: string; liberado: boolean; motivo?: string }[];
}

/**
 * Configurações → Celular → Conversa com IA no app (phone_ia.go): ligar, limite do mês, provedores e apagar
 * tudo. Ligada por padrão. A conversa em si só existe no app.
 */
export function PhoneIAChatSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [st, setSt] = useState<Admin | null>(null);
  const [limit, setLimit] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [sure, setSure] = useState(false);

  useEffect(() => {
    let alive = true;
    conn
      .api<Admin>("/api/ia-chat")
      .then((r) => alive && setSt(r))
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [conn]);

  const post = async (path: string, body: unknown, ok: string) => {
    setBusy(true);
    try {
      setSt(await conn.api<Admin>(path, body));
      onMessage(ok);
    } catch (e) {
      onMessage((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const saveLimit = () => {
    if (limit === null || !st) return;
    const v = parseLimit(limit);
    setLimit(null);
    if (v === null) return onMessage("Digite um valor entre 0 e 1000.");
    if (v !== st.gasto.limite_usd) void post("/api/ia-chat", { limite_usd: v }, "Limite do mês salvo");
  };

  if (!st) return null;
  return (
    <details className="space-y-3">
      <summary className="cursor-pointer select-none">
        <span className="bt-settings-label inline">Conversa com IA no app</span>
      </summary>
      <SettingsHint>
        Uma conversa comum com um modelo, no app do celular. Usa o que este PC já tem ligado: a sua conta no Claude Code e no Codex, os provedores do
        Claude Studio e as chaves de API dos Provedores de IA.
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow label="Permitir a conversa com IA">
          <SettingsSwitch
            on={st.ligado}
            disabled={busy}
            onChange={(on) => void post("/api/ia-chat", { ligado: on }, on ? "Conversa com IA ligada" : "Conversa com IA desligada")}
            label="Permitir a conversa com IA no app"
          />
        </SettingsRow>
        <SettingsRow
          label="Limite por mês (US$)"
          hint={`Este mês: ${formatUSD(st.gasto.gasto_usd)}. Vale só para as chaves de API: ao chegar no limite, nada é enviado por elas. É uma estimativa: ponha um limite também no site do provedor.`}
        >
          <input
            aria-label="Limite por mês em dólares"
            inputMode="decimal"
            disabled={busy}
            value={limit ?? String(st.gasto.limite_usd).replace(".", ",")}
            className="w-20 bt-field bg-bg-term px-2 py-1 text-right text-[13px] text-text-1 outline-none"
            onChange={(e) => setLimit(e.target.value)}
            onBlur={saveLimit}
            onKeyDown={(e) => e.key === "Enter" && e.currentTarget.blur()}
          />
        </SettingsRow>
        {st.provedores.map((p) => (
          <SettingsRow key={p.id} label={p.nome} hint={p.motivo}>
            <SettingsSwitch
              on={p.liberado}
              disabled={busy}
              onChange={(on) => void post("/api/ia-chat", { liberados: { [p.id]: on } }, `${p.nome}: ${on ? "liberado" : "bloqueado"}`)}
              label={`Usar ${p.nome} na conversa com IA`}
            />
          </SettingsRow>
        ))}
      </SettingsGroup>
      {st.gasto_erro && <SettingsHint className="text-status-err">{st.gasto_erro}</SettingsHint>}
      <SettingsHint>
        As conversas ficam neste PC, sem cifra própria, em {st.pasta} ({st.conversas}).
      </SettingsHint>
      {st.conversas > 0 && (
        <div className="flex gap-2">
          <SettingsBtn
            disabled={busy}
            onClick={() => {
              if (!sure) return setSure(true);
              setSure(false);
              void post("/api/ia-chat/apagar", {}, "Conversas apagadas");
            }}
          >
            {sure ? "Apagar todas, sem volta" : "Apagar todas as conversas"}
          </SettingsBtn>
          {sure && <SettingsBtn onClick={() => setSure(false)}>Cancelar</SettingsBtn>}
        </div>
      )}
    </details>
  );
}

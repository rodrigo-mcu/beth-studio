import { useCallback, useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import {
  REDE_OFF,
  redeAllowedBy,
  redeCode,
  redeCodeOK,
  redeStateText,
  redeToggleReqs,
  redeUntil,
  type RedeFound,
  type RedeLocalRow,
  type RedePeer,
  type RedeView,
} from "@/lib/ponteRede";
import { redePeerLine } from "@/lib/ponteView";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";
import { AdvancedBox, StatusCard } from "./settings/StatusCard";

// Configurações › Ponte entre PCs (ponte_rede_api.go), página própria desde
// 2026-12-15: estado e Ligar/Desligar no topo, com os PCs pareados; passo a
// passo só sem PC pareado; nome, porta e rede em "Avançado". Opcional,
// desligada por padrão. Desenho:
// docs/superpowers/specs/2026-12-15-ponte-entre-pcs-design.md.

const input = "h-7 bt-field bg-bg-term px-2 text-[12px] text-text-1";

export function PonteRedeSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [v, setV] = useState<RedeView>(REDE_OFF);
  const [busy, setBusy] = useState("");
  const [name, setName] = useState("");
  const [port, setPort] = useState("");
  const [addr, setAddr] = useState("");
  const [code, setCode] = useState("");
  const [found, setFound] = useState<RedeFound[] | null>(null);
  const [fw, setFw] = useState("");

  // A ponte entre PCs anda por cima da ponte de agentes: com ela desligada,
  // a porta não abre (ponteRedeCfgFromSettings). Ligar aqui liga as duas.
  const [baseOn, setBaseOn] = useState(true);
  const load = useCallback(() => {
    conn
      .api<RedeView>("/api/ponte/rede")
      .then((r) => setV(r))
      .catch(() => undefined);
    conn
      .api<{ enabled: boolean }>("/api/ponte")
      .then((r) => setBaseOn(!!r.enabled))
      .catch(() => undefined);
  }, [conn]);

  useEffect(() => {
    load();
    const t = window.setInterval(load, 3000);
    return () => window.clearInterval(t);
  }, [load]);

  const post = async <T,>(path: string, body: unknown, label: string): Promise<T | null> => {
    setBusy(label);
    try {
      return await conn.api<T>(`/api/ponte/rede${path}`, body);
    } catch (e) {
      onMessage((e as Error).message || "Não deu certo");
      return null;
    } finally {
      setBusy("");
      load();
    }
  };

  const toggle = async (on: boolean) => {
    if (on && !baseOn) {
      try {
        await conn.api("/api/ponte/enable", { enabled: true });
      } catch (e) {
        onMessage(`Não consegui ligar a ponte de agentes: ${(e as Error).message}`);
        return;
      }
    }
    const r = await post<RedeView>("/ligar", { on }, "ligar");
    if (r) onMessage(on ? (baseOn ? "Ponte entre PCs ligada" : "Ponte de agentes e ponte entre PCs ligadas") : "Ponte entre PCs desligada (a porta foi fechada)");
  };

  const saveNamePort = async () => {
    const body: { name?: string; port?: number } = {};
    if (name.trim()) body.name = name.trim();
    if (port.trim()) body.port = Number(port);
    const r = await post<RedeView>("/ligar", body, "nome");
    if (r) {
      setName("");
      setPort("");
      onMessage("Salvo");
    }
  };

  const showCode = () => void post<{ code: string }>("/codigo", {}, "codigo");

  const search = async () => {
    const r = await post<{ found: RedeFound[] }>("/procurar", {}, "procurar");
    setFound(r?.found ?? []);
  };

  const pair = async () => {
    const r = await post<{ name: string; code: string }>("/parear", { addr, code }, "parear");
    if (r) {
      setCode("");
      onMessage(`Falta um passo: digite ${r.code} no PC de ${r.name}`);
    }
  };

  const firewall = async () => {
    const r = await post<{ ok: boolean; message: string }>("/firewall", {}, "firewall");
    if (r) setFw(r.message);
  };

  const paired = v.peers.filter((p) => p.state === "pareado");
  const isWin = v.platform === "windows";
  const netLabel = v.platform === "darwin" ? "Rede local do macOS" : isWin ? "Firewall do Windows" : "Firewall";
  const netHint =
    fw ||
    (v.platform === "darwin"
      ? "Na primeira vez, o macOS pergunta se o Beth Studio pode encontrar dispositivos na rede local: responda Permitir."
      : isWin
        ? "Cria a regra de entrada só para a rede local (pede permissão de administrador). Sem ela, o outro PC não alcança este."
        : "Se houver firewall, libere a porta da ponte só para a rede local.");
  const netButton = (
    <SettingsBtn onClick={() => void firewall()} disabled={busy === "firewall"}>
      {isWin ? "Liberar no firewall" : "Como liberar"}
    </SettingsBtn>
  );

  const pairBox = (
    <SettingsGroup>
      <SettingsRow
        label="Mostrar o código deste PC"
        hint={
          v.offer ? (
            <span>
              Digite no outro PC: <strong className="font-mono text-[14px] tracking-wider text-text-1">{v.offer}</strong> ({redeUntil(v.offer_exp)}). Endereço
              deste PC: <code>{v.addrs[0] ?? ""}</code>
            </span>
          ) : (
            "Um PC mostra o código e o outro digita; depois, o contrário. Vale 10 minutos."
          )
        }
      >
        <SettingsBtn onClick={showCode} disabled={busy === "codigo"}>
          {v.offer ? "Outro código" : "Mostrar código"}
        </SettingsBtn>
      </SettingsRow>
      <SettingsRow label="Digitar o código do outro PC" hint="Escolha o PC (Procurar) ou digite o endereço que aparece nele (IP:porta).">
        <SettingsBtn onClick={() => void search()} disabled={busy === "procurar"}>
          {busy === "procurar" ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : "Procurar na rede"}
        </SettingsBtn>
      </SettingsRow>
      {found && (
        <div className="px-3 pb-2 text-[12px] text-text-2">
          {found.length === 0 ? (
            "Nenhum Studio com a ponte entre PCs ligada respondeu. Digite o endereço que aparece no outro PC."
          ) : (
            <div className="flex flex-wrap gap-2">
              {found.map((f) => (
                <button key={f.id} type="button" className="bt-settings-btn" onClick={() => setAddr(f.addr)} title={f.addr}>
                  {f.name} {f.paired ? "(já pareado)" : ""}
                </button>
              ))}
            </div>
          )}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2 px-3 pb-3">
        <input className={cn(input, "w-44")} placeholder="192.168.0.10:47931" value={addr} onChange={(e) => setAddr(e.target.value)} aria-label="Endereço do outro PC" />
        <input
          className={cn(input, "w-28 font-mono uppercase")}
          placeholder="ABCD-EFGH"
          value={code}
          onChange={(e) => setCode(redeCode(e.target.value))}
          aria-label="Código do outro PC"
        />
        <SettingsBtn tone="accent" onClick={() => void pair()} disabled={!addr.trim() || !redeCodeOK(code) || busy === "parear"}>
          Parear
        </SettingsBtn>
      </div>
    </SettingsGroup>
  );

  const title = !v.on ? "Ponte entre PCs desligada" : v.listening ? "Ponte entre PCs ligada" : "Ponte entre PCs ligada, mas a porta não abriu";
  const detail = !v.on ? (
    <span>
      Liga os agentes deste PC aos de outro PC da mesma rede. Pareamento por código; o outro PC não vê nenhum terminal até você liberar.
      {!baseOn && " Usa a ponte de agentes, que está desligada: Ligar liga as duas."}
    </span>
  ) : v.listening ? (
    <span>
      Este PC aparece como <strong>{v.name}</strong> · <code>{v.addrs[0] ?? `porta ${v.port}`}</code>
      {paired.length === 0 ? " · nenhum PC pareado" : ""}
    </span>
  ) : (
    <span className="text-status-warn">{v.err || "A porta ainda não abriu."}</span>
  );

  return (
    <div className="space-y-5 text-[13px]">
      <StatusCard
        tone={!v.on ? "off" : v.listening ? "ok" : "warn"}
        title={title}
        detail={detail}
        action={
          <SettingsBtn tone={v.on ? undefined : "accent"} onClick={() => void toggle(!v.on)} disabled={busy === "ligar"}>
            {v.on ? "Desligar" : "Ligar"}
          </SettingsBtn>
        }
      >
        {v.on && v.peers.length > 0 && (
          <ul className="space-y-1 pl-5 text-[12px]">
            {v.peers.map((p) => {
              const l = redePeerLine(p);
              return (
                <li key={p.id} className="flex items-center gap-2">
                  <span aria-hidden className={cn("h-2 w-2 shrink-0 rounded-full", l.online ? "bg-status-ok" : "bg-text-3")} />
                  <strong className="text-text-1">{p.name}</strong>
                  <span className="text-text-2">{l.text}</span>
                </li>
              );
            })}
          </ul>
        )}
      </StatusCard>

      {v.on && v.listening && paired.length === 0 && (
        <div className="space-y-2">
          <SettingsSectionLabel>Falta configurar</SettingsSectionLabel>
          <ol className="list-decimal space-y-3 pl-5 text-[12px] text-text-2">
            <li>
              Libere a rede neste PC e no outro.
              <SettingsGroup className="mt-2">
                <SettingsRow label={netLabel} hint={netHint}>
                  {netButton}
                </SettingsRow>
              </SettingsGroup>
            </li>
            <li>
              Pareie com o outro PC (ele também precisa estar com a ponte entre PCs ligada).
              <div className="mt-2">{pairBox}</div>
            </li>
            <li>No cartão do PC pareado, libere os terminais que ele pode ver.</li>
          </ol>
        </div>
      )}

      {v.on &&
        v.peers.map((p) => <PeerCard key={p.id} conn={conn} peer={p} local={v.local} onMessage={onMessage} onDone={load} />)}

      {v.on && (
        <AdvancedBox>
          {v.listening && paired.length > 0 && (
            <div className="space-y-2">
              <SettingsSectionLabel>Parear com mais um PC</SettingsSectionLabel>
              {pairBox}
            </div>
          )}
          <div className="space-y-2">
            <SettingsSectionLabel>Este PC</SettingsSectionLabel>
            <SettingsGroup>
              <SettingsRow label="Nome e porta" hint={`Aparece como ${v.name || "…"} na porta ${v.port}. Mude só se houver conflito.`}>
                <input className={cn(input, "w-36")} placeholder={v.name} value={name} onChange={(e) => setName(e.target.value)} aria-label="Nome deste PC" />
                <input className={cn(input, "w-20")} placeholder={String(v.port)} value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))} aria-label="Porta" />
                <SettingsBtn onClick={() => void saveNamePort()} disabled={!name.trim() && !port.trim()}>
                  Salvar
                </SettingsBtn>
              </SettingsRow>
              {v.addrs.length > 1 && <SettingsRow label="Endereços" hint={<code>{v.addrs.join(", ")}</code>} />}
              {!(v.listening && paired.length === 0) && (
                <SettingsRow label={netLabel} hint={netHint}>
                  {netButton}
                </SettingsRow>
              )}
            </SettingsGroup>
          </div>
          <SettingsHint>
            O que chega de outro PC é aviso ou pergunta do agente de outra pessoa, nunca autorização. Desenho: pareamento mútuo por código, conexão cifrada (TLS
            com certificado de cada PC) e permissões por terminal.
          </SettingsHint>
        </AdvancedBox>
      )}
    </div>
  );
}

function PeerCard({
  conn,
  peer: p,
  local,
  onMessage,
  onDone,
}: {
  conn: Connection;
  peer: RedePeer;
  local: RedeLocalRow[];
  onMessage: (m: string) => void;
  onDone: () => void;
}) {
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [byName, setByName] = useState(false);

  const call = async (path: string, body: unknown, ok?: string) => {
    setBusy(true);
    try {
      await conn.api(`/api/ponte/rede${path}`, body);
      if (ok) onMessage(ok);
    } catch (e) {
      onMessage((e as Error).message || "Não deu certo");
    } finally {
      setBusy(false);
      onDone();
    }
  };

  const toggleRow = async (row: RedeLocalRow, on: boolean) => {
    for (const req of redeToggleReqs(p.id, row, p.allow, on, byName)) {
      await call("/permitir", req);
    }
  };

  const unpair = () => {
    if (!window.confirm(`Desfazer o pareamento com ${p.name}? Os agentes de lá saem da ponte deste PC e o outro PC é avisado.`)) return;
    void call("/desfazer", { peer: p.id }, `Pareamento com ${p.name} desfeito`);
  };

  return (
    <SettingsGroup>
      <SettingsRow
        label={
          <span>
            {p.name} <span className="font-mono text-[11px] text-text-3">({p.prefix}/…)</span>
          </span>
        }
        hint={
          <span>
            {redeStateText(p)} · <code>{p.addr}</code>
            {p.state === "pareado" && p.err ? ` · ${p.err}` : ""}
          </span>
        }
      >
        <SettingsBtn tone="danger" onClick={unpair} disabled={busy}>
          {p.state === "pareado" ? "Desfazer pareamento" : "Cancelar"}
        </SettingsBtn>
      </SettingsRow>

      {p.state === "esperando" && p.code && (
        <SettingsRow
          label={
            <span>
              Digite no PC de {p.name}: <strong className="font-mono text-[14px] tracking-wider">{p.code}</strong>
            </span>
          }
          hint={redeUntil(p.code_exp)}
        />
      )}

      {p.state === "digitar" && (
        <SettingsRow label={`Código que aparece no PC de ${p.name}`}>
          <input
            className={cn(input, "w-28 font-mono uppercase")}
            placeholder="ABCD-EFGH"
            value={code}
            onChange={(e) => setCode(redeCode(e.target.value))}
            aria-label={`Código de ${p.name}`}
          />
          <SettingsBtn tone="accent" disabled={!redeCodeOK(code) || busy} onClick={() => void call("/confirmar", { peer: p.id, code }, `Pareado com ${p.name}`)}>
            Confirmar
          </SettingsBtn>
        </SettingsRow>
      )}

      {p.state === "pareado" && (
        <>
          <SettingsRow
            label={`O que ${p.name} libera para você`}
            hint={
              p.agents.length === 0
                ? `Nada ainda: quem decide é o dono daquele PC.`
                : p.agents.map((a) => `${p.prefix}/${a.name}${a.online ? "" : " (fora)"}`).join(", ")
            }
          />
          <SettingsRow
            label={`Permissões da ponte entre PCs: o que ${p.name} vê aqui`}
            hint={`Cada terminal liberado aparece para os agentes de ${p.name} e pode receber e mandar mensagens para eles. Nenhum vem liberado.`}
          />
          <SettingsRow
            label="Liberar pelo nome"
            hint="Ligado: o próximo terminal que você liberar fica liberado pelo nome (continua liberado depois de restaurar ou de abrir uma sessão nova com o mesmo nome)."
          >
            <SettingsSwitch on={byName} onChange={setByName} label="Liberar pelo nome" />
          </SettingsRow>
          {local.length === 0 && <SettingsRow label="Nenhum terminal ou agente na ponte agora." />}
          {local.map((row) => {
            const by = redeAllowedBy(row, p.allow);
            const how = by.includes("name") ? "pelo nome" : by.includes("pane") ? "pelo terminal" : by.includes("id") ? "pelo agente" : "";
            return (
              <SettingsRow
                key={`${row.id ?? ""}#${row.pane ?? 0}`}
                label={
                  <span className={cn("flex items-center gap-2", !row.online && row.id && "opacity-70")}>
                    {row.pane ? <span className="text-[11px] text-text-3">#{row.pane}</span> : null}
                    <span className="font-mono">{row.name}</span>
                    {row.tool && <span className="text-[11px] text-text-3">{row.tool}</span>}
                  </span>
                }
                hint={[row.term && row.term !== row.name ? `terminal “${row.term}”` : "", row.folder ?? "", !row.id ? "sem agente na ponte agora" : "", how ? `liberado ${how}` : ""]
                  .filter(Boolean)
                  .join(" · ")}
              >
                <SettingsSwitch on={by.length > 0} onChange={(on) => void toggleRow(row, on)} label={`Liberar ${row.name} para ${p.name}`} disabled={busy} />
              </SettingsRow>
            );
          })}
          <SettingsRow
            label="Mostrar o estado dos terminais liberados"
            hint={`${p.name} vê se o agente daqui está trabalhando, esperando você ou parado (para saber por que não respondeu). Sem o texto da tela.`}
          >
            <SettingsSwitch
              on={!!p.allow.state}
              onChange={(on) => void call("/permitir", { peer: p.id, kind: "state", value: "", on })}
              label="Mostrar o estado dos terminais liberados"
              disabled={busy}
            />
          </SettingsRow>
        </>
      )}
    </SettingsGroup>
  );
}

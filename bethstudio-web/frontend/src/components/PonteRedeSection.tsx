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
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações › Ponte de agentes › Ponte entre PCs (ponte_rede_api.go).
// Opcional, desligada por padrão. Desenho:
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

  const load = useCallback(() => {
    conn
      .api<RedeView>("/api/ponte/rede")
      .then((r) => setV(r))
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
    const r = await post<RedeView>("/ligar", { on }, "ligar");
    if (r) onMessage(on ? "Ponte entre PCs ligada" : "Ponte entre PCs desligada (a porta foi fechada)");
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

  return (
    <div className="space-y-2">
      <SettingsSectionLabel>Ponte entre PCs (rede local)</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        Liga os agentes deste PC aos de outro PC da mesma rede (por exemplo, o MOBI-SERVER do Rodrigo avisa o MOBI-SERVER do Brian: “estou mexendo em X,
        cuidado com conflito”). Os dois PCs pareiam por código, cada um digitando o código do outro. Cada dono escolhe quais terminais o outro PC vê: nenhum
        até você liberar. O que chega de outro PC é aviso ou pergunta, nunca autorização.
      </SettingsHint>
      <SettingsGroup>
        <SettingsRow label="Ponte entre PCs" hint={v.on ? undefined : "A porta só abre com esta opção ligada."}>
          <SettingsSwitch on={v.on} onChange={(on) => void toggle(on)} label="Ponte entre PCs" disabled={busy === "ligar"} />
        </SettingsRow>
        {v.on && (
          <>
            <SettingsRow
              label="Este PC"
              hint={
                v.listening ? (
                  <span>
                    Aparece como <strong>{v.name}</strong>. Endereço{v.addrs.length > 1 ? "s" : ""}: <code>{v.addrs.join(", ") || `porta ${v.port}`}</code>
                  </span>
                ) : (
                  <span className="text-status-warn">{v.err || "A porta ainda não abriu."}</span>
                )
              }
            >
              <input className={cn(input, "w-36")} placeholder={v.name} value={name} onChange={(e) => setName(e.target.value)} aria-label="Nome deste PC" />
              <input className={cn(input, "w-20")} placeholder={String(v.port)} value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ""))} aria-label="Porta" />
              <SettingsBtn onClick={() => void saveNamePort()} disabled={!name.trim() && !port.trim()}>
                Salvar
              </SettingsBtn>
            </SettingsRow>
            <SettingsRow
              label={v.platform === "darwin" ? "Rede local do macOS" : "Firewall do Windows"}
              hint={
                fw ||
                (v.platform === "darwin"
                  ? "Na primeira vez, o macOS pergunta se o Beth Studio pode encontrar dispositivos na rede local: responda Permitir (Ajustes do Sistema › Privacidade e Segurança › Rede Local)."
                  : "Cria a regra de entrada só para a rede local (pede permissão de administrador). Sem ela, o outro PC não alcança este.")
              }
            >
              {v.platform !== "darwin" && (
                <SettingsBtn onClick={() => void firewall()} disabled={busy === "firewall"}>
                  Liberar no firewall
                </SettingsBtn>
              )}
            </SettingsRow>
          </>
        )}
      </SettingsGroup>

      {v.on && v.listening && (
        <>
          <SettingsGroup>
            <SettingsRow
              label="Parear com outro PC"
              hint="1. Um PC mostra o código e o outro digita. 2. Depois, o segundo mostra um código e o primeiro digita. O código vale 10 minutos."
            />
            <SettingsRow
              label="Mostrar o código deste PC"
              hint={
                v.offer ? (
                  <span>
                    Digite no outro PC: <strong className="font-mono text-[14px] tracking-wider text-text-1">{v.offer}</strong> ({redeUntil(v.offer_exp)}).
                    Endereço deste PC: <code>{v.addrs[0] ?? ""}</code>
                  </span>
                ) : (
                  "Para o outro PC digitar."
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

          {v.peers.map((p) => (
            <PeerCard key={p.id} conn={conn} peer={p} local={v.local} onMessage={onMessage} onDone={load} />
          ))}
        </>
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

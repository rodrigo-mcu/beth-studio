import { useEffect, useState } from "react";
import { GitMerge, UserRoundSearch } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  PONTE_CMD_OFF,
  REVIEW_TOOLS,
  conflictOpLabel,
  defaultReviewPick,
  ponteCmdPath,
  reviewBody,
  type PonteCmdView,
  type ReviewMode,
} from "@/lib/ponteCmd";
import "@/diffComments.css";

export type ReviewAgent = { pane: number; label: string; tool?: string };

/**
 * "Pedir revisão a outro agente" e "Ajudar a resolver conflitos" (ponte_comanda_wire.go).
 * Só aparece com Configurações > Ponte de agentes > Abrir e comandar agentes ligada.
 */
export function ReviewAskBox({
  conn,
  folder,
  file,
  agents = [],
  conflicts = [],
  op,
  readOnly = false,
}: {
  conn: Connection;
  /** pasta da guia, caminho que o Go abre */
  folder: string;
  /** revisar só este arquivo (relativo à raiz do repositório) */
  file?: string;
  /** agentes já abertos nesta pasta */
  agents?: ReviewAgent[];
  conflicts?: string[];
  op?: string;
  readOnly?: boolean;
}) {
  const [view, setView] = useState<PonteCmdView>(PONTE_CMD_OFF);
  const [open, setOpen] = useState<ReviewMode | null>(null);
  const [pick, setPick] = useState("");
  const [reply, setReply] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  useEffect(() => {
    if (!folder) return;
    let live = true;
    conn
      .api<PonteCmdView>(ponteCmdPath(folder))
      .then((v) => live && setView(v))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [conn, folder, open]);

  if (!view.comandar || !folder || readOnly) return null;
  const ponteAgents = view.ponte_agents ?? [];
  const start = (mode: ReviewMode) => {
    setNote("");
    if (open === mode) {
      setOpen(null);
      return;
    }
    setOpen(mode);
    setPick(mode === "conflitos" && agents.length > 0 ? `pane:${agents[0].pane}` : defaultReviewPick(agents.map((a) => a.tool ?? "")));
    setReply(mode === "revisar" ? (ponteAgents.find((a) => a.online)?.name ?? "") : "");
  };
  const send = async () => {
    if (!open || busy) return;
    const body = reviewBody({ folder, mode: open, pick, replyTo: reply, file });
    if (!body) return;
    setBusy(true);
    setNote("");
    try {
      const r = await conn.api<{ pane: number; name?: string; note?: string; warning?: string }>("/api/ponte/revisao", body);
      const who = body.pane !== undefined ? `terminal #${r.pane}` : `${r.name || body.tool} no terminal #${r.pane}`;
      setNote(`Enviado a ${who}${r.note ? `: ${r.note}` : ""}.${r.warning ? ` ${r.warning}` : ""}`);
    } catch (e) {
      setNote((e as Error).message || "Não consegui enviar.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="bt-dc-review" data-no-drag>
      <div className="bt-dc-actions" style={{ justifyContent: "flex-start", marginTop: 0 }}>
        <button type="button" className="bt-dc-btn" onClick={() => start("revisar")} title="Manda as mudanças desta pasta para outro agente revisar (só leitura)">
          <UserRoundSearch size={12} className="mr-1 inline" aria-hidden />
          Pedir revisão
        </button>
        {conflicts.length > 0 && (
          <button
            type="button"
            className="bt-dc-btn"
            onClick={() => start("conflitos")}
            title={`${conflicts.length} arquivo(s) em conflito (${conflictOpLabel(op)}): mandar a lista a um agente`}
          >
            <GitMerge size={12} className="mr-1 inline" aria-hidden />
            Ajudar a resolver conflitos
          </button>
        )}
      </div>
      {open && (
        <div className="bt-dc-send">
          <div className="bt-dc-note">
            {open === "revisar"
              ? `O revisor roda git diff ${file ? `em ${file}` : "nesta pasta"} e só lê: não altera arquivos nem faz commit.`
              : `${conflicts.length} arquivo(s) em conflito de ${conflictOpLabel(op)}. O agente resolve e explica; não faz commit nem --continue sem você pedir.`}
          </div>
          <label>
            {open === "revisar" ? "Revisor" : "Agente"}
            <select className="min-w-0 flex-1 rounded border border-border bg-bg-term px-1 py-0.5 text-[12px]" value={pick} onChange={(e) => setPick(e.target.value)}>
              {REVIEW_TOOLS.map((t) => (
                <option key={t.id} value={`new:${t.id}`}>
                  {t.label} novo, nesta pasta
                </option>
              ))}
              {agents.map((a) => (
                <option key={a.pane} value={`pane:${a.pane}`}>
                  {a.label} (já aberto, #{a.pane})
                </option>
              ))}
            </select>
          </label>
          {open === "revisar" && (
            <label>
              Devolver para
              <select className="min-w-0 flex-1 rounded border border-border bg-bg-term px-1 py-0.5 text-[12px]" value={reply} onChange={(e) => setReply(e.target.value)}>
                <option value="">só no terminal do revisor</option>
                {ponteAgents.map((a) => (
                  <option key={a.name} value={a.name}>
                    {a.name} pela ponte{a.online ? "" : " (fora agora: recebe quando voltar)"}
                  </option>
                ))}
              </select>
            </label>
          )}
          <div className="bt-dc-actions">
            <button type="button" className="bt-dc-btn" onClick={() => setOpen(null)}>
              Fechar
            </button>
            <button type="button" className="bt-dc-btn bt-dc-btn--pri" disabled={busy || !pick} onClick={() => void send()}>
              {open === "revisar" ? "Pedir revisão" : "Enviar"}
            </button>
          </div>
          {note && <div className="bt-dc-note">{note}</div>}
        </div>
      )}
    </div>
  );
}

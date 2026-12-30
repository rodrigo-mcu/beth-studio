import { useState } from "react";
import { Check, ChevronDown, Loader2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { isOpenAI, MODEL_TIP, paneOptions } from "@/lib/claudeStudio";
import { cstRefresh, openClaudeStudio, useCstPanes } from "@/lib/claudeStudioHook";
import { GlassMenu, MenuItem, MenuRule } from "./GlassMenu";

/** "Provedor: X" no cabeçalho e no chat, só nos terminais do perfil do Claude Studio. */
export function ClaudeStudioChip({ conn, pane, readOnly, onMessage }: { conn: Connection; pane: number; readOnly?: boolean; onMessage: (m: string) => void }) {
  const o = paneOptions(useCstPanes(conn), pane);
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const [busy, setBusy] = useState(false);
  if (!o) return null;
  const name = o.cur.name || "não definido";
  const use = (id: string, label: string) => {
    setAt(null);
    setBusy(true);
    conn
      .api("/api/claude-studio/use", { id, side: o.cur.side })
      .then(() => {
        cstRefresh(conn);
        onMessage(`${label} vale na próxima pergunta. ${MODEL_TIP}`);
      })
      .catch((e: Error) => onMessage(`Nada mudou. ${e.message}`))
      .finally(() => setBusy(false));
  };
  return (
    <>
      <button
        type="button"
        className="flex max-w-[200px] shrink-0 items-center gap-1 rounded-full border border-border px-2 py-0.5 text-[11px] text-text-2 hover:bg-bg-hover hover:text-text-1 disabled:hover:bg-transparent"
        title={busy ? "Testando antes de trocar…" : o.cur.router ? "Este Claude passa pelo Beth Studio Router" : "Provedor de API deste Claude. Clique para trocar."}
        aria-haspopup="menu"
        disabled={busy || readOnly}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setAt(at ? null : { x: r.left, y: r.bottom + 4 });
        }}
      >
        <span className="truncate">{busy ? "Testando…" : o.cur.router ? name : `Provedor: ${name}`}</span>
        {busy ? <Loader2 size={11} className="animate-spin motion-reduce:animate-none" /> : <ChevronDown size={11} />}
      </button>
      {at && (
        <GlassMenu x={at.x} y={at.y} onClose={() => setAt(null)} width={280} className="max-h-[60vh] overflow-y-auto text-[12.5px]">
          <div className="px-3 py-1 text-[11px] text-text-3">
            {o.cur.router ? "Escolha o modelo com /model. O provedor de cada modelo se escolhe no Router." : o.count > 1 ? `Vale para os ${o.count} terminais abertos deste perfil` : "Vale na próxima pergunta, com a conversa mantida"}
          </div>
          {(o.cur.router ? [] : o.options).map((p) => (
            <MenuItem
              key={p.id}
              icon={<span className="w-3.5 shrink-0">{p.current && <Check size={14} />}</span>}
              label={p.usable ? p.name : `${p.name} (${isOpenAI(p) ? "só pelo Router" : "sem chave"})`}
              title={p.model}
              disabled={!p.usable || p.current}
              onClick={() => use(p.id, p.name)}
            />
          ))}
          {!o.cur.router && <MenuRule />}
          <MenuItem
            icon={<span className="w-3.5 shrink-0" />}
            label={o.cur.router ? "Modelos e provedores…" : "Provedores…"}
            onClick={() => {
              setAt(null);
              openClaudeStudio();
            }}
          />
        </GlassMenu>
      )}
    </>
  );
}

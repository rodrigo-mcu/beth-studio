import { useContext, useEffect } from "react";
import { Brain, ChevronRight, FileText, Globe, ListChecks, Pencil, Search, SquareTerminal, Wrench, Sparkles } from "lucide-react";
import type { ChatBlock } from "@/lib/chat";
import { actionsSummary, clipResult, editStat, shortArg, toolKind, toolStatus, type ToolKind, type ToolStatus } from "@/lib/chatView";
import { dirLabel, editStatOf } from "@/lib/chatFiles";
import { actionVerb } from "@/lib/chatClean";
import { CopyBtn } from "./ChatCopy";
import { cn } from "@/lib/utils";
import { KeepCtx, useKept } from "./ChatKeep";
import { CleanCtx } from "./ChatClean";
import { FilesCtx } from "./ChatFiles";
import { SearchCtx } from "./ChatSearch";

// Ações do agente (arquivos lidos, comandos, buscas...) como "chips" de uma linha sob a bolha.
// Clicar abre a entrada e o resultado. Várias seguidas viram um grupo "N ações".

const ICON: Record<ToolKind, typeof FileText> = {
  read: FileText,
  edit: Pencil,
  bash: SquareTerminal,
  search: Search,
  web: Globe,
  task: ListChecks,
  other: Wrench,
};

const VERB: Record<ToolKind, string> = {
  read: "Ler",
  edit: "Editar",
  bash: "Comando",
  search: "Buscar",
  web: "Web",
  task: "Tarefa",
  other: "",
};

const STATUS_LABEL: Record<ToolStatus, string> = { running: "executando", ok: "concluído", err: "erro", none: "" };

function Dot({ status }: { status: ToolStatus }) {
  if (status === "none") return <span className="bc-dot" data-status="none" aria-hidden />;
  return <span className="bc-dot" data-status={status} role="img" aria-label={STATUS_LABEL[status]} title={STATUS_LABEL[status]} />;
}

/** A pasta do arquivo, em cinza, antes do nome (estilo Limpo). */
function ArgDir({ path }: { path: string }) {
  const env = useContext(FilesCtx);
  if (!/[\\/]/.test(path)) return null;
  const dir = dirLabel(env?.resolve(path) ?? path, env?.folder ?? "");
  return dir ? <span className="cl-dir">{dir}/</span> : null;
}

function Chip({ b, k }: { b: ChatBlock; k?: string }) {
  const [kept, setOpen] = useKept("chip", k ? [k] : undefined);
  const open = kept ?? false;
  const { active } = useContext(SearchCtx);
  const kind = toolKind(b.tool);
  const Icon = ICON[kind];
  const status = toolStatus(b);
  const arg = shortArg(kind, b.brief);
  const fluid = useContext(KeepCtx) !== null; // só o estilo Fluido fornece o contexto
  const stat = fluid ? editStatOf(b) : editStat(b); // no Fluido, a mesma conta da lista de arquivos
  const clean = useContext(CleanCtx);
  const label = clean ? actionVerb(b, clean.waiting) : VERB[kind] || b.tool || "Ferramenta";
  const shine = !!clean && status === "running" && !clean.waiting;
  const res = b.has_result ? clipResult(b.result || "", 6000) : null;
  return (
    <div className="bc-chipwrap" data-status={status} data-hit-block={active?.block === b || undefined}>
      <button type="button" className="bc-chip" aria-expanded={open} title={b.brief || undefined} onClick={() => setOpen(!open)}>
        <Icon size={clean ? 14 : 13} className="bc-chip-ico" aria-hidden />
        <span className={cn("bc-chip-verb", shine && "cl-shine")}>{label}</span>
        {clean && (kind === "read" || kind === "edit") && <ArgDir path={b.brief ?? ""} />}
        {arg && <span className="bc-chip-arg" data-kind={clean ? kind : undefined}>{arg}</span>}
        {stat && (
          <span className="bc-chip-diff" aria-label={`${stat.add} linhas postas, ${stat.del} tiradas`}>
            <span className="bc-add">+{stat.add}</span>
            {!(clean && stat.del === 0) && <span className="bc-del">−{stat.del}</span>}
          </span>
        )}
        <Dot status={status} />
        <ChevronRight size={12} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
      </button>
      {open && (
        <div className="bc-detail">
          {b.input && (
            <div className="bc-prewrap">
              <pre className="bc-pre">{b.input}</pre>
              <CopyBtn text={b.input} label="Copiar entrada" />
            </div>
          )}
          {res && (
            <pre className={cn("bc-pre", b.err && "bc-pre-err")}>
              {res.text || "(sem saída)"}
              {(res.cut || b.big) && "\n… (resultado grande: o resto está no terminal)"}
            </pre>
          )}
          {!b.input && !res && <div className="bc-pre-empty">Sem detalhes.</div>}
        </div>
      )}
    </div>
  );
}

/** `keys`: a chave de cada ação (só o Fluido usa: guarda o que foi aberto à mão). */
export function ActionRun({ blocks, keys }: { blocks: ChatBlock[]; keys?: string[] }) {
  const clean = useContext(CleanCtx) !== null;
  const [choice, setOpen] = useKept("run", keys);
  const store = useContext(KeepCtx);
  // uma ação aberta à mão que entrou num grupo "N ações" leva o grupo aberto junto
  const open = choice ?? !!(store && keys?.some((k) => store.get("chip", [k]) === true));
  const { active } = useContext(SearchCtx);
  const hasHit = !!active?.block && blocks.includes(active.block);
  useEffect(() => {
    if (hasHit) setOpen(true); // a busca achou uma ação dentro do grupo: abre
  }, [hasHit]);
  if (blocks.length === 1) return <Chip key={keys?.[0]} b={blocks[0]} k={keys?.[0]} />;
  const sum = actionsSummary(blocks);
  return (
    <div className="bc-chipwrap bc-run" data-status={sum.status}>
      <button type="button" className="bc-chip bc-chip-group" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Wrench size={clean ? 14 : 13} className="bc-chip-ico" aria-hidden />
        <span className="bc-chip-verb">{blocks.length} ações</span>
        <span className="bc-chip-arg">{sum.text}</span>
        <Dot status={sum.status} />
        <ChevronRight size={12} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
      </button>
      {open && (
        <div className="bc-run-list">
          {blocks.map((b, i) => (
            <Chip key={i} b={b} k={keys?.[i]} />
          ))}
        </div>
      )}
    </div>
  );
}

export function Thinking({ text, k }: { text: string; k?: string }) {
  const clean = useContext(CleanCtx);
  const [kept, setOpen] = useKept("think", k ? [k] : undefined);
  const open = kept ?? false;
  return (
    <div className="bc-think">
      <button type="button" className="bc-think-head" aria-expanded={open} onClick={() => setOpen(!open)}>
        {clean ? <Brain size={14} aria-hidden /> : <Sparkles size={12} aria-hidden />}
        Pensamento
        <ChevronRight size={12} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
      </button>
      {open && <div className="bc-think-body">{text}</div>}
    </div>
  );
}

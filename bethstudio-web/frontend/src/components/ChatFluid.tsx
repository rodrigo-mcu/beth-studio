import { createContext, memo, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { Segment } from "@/lib/chatView";
import { baseName, changesRest, workLabel, type TurnRow } from "@/lib/chatFluid";
import type { NoteRow } from "@/lib/chatMargin";
import { groupedCount, type ReplyMeta } from "@/lib/chatClean";
import type { Kept } from "@/lib/chatKept";
import { cn } from "@/lib/utils";
import { sameFiles } from "@/lib/chatFiles";
import { ActionRun, Thinking } from "./ChatActions";
import { CleanCtx, CleanMeta } from "./ChatClean";
import { CopyBtn } from "./ChatCopy";
import { ListenReply } from "./Listen";
import { ReplyButton } from "./ChatReply";
import { ChangedFiles } from "./ChatFiles";
import { KeepCtx, useKept } from "./ChatKeep";
import { MarginRow, NoteButton, NoteText, WorkRecord } from "./ChatMargin";
import { SearchCtx } from "./ChatSearch";
import { Foldable, Markdown } from "./ChatText";

// Estilo "Fluido" do chat (opcional; o padrão é Balões). Enquanto o agente trabalha, os passos aparecem ao
// vivo; quando ele responde, os passos recolhem numa linha e a resposta fica. A regra está em lib/chatFluid.ts.

export interface FluidEnv {
  /** esta mensagem chegou ao vivo e ainda não apareceu? */
  isNew: (itemId: string, key: string) => boolean;
  shown: (key: string) => void;
  /** a janela está acompanhando o fim da conversa */
  following: () => boolean;
  /** a pessoa abriu passos recolhidos */
  revealed: () => void;
}
export const FluidCtx = createContext<FluidEnv>({ isNew: () => false, shown: () => undefined, following: () => true, revealed: () => undefined });

const ANIM_MS = 220; // o mesmo tempo do CSS (.bc-fold-area)

/** Entrada animada, uma vez só, do que chega ao vivo. */
export function Enter({ id, itemId, className, children }: { id: string; itemId: string; className?: string; children: ReactNode }) {
  const env = useContext(FluidCtx);
  const [fresh] = useState(() => env.isNew(itemId, id));
  useEffect(() => env.shown(id), [env, id]);
  return (
    <div className={className} data-enter={fresh || undefined}>
      {children}
    </div>
  );
}

/** Abre e fecha com a altura animada. Fechado, o conteúdo nem é montado. */
function Collapse({ open, instant, children }: { open: boolean; instant: boolean; children: ReactNode }) {
  const [mounted, setMounted] = useState(open);
  const [tall, setTall] = useState(open);
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (open) {
      if (!mounted) {
        setMounted(true); // primeiro monta com altura zero; a passada seguinte abre
        return;
      }
      void box.current?.offsetHeight;
      setTall(true);
      return;
    }
    setTall(false);
    const t = window.setTimeout(() => setMounted(false), ANIM_MS);
    return () => window.clearTimeout(t);
  }, [open, mounted]);
  if (!mounted) return null;
  return (
    <div ref={box} className="bc-fold-area" data-open={tall || undefined} data-instant={instant || undefined}>
      <div className="bc-fold-clip">{children}</div>
    </div>
  );
}

const itemOf = (segKey: string) => segKey.slice(0, segKey.lastIndexOf(":"));

function Step({ s, ts, live, conn }: { s: Segment; ts?: string; live: boolean; conn: Connection }) {
  const clean = useContext(CleanCtx) !== null;
  if (s.kind === "thinking") return <Thinking text={s.text} k={s.key} />;
  if (s.kind === "text") {
    return (
      <div className="bc-say">
        <div data-seg={s.key}>
          <Foldable segKey={s.key} text={s.text}>
            <Markdown text={s.text} conn={conn} />
          </Foldable>
        </div>
        <span className="bc-say-tools">
          <CopyBtn text={s.text} />
          <ReplyButton id={s.key} text={s.text} ts={ts} />
        </span>
      </div>
    );
  }
  // ao vivo, a ação em curso sai do grupo "N ações" e fica à vista
  const all = s.blocks.map((b, i) => ({ b, k: s.keys[i] }));
  const running = live ? all.filter((x) => x.b.pending) : [];
  const rest = running.length ? all.filter((x) => !x.b.pending) : all;
  if (clean) {
    // Limpo: uma linha por ação; numa série longa, as primeiras ficam juntas
    const n = groupedCount(rest.length);
    return (
      <>
        {n > 0 && <ActionRun blocks={rest.slice(0, n).map((x) => x.b)} keys={rest.slice(0, n).map((x) => x.k)} />}
        {[...rest.slice(n), ...running].map((x) => (
          <ActionRun key={x.k} blocks={[x.b]} keys={[x.k]} />
        ))}
      </>
    );
  }
  return (
    <>
      {rest.length > 0 && <ActionRun blocks={rest.map((x) => x.b)} keys={rest.map((x) => x.k)} />}
      {running.map((x) => (
        <ActionRun key={x.k} blocks={[x.b]} keys={[x.k]} />
      ))}
    </>
  );
}

/** A pessoa abriu alguma coisa dentro destes passos? */
function openedInside(store: Kept | null, steps: Segment[]): boolean {
  return (
    !!store &&
    steps.some((s) =>
      s.kind === "actions" ? store.get("run", s.keys) === true || s.keys.some((k) => store.get("chip", [k]) === true) : store.get(s.kind === "text" ? "fold" : "think", [s.key]) === true,
    )
  );
}

interface TurnProps {
  row: TurnRow;
  conn: Connection;
  /** é a última linha da conversa: a resposta nasce sem dobra */
  last: boolean;
  /** "Passos do agente: Sempre abertos" */
  always: boolean;
  /** estilo Margem: os avisos internos deste turno (ausente = Fluido) */
  notes?: NoteRow[];
  /** estilo Limpo: modelo e tokens da última resposta */
  meta?: ReplyMeta;
}

const sameNotes = (a?: NoteRow[], b?: NoteRow[]) => a?.length === b?.length && (a ?? []).every((n, i) => n.item === b?.[i].item);

/** Os itens são os mesmos objetos entre consultas; o resto da linha sai deles e destes campos. */
function sameTurn(a: TurnProps, b: TurnProps): boolean {
  const x = a.row;
  const y = b.row;
  return (
    a.conn === b.conn &&
    a.last === b.last &&
    a.always === b.always &&
    sameNotes(a.notes, b.notes) &&
    a.meta?.model === b.meta?.model &&
    a.meta?.output === b.meta?.output &&
    x.key === y.key &&
    x.live === y.live &&
    x.open === y.open &&
    x.time === y.time &&
    x.filesPartial === y.filesPartial &&
    sameFiles(x.files, y.files) &&
    x.work?.ms === y.work?.ms &&
    x.work?.partial === y.work?.partial &&
    x.items.length === y.items.length &&
    x.items.every((it, i) => it === y.items[i])
  );
}

export const TurnView = memo(function TurnView({ row, conn, last, always, notes, meta }: TurnProps) {
  const env = useContext(FluidCtx);
  const store = useContext(KeepCtx);
  const { active } = useContext(SearchCtx);
  const ids = useMemo(() => row.items.map((i) => i.id), [row.items]);
  const [choice, setChoice] = useKept("work", ids); // o que a pessoa (ou a busca) escolheu
  const base = always || row.open;
  const [instant, setInstant] = useState(false);
  const [wasOpen, setWasOpen] = useState(base);
  const [openNote, setOpenNote] = useState("");
  if (wasOpen !== base) {
    setWasOpen(base);
    // o turno acabou com a pessoa lendo mais acima, ou com algo aberto por ela nos passos: não tira da frente dela
    if (!base && choice === null && (!env.following() || openedInside(store, row.steps))) setChoice(true);
  }
  const hit = !!active && row.steps.some((s) => (s.kind === "actions" ? !!active.block && s.blocks.includes(active.block) : !active.block && s.key === active.key));
  useLayoutEffect(() => {
    if (!hit) return;
    setInstant(true); // a busca rola até o trecho: a altura precisa estar pronta
    setChoice(true);
  }, [hit]);
  const open = choice ?? base;
  const { work, steps, answer } = row;

  const tsOf = (segKey: string) => row.items.find((i) => i.id === itemOf(segKey))?.ts;

  const list = steps.map((s) => (
    <Enter key={s.key} id={s.key} itemId={itemOf(s.key)}>
      <Step s={s} ts={tsOf(s.key)} live={row.live} conn={conn} />
    </Enter>
  ));

  const toggle = () => {
    setInstant(false);
    setChoice(!open);
    if (!open) env.revealed();
  };
  const body = (
    <>
      {work ? (
        <Collapse open={open} instant={instant}>
          <div className="bc-steps">{list}</div>
        </Collapse>
      ) : (
        list
      )}
      {answer.map((s) =>
        s.kind === "text" ? (
          <Enter key={s.key} id={s.key} itemId={itemOf(s.key)} className="bc-answer">
            <div data-seg={s.key}>
              <Foldable segKey={s.key} text={s.text} whole={last}>
                <Markdown text={s.text} conn={conn} />
              </Foldable>
            </div>
          </Enter>
        ) : null,
      )}
      {row.files.length > 0 && <ChangedFiles ids={ids} files={row.files} partial={row.filesPartial} />}
    </>
  );
  const answerText = answer.map((s) => (s.kind === "text" ? s.text : "")).join("\n\n");
  const tools = answer.length > 0 && (
    <>
      <CopyBtn text={answerText} label="Copiar resposta" />
      <ReplyButton id={answer[0].key} text={answerText} ts={tsOf(answer[answer.length - 1].key)} />
      <ListenReply id={row.key} segments={answer} />
    </>
  );

  if (notes) {
    const shown = notes.find((n) => n.key === openNote);
    return (
      <MarginRow
        kind="agent"
        live={row.live}
        last={last}
        log={
          <>
            {!row.live && row.time && <span className="mg-time">{row.time}</span>}
            {work && <WorkRecord work={work} live={row.live} open={open} onToggle={toggle} />}
            {notes.map((n) => (
              <NoteButton key={n.key} note={n.note} open={n.key === openNote} onToggle={() => setOpenNote(n.key === openNote ? "" : n.key)} />
            ))}
          </>
        }
      >
        {shown && <NoteText raw={shown.note.raw} />}
        {body}
        {!row.live && tools && <div className="mg-tools">{tools}</div>}
      </MarginRow>
    );
  }

  return (
    <div className="bc-turn" data-live={row.live || undefined}>
      {work && (
        <button type="button" className="bc-work" aria-expanded={open} title={work.files.length ? `Arquivos alterados:\n${work.files.join("\n")}` : undefined} onClick={toggle}>
          <ChevronRight size={14} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
          <span className="bc-work-text">
            {workLabel(work, row.live)}
            {work.errors > 0 && (
              <>
                , <span className="bc-work-err">{work.errors} com erro</span>
              </>
            )}
            {work.files.length > 0 && (
              <>
                , alterou <span className="bc-work-file">{baseName(work.files[0])}</span>
                {changesRest(work)}
              </>
            )}
          </span>
        </button>
      )}
      {body}
      {!row.live && (
        <div className="bc-turn-foot">
          {meta && <CleanMeta meta={meta} />}
          {row.time && <span>{row.time}</span>}
          {tools}
        </div>
      )}
    </div>
  );
}, sameTurn);

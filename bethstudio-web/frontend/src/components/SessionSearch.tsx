import { useCallback, useEffect, useRef, useState } from "react";
import { FileText, Loader2, Search, Trash2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  coverText,
  defaultScopes,
  deleteSession,
  foundText,
  highlightParts,
  scopeLabel,
  searchSessions,
  stateHelp,
  undoDelete,
  type SessGroup,
  type SessHit,
  type SessScopes,
  type SessSearchReq,
  type SessSearchResult,
  type SessState,
} from "@/lib/sessionSearch";
import { FloatingDialog } from "./settings/FloatingDialog";
import { SettingsBtn, SettingsHint } from "./settings/SettingsUI";

const STATE_CLASS: Record<SessState, string> = {
  ativa: "bg-status-ok/15 text-status-ok",
  hibernada: "bg-accent/15 text-accent-text",
  parada: "bg-status-warn/15 text-status-warn",
  encerrada: "bg-bg-hover text-text-2",
};

/** Apagar a conversa de uma sessão: pergunta, resultado e desfazer, no próprio cartão. */
type Del = { step: "ask" | "busy" | "gone"; undo?: string; err?: string };

/**
 * "Buscar nas sessões" (session_search.go): procura um texto em todas as sessões de Claude
 * Code abertas agora (WSL e Windows) e mostra em qual terminal ele aparece, com os trechos.
 * Só leitura. Os trechos são mostrados exatamente como estão (o dono quer ver o conteúdo);
 * nada vai para log em disco. É uma janela solta: arrasta, muda de tamanho e deixa o Studio
 * respondendo atrás dela, inclusive durante a busca. Cada resultado diz se a sessão está ativa;
 * a que não está pode ser apagada (session_delete.go), com desfazer.
 */
export function SessionSearch({
  conn,
  labelOf,
  onGoToPane,
  onClose,
}: {
  conn: Connection;
  /** nome do terminal como a barra mostra (nome do agente na ponte quando houver) */
  labelOf?: (pane: number) => string;
  onGoToPane?: (pane: number) => void;
  onClose: () => void;
}) {
  const [term, setTerm] = useState("");
  const [fold, setFold] = useState(true);
  const [word, setWord] = useState(false);
  const [regex, setRegex] = useState(false);
  const [scopes, setScopes] = useState<SessScopes>(defaultScopes);
  const [res, setRes] = useState<{ r: SessSearchResult; req: SessSearchReq } | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [closed, setClosed] = useState(true);
  const [dels, setDels] = useState<Record<string, Del | undefined>>({});
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => input.current?.focus(), []);

  const noScope = !scopes.conversa && !scopes.memoria && !scopes.instrucoes && !scopes.estado;

  const run = useCallback(() => {
    if (busy || !term.trim() || noScope) return;
    const req = { term, fold, word, regex, scopes, closed };
    setBusy(true);
    setErr(null);
    searchSessions(conn, req)
      .then((r) => {
        setDels({});
        setRes({ r, req });
      })
      .catch((e: unknown) => {
        setErr(e instanceof Error ? e.message : String(e));
        setRes(null);
      })
      .finally(() => setBusy(false));
  }, [conn, busy, term, fold, word, regex, scopes, closed, noScope]);

  const toggleScope = (k: keyof SessScopes) => setScopes((s) => ({ ...s, [k]: !s[k] }));

  const paneName = (g: SessGroup) => labelOf?.(g.pane) || (g.cwd ? g.cwd.split(/[\\/]/).filter(Boolean).pop() : "") || `Terminal ${g.pane}`;

  const hitLine = (h: SessHit, i: number, req: SessSearchReq) => (
    <li key={i} className="rounded border border-border bg-bg-panel px-2 py-1">
      <div className="flex flex-wrap items-baseline gap-x-2 text-[11px] text-text-3">
        <span className="font-medium text-text-2">{scopeLabel(h.scope)}</span>
        <span className="truncate">{h.file}</span>
        {h.role && <span>· {h.role}</span>}
        {h.date && <span>· {h.date}</span>}
        <span>· linha ~{h.line}</span>
      </div>
      <div className="mt-0.5 whitespace-pre-wrap break-words font-mono text-[12px] leading-snug text-text-1">
        {highlightParts(h.snippet, req).map((p, j) =>
          p.hit ? (
            <mark key={j} className="rounded bg-accent/30 px-0.5 text-text-1">
              {p.text}
            </mark>
          ) : (
            <span key={j}>{p.text}</span>
          ),
        )}
      </div>
    </li>
  );

  const keyOf = (g: SessGroup) => `${g.pane}-${g.session ?? ""}`;
  const setDel = (g: SessGroup, d: Del | undefined) => setDels((all) => ({ ...all, [keyOf(g)]: d }));
  const message = (e: unknown) => {
    const m = e instanceof Error ? e.message : String(e);
    return m.charAt(0).toUpperCase() + m.slice(1);
  };
  const erase = (g: SessGroup) => {
    setDel(g, { step: "busy" });
    deleteSession(conn, g)
      .then((r) => setDel(g, { step: "gone", undo: r.undo }))
      .catch((e: unknown) => setDel(g, { step: "ask", err: message(e) }));
  };
  const restore = (g: SessGroup, undo: string) => {
    undoDelete(conn, undo)
      .then(() => setDel(g, undefined))
      .catch((e: unknown) => setDel(g, { step: "gone", undo, err: message(e) }));
  };

  const deletion = (g: SessGroup, d: Del) => (
    <div className="space-y-2 rounded border border-border bg-bg-panel p-2 text-[12px] text-text-2">
      {d.step === "gone" ? (
        <div className="flex items-center gap-2">
          <span className="flex-1">Conversa apagada. Fica 30 dias na lixeira do Studio.</span>
          {d.undo && <SettingsBtn onClick={() => restore(g, d.undo!)}>Desfazer</SettingsBtn>}
        </div>
      ) : (
        <>
          <div>
            Apagar a conversa inteira de <b className="text-text-1">{paneName(g)}</b> ({g.sess_short})? Ela fica 30 dias na lixeira. A memória e as
            instruções do projeto continuam, e nenhum terminal é fechado.
          </div>
          <div className="flex gap-1.5">
            <SettingsBtn tone="danger" disabled={d.step === "busy"} onClick={() => erase(g)}>
              {d.step === "busy" ? "Conferindo…" : "Apagar conversa"}
            </SettingsBtn>
            <SettingsBtn disabled={d.step === "busy"} onClick={() => setDel(g, undefined)}>
              Cancelar
            </SettingsBtn>
          </div>
        </>
      )}
      {d.err && (
        <div className="text-status-err" role="alert">
          {d.err}
        </div>
      )}
    </div>
  );

  const group = (g: SessGroup, req: SessSearchReq) => {
    const del = dels[keyOf(g)];
    const gone = del?.step === "gone";
    // Studio antigo não manda "open": lá só havia terminais abertos
    const canGo = !!onGoToPane && g.open !== false;
    return (
      <li key={keyOf(g)} className="space-y-1.5 rounded border border-border bg-bg-2 p-2">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <button
            type="button"
            className="truncate text-left font-semibold text-text-1 enabled:hover:underline"
            title={canGo ? "Ir para o terminal" : undefined}
            disabled={!canGo}
            onClick={() => onGoToPane?.(g.pane)}
          >
            {paneName(g)}
          </button>
          {g.state && !gone && (
            <span className={`rounded px-1.5 py-[1px] text-[10.5px] font-semibold ${STATE_CLASS[g.state] ?? ""}`} title={stateHelp(g.state)}>
              {g.state}
            </span>
          )}
          {g.side && <span className="text-[11px] text-text-3">{g.side === "wsl" ? "WSL" : "Windows"}</span>}
          {g.profile && <span className="text-[11px] text-text-3">· perfil {g.profile}</span>}
          {g.sess_short && <span className="text-[11px] text-text-3">· {g.sess_short}</span>}
          <span className="text-[11px] text-accent-text">
            · {g.count} {g.count === 1 ? "ocorrência" : "ocorrências"}
          </span>
          <span className="ml-auto flex gap-1.5">
            {g.can_delete && !del && (
              <SettingsBtn title="Apagar a conversa desta sessão" onClick={() => setDel(g, { step: "ask" })}>
                <Trash2 size={12} /> Apagar
              </SettingsBtn>
            )}
            {canGo && <SettingsBtn onClick={() => onGoToPane!(g.pane)}>Ir para o terminal</SettingsBtn>}
          </span>
        </div>
        {del && deletion(g, del)}
        {!gone && g.note && <div className="text-[11px] text-status-warn">{g.note}</div>}
        {!gone && g.hits.length > 0 && <ul className="space-y-1">{g.hits.map((h, i) => hitLine(h, i, req))}</ul>}
        {!gone && g.count > g.hits.length && (
          <div className="text-[11px] text-text-3">… e mais {g.count - g.hits.length} (mostrando os primeiros trechos).</div>
        )}
      </li>
    );
  };

  return (
    <FloatingDialog
      title="Buscar nas sessões"
      icon={<Search size={15} className="text-text-2" />}
      className="flex max-h-[96vh] min-h-[240px] w-[min(620px,94vw)] min-w-[340px] max-w-[98vw] resize flex-col overflow-hidden"
      onClose={onClose}
      place={(w) => ({ x: window.innerWidth - w - 24, y: 64 })}
    >
      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-4 text-[13px]">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            run();
          }}
          className="space-y-2"
        >
          <div className="flex gap-2">
            <input
              ref={input}
              value={term}
              onChange={(e) => setTerm(e.target.value)}
              placeholder="texto ou termo (ex.: libblas)"
              className="min-w-0 flex-1 rounded border border-border bg-bg-panel px-2 py-1.5 text-text-1 outline-none focus:border-accent"
              aria-label="Texto a buscar"
            />
            <SettingsBtn disabled={busy || !term.trim() || noScope} onClick={run}>
              {busy ? <Loader2 size={14} className="animate-spin" /> : "Buscar"}
            </SettingsBtn>
          </div>
          <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-text-2">
            <label className="flex items-center gap-1.5">
              <input type="checkbox" checked={fold} onChange={() => setFold((v) => !v)} /> sem acento/maiúscula
            </label>
            <label className="flex items-center gap-1.5">
              <input type="checkbox" checked={word} onChange={() => setWord((v) => !v)} disabled={regex} /> palavra inteira
            </label>
            <label className="flex items-center gap-1.5">
              <input type="checkbox" checked={regex} onChange={() => setRegex((v) => !v)} /> expressão regular
            </label>
            <label className="flex items-center gap-1.5" title="Sessões de que o Claude já saiu, nos terminais deste Studio">
              <input type="checkbox" checked={closed} onChange={() => setClosed((v) => !v)} /> incluir encerradas
            </label>
          </div>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] text-text-2">
            <span className="text-text-3">Onde buscar:</span>
            {(["conversa", "memoria", "instrucoes", "estado"] as (keyof SessScopes)[]).map((k) => (
              <label key={k} className="flex items-center gap-1.5">
                <input type="checkbox" checked={scopes[k]} onChange={() => toggleScope(k)} /> {scopeLabel(k)}
              </label>
            ))}
          </div>
        </form>

        {err && <div className="text-status-err">{err}</div>}
        {busy && <SettingsHint>Buscando… Pode continuar usando os terminais.</SettingsHint>}
        {res && !busy && (
          <div className="space-y-2">
            <div className="flex items-center gap-2 text-[12px] text-text-2">
              <FileText size={13} className="text-text-3" />
              {foundText(res.r)}
              <span className="text-text-3">
                ({coverText(res.r)}, {res.r.scanned} arquivos, {(res.r.elapsed_ms / 1000).toFixed(1).replace(".", ",")} s)
              </span>
            </div>
            {res.r.partial && <div className="text-[12px] text-status-warn">{res.r.note || "Resultado parcial."}</div>}
            {res.r.groups.length > 0 && <ul className="space-y-2">{res.r.groups.map((g) => group(g, res.req))}</ul>}
          </div>
        )}
        {!res && !err && !busy && (
          <SettingsHint>
            Procura o texto em todas as sessões de Claude Code abertas agora (WSL e Windows): na conversa, na memória, nas instruções (CLAUDE.md,
            AGENTS.md) e no estado salvo. Lê só os arquivos das sessões abertas — o termo e os trechos não vão para log.
          </SettingsHint>
        )}
      </div>
    </FloatingDialog>
  );
}

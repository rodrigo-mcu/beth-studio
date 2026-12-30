import { useCallback, useEffect, useLayoutEffect, useRef, useState, type PointerEvent as RPointerEvent } from "react";
import { Check, Copy, History, Loader2, Mic, Pause, Play, RotateCcw, Send, Settings2, Trash2, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo } from "@/lib/types";
import { paneLabel } from "@/lib/panes";
import { loadPref, savePref } from "@/lib/filePreview";
import { SPEAK_POS_KEY, initialPos, isPos, keepInside, type Pos } from "@/lib/speakPos";
import { formatDuration, wordDiff } from "@/lib/voice";
import { formatLevelDb, levelHint } from "@/lib/micTuning";
import { MicInlineSelect, MicPicker } from "./MicPicker";
import { LevelScope } from "./LevelScope";
import { GainRow, ProcToggles } from "./SpeakParts";
import { errorRecovery, formatSeconds, formatUSD } from "@/lib/voicePipeline";
import type { SettingsSection } from "@/lib/settingsSection";
import { cn } from "@/lib/utils";
import { speakTitle, type Place } from "@/lib/speakTarget";
import { copyText } from "@/lib/clipboard";
import { preview, removeEntry } from "@/lib/speakHistory";
import { useSpeak } from "@/lib/useSpeak";

interface Props {
  conn: Connection;
  pane: number;
  info: PaneInfo | undefined;
  onClose: () => void;
  /** abre Configuracoes; secao "provedores" quando o erro e' de chave */
  onOpenSettings: (section?: SettingsSection) => void;
  onSent: (msg: string) => void;
  /**
   * "chat": o texto entra no campo do chat deste terminal (para revisar), em vez de ser colado no terminal.
   * Pode mudar com o diálogo aberto (a pessoa trocou de visão): vale o de quando o texto fica pronto.
   */
  target?: Place;
  /** abre sem gravar, no histórico e nos ajustes (pedido do microfone do chat) */
  settings?: boolean;
}

/**
 * Popup "Falar": grava, transcreve (e corrige, se ligado), mostra para
 * revisar e cola no terminal com `paste` SEM Enter final.
 *
 * A gravacao (lib/useSpeak.ts) comeca UMA vez ao abrir. Os callbacks do App mudam a cada
 * render (a tela atualiza o tempo todo): ficam em refs, para que isso nao
 * reinicie a gravacao — era o bug de "clico e nada chega": cada render
 * cancelava a gravacao e pedia o microfone de novo.
 *
 * A janela flutua, sem escurecer nem bloquear a tela, e se arrasta pelo
 * titulo: quem grava costuma estar lendo o que vai responder.
 */
export function SpeakDialog({ conn, pane, info, onClose, onOpenSettings, onSent, target = "terminal", settings = false }: Props) {  const s = useSpeak({ conn, pane, info, onClose, onSent, target, record: !settings });
  const { phase, snap, error, errorKind, elapsed, readout, tuning, scopeRef, silent, micName, mic, original, corrected, setCorrected, setOriginal, text, setText } = s;
  const { prefixOn, setPrefixOn, prefix, setPrefix, info2, workMs, streamText, warn, cost, overLimit, history, manualRetry, paused } = s;
  const { setGainDb, toggleProc, commit, send, start, stop, togglePause, cancel, retry, skip, retryCorrection, cancelManualRetry, changeMic, restartRecording } = s;
  const [showTuning, setShowTuning] = useState(false);
  const [showHistory, setShowHistory] = useState(settings);
  const [openId, setOpenId] = useState<string | null>(null);
  const [histNote, setHistNote] = useState("");

  // --- posição da janela (arrastar pelo título; lembra onde foi deixada) ------
  const boxRef = useRef<HTMLDivElement | null>(null);
  const posRef = useRef<Pos | null>(null);
  const [pos, setPos] = useState<Pos | null>(null);
  /** Põe a janela no lugar certo (salvo, ou o padrão) e a mantém dentro da tela. */
  const place = useCallback(() => {
    const el = boxRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const next = posRef.current
      ? keepInside(posRef.current, r.width, r.height, vw, vh)
      : initialPos(loadPref<Pos | null>(SPEAK_POS_KEY, null, (v): v is Pos => isPos(v)), r.width, r.height, vw, vh);
    posRef.current = next;
    setPos(next);
  }, []);
  // a altura muda a cada fase (gravando, revisando…): reencaixa antes de pintar
  useLayoutEffect(place, [place, phase]);
  useEffect(() => {
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [place]);
  const startMove = (e: RPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 || (e.target as Element).closest("button")) return; // botões do título não arrastam
    const el = boxRef.current;
    const start = posRef.current;
    if (!el || !start) return;
    e.preventDefault();
    const { width, height } = el.getBoundingClientRect();
    const sx = e.clientX;
    const sy = e.clientY;
    const head = e.currentTarget;
    head.setPointerCapture(e.pointerId);
    const move = (ev: PointerEvent) => {
      const n = keepInside({ x: start.x + ev.clientX - sx, y: start.y + ev.clientY - sy }, width, height, window.innerWidth, window.innerHeight);
      posRef.current = n;
      setPos(n);
    };
    const up = () => {
      head.removeEventListener("pointermove", move);
      head.removeEventListener("pointerup", up);
      head.removeEventListener("pointercancel", up);
      if (posRef.current) savePref(SPEAK_POS_KEY, posRef.current);
    };
    head.addEventListener("pointermove", move);
    head.addEventListener("pointerup", up);
    head.addEventListener("pointercancel", up);
  };

  const sttName = snap?.providers.find((p) => p.id === snap.settings.stt_provider)?.name ?? "";
  const llmName = snap?.settings.llm_enabled ? snap?.providers.find((p) => p.id === snap.settings.llm_provider)?.name : undefined;

  return (
    <div className="pointer-events-none fixed inset-0 z-[60]">
      <div
        ref={boxRef}
        style={{ left: pos?.x ?? 0, top: pos?.y ?? 0, visibility: pos ? "visible" : "hidden" }}
        className={cn(
          "pointer-events-auto absolute flex max-h-[84vh] flex-col overflow-hidden bt-dialog",
          // gravando: cartão compacto, para não cobrir o texto que se quer ler atrás
          phase === "recording" ? "w-[min(356px,94vw)]" : "w-[min(640px,94vw)]",
        )}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") cancel();
          if (e.key === "Enter" && e.ctrlKey && phase === "review") send(text, prefixOn, prefix);
        }}
      >
        <div
          className="flex cursor-move touch-none select-none items-center gap-2 border-b border-border px-4 py-2.5"
          onPointerDown={startMove}
          title="Arraste para mover a janela"
        >
          <Mic size={16} className="text-accent-text" />
          <div className="min-w-0 flex-1 truncate text-[15px] font-semibold text-text-1">{speakTitle(target, info ? paneLabel(info) : String(pane))}</div>
          <button
            className={cn("flex items-center gap-1 rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1", showHistory && "bg-bg-hover text-text-1")}
            title="Histórico das últimas transcrições"
            onClick={() => setShowHistory((v) => !v)}
          >
            <History size={15} />
            {history.length > 0 && <span className="text-[11px]">{history.length}</span>}
          </button>
          <button className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1" title="Configurar voz e provedores" onClick={() => onOpenSettings()}>
            <Settings2 size={15} />
          </button>
          <button className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1" title="Cancelar" onClick={cancel}>
            <X size={16} />
          </button>
        </div>
        <div className={cn("min-h-0 flex-1 overflow-y-auto", phase === "recording" ? "space-y-2 p-3" : "space-y-3 p-4")}>
          {phase === "loading" && <Busy text="Preparando…" />}
          {phase === "privacy" && snap && (
            <div className="space-y-3">
              <p className="text-text-1">
                O áudio gravado vai para <b>{sttName}</b>
                {llmName ? (
                  <>
                    {" "}
                    e o texto para <b>{llmName}</b>
                  </>
                ) : null}{" "}
                para ser transcrito. Nada é enviado ao terminal sem você ver (a não ser que ligue “enviar direto”).
              </p>
              <div className="flex gap-2">
                <button
                  className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover"
                  onClick={s.acceptPrivacy}
                >
                  Entendi, gravar
                </button>
                <button className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border" onClick={() => onOpenSettings()}>
                  Escolher provedor
                </button>
              </div>
            </div>
          )}
          {phase === "idle" && snap && (
            <div className="space-y-3">
              <div className="bt-field space-y-1 bg-bg-panel p-2">
                <div className="mb-1 text-[11px] text-text-3">Microfone e ajustes de áudio</div>
                <MicPicker conn={conn} value={mic} onChange={changeMic} withTest />
                <GainRow tuning={tuning} setGainDb={setGainDb} />
              </div>
              <ProcToggles tuning={tuning} toggleProc={toggleProc} />
              <div className="flex gap-2">
                <button className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover" onClick={s.record}>
                  Gravar
                </button>
                <button className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border" onClick={() => onOpenSettings()}>
                  Provedor de voz…
                </button>
              </div>
            </div>
          )}
          {(phase === "privacy" || phase === "error") && snap && (
            <div className="bt-field bg-bg-panel p-2">
              <div className="mb-1 text-[11px] text-text-3">Microfone</div>
              <MicPicker conn={conn} value={mic} onChange={changeMic} withTest />
            </div>
          )}
          {phase === "recording" && (
            <div className="flex flex-col items-center gap-2">
              <div className="flex w-full items-center gap-2 text-[13px] font-semibold text-text-1">
                <span className="relative inline-flex h-3 w-3 shrink-0">
                  {!paused && <span className="absolute inset-0 animate-ping rounded-full bg-[#DC2626] opacity-75" />}
                  <span className={cn("relative inline-flex h-3 w-3 rounded-full", paused ? "bg-status-warn" : "bg-[#DC2626]")} />
                </span>
                <span className="flex min-w-0 flex-1 items-center gap-1">
                  <span className="shrink-0">{paused ? "Pausado" : "Gravando"} ·</span>
                  {snap ? (
                    <MicInlineSelect className="flex-1" value={mic} onChange={changeMic} currentName={micName} />
                  ) : (
                    <span className="min-w-0 truncate" title={micName}>
                      {micName}
                    </span>
                  )}
                </span>
                <span className={cn("shrink-0 font-mono text-[18px]", paused ? "text-status-warn" : "text-text-1")}>{formatDuration(elapsed)}</span>
              </div>
              <div className="w-full space-y-1">
                <LevelScope ref={scopeRef} className="h-10" />
                {(() => {
                  const hint = levelHint(readout.hold);
                  return (
                    <div className="flex h-5 items-center justify-between gap-2 whitespace-nowrap text-[12px]">
                      <span
                        className={cn(
                          "min-w-0 truncate font-semibold",
                          hint.tone === "ok" && "text-status-ok",
                          hint.tone === "warn" && "text-status-warn",
                          hint.tone === "err" && "text-status-err",
                          hint.tone === "idle" && "text-text-3",
                        )}
                      >
                        {hint.text}
                      </span>
                      <span className="w-24 shrink-0 text-right font-mono text-text-2" title="Pico retido (dBFS). 0 dB é o máximo antes de estourar.">
                        pico {formatLevelDb(readout.hold)}
                      </span>
                    </div>
                  );
                })()}
                <GainRow tuning={tuning} setGainDb={setGainDb} />
                <button className="text-[11px] text-accent-text hover:underline" onClick={() => setShowTuning((v) => !v)}>
                  {showTuning ? "Esconder microfone e ajustes" : "Microfone e ajustes de áudio"}
                </button>
                {showTuning && snap && (
                  <div className="bt-field bg-bg-panel p-2">
                    <div className="mb-1 text-[11px] text-text-3">Microfone (trocar recomeça a gravação)</div>
                    <MicPicker conn={conn} value={mic} onChange={changeMic} withTest={false} />
                  </div>
                )}
                {showTuning && <ProcToggles tuning={tuning} toggleProc={toggleProc} />}
              </div>
              {/* espaço fixo para o aviso: a janela não muda de altura quando ele aparece */}
              <div className="flex h-7 w-full items-center justify-center">
                {paused ? (
                  <div className="w-full truncate rounded bg-status-warn/15 px-2 py-1 text-center text-[12px] font-semibold text-status-warn" title="O que for dito durante a pausa não entra na gravação">
                    Pausado — o que for dito agora não é gravado
                  </div>
                ) : silent ? (
                  <div className="w-full truncate rounded bg-status-warn/15 px-2 py-1 text-center text-[12px] font-semibold text-status-warn" title="Nenhum som captado — verifique o microfone selecionado">
                    Nenhum som captado — verifique o microfone
                  </div>
                ) : null}
              </div>
              <div className="flex w-full items-center justify-between gap-1.5">
                <div className="flex gap-1.5">
                <button
                  className={cn(
                    "flex items-center gap-1.5 rounded px-2.5 py-1 text-[12px] font-semibold",
                    paused ? "bg-status-ok text-white hover:opacity-90" : "bg-bg-hover text-text-1 hover:bg-border",
                  )}
                  onClick={togglePause}
                  title={paused ? "Voltar a gravar" : "Pausa a gravação: nada do que for dito entra no áudio"}
                >
                  {paused ? <Play size={13} fill="currentColor" /> : <Pause size={13} fill="currentColor" />} {paused ? "Continuar" : "Pausar"}
                </button>
                <button
                  className="flex items-center gap-1.5 rounded bg-bg-hover px-2.5 py-1 text-[12px] text-text-1 hover:bg-border"
                  onClick={restartRecording}
                  title="Descarta o que foi gravado até agora e começa de novo (útil quando a captação não pegou)"
                >
                  <RotateCcw size={13} /> Reiniciar
                </button>
                </div>
                <button className="flex items-center gap-1.5 rounded bg-[#DC2626] px-2.5 py-1 text-[12px] font-semibold text-white hover:bg-[#B91C1C]" onClick={stop} title="Para a gravação e transcreve (máx. 10 min por gravação)">
                  <Check size={14} strokeWidth={3} aria-hidden /> Transcrever
                </button>
              </div>
              {/* Cancelar sozinho, no meio e longe do Transcrever: evita o clique errado */}
              <button className="rounded bg-bg-hover px-4 py-1 text-[12px] text-text-1 hover:bg-border" onClick={cancel}>
                Cancelar
              </button>
            </div>
          )}
          {overLimit && phase !== "review" && <div className="rounded bg-status-warn/15 p-2 text-[12px] text-status-warn">{overLimit}</div>}
          {(phase === "transcribing" || phase === "correcting") && (
            <div className="space-y-3">
              <Busy
                text={`${phase === "transcribing" ? `Transcrevendo com ${sttName}` : `Corrigindo com ${llmName} (${snap?.settings.llm_model || "modelo padrão"})`}… ${formatSeconds(workMs)}`}
              />
              {phase === "correcting" && (
                <div className="min-h-[3rem] bt-field bg-bg-term p-2 text-[13px] text-text-1">
                  {snap?.settings.show_correction_stream && streamText ? (
                    <>
                      {streamText}
                      <span className="ml-0.5 inline-block h-3 w-1.5 animate-pulse bg-accent align-middle" />
                    </>
                  ) : (
                    <span className="text-text-3" title="Texto transcrito; troca pelo corrigido quando a correção terminar">
                      {original}
                    </span>
                  )}
                </div>
              )}
              <div className="flex justify-center gap-2">
                {snap?.settings.llm_enabled && !manualRetry && (
                  <button
                    className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover disabled:opacity-50"
                    disabled={s.skipping && phase === "transcribing"}
                    onClick={skip}
                    title="Usa o texto transcrito agora, sem esperar a correção"
                  >
                    Pular correção
                  </button>
                )}
                <button className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border" onClick={manualRetry ? cancelManualRetry : cancel}>
                  Cancelar
                </button>
              </div>
            </div>
          )}
          {phase === "error" &&
            (() => {
              const recovery = errorRecovery(errorKind, s.hasAudio);
              return (
                <div className="space-y-3">
                  <div className="rounded bg-status-err/10 p-2 text-status-err">{error}</div>
                  <div className="flex flex-wrap gap-2">
                    {recovery.authRequired ? (
                      <button className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover" onClick={() => onOpenSettings("provedores")}>
                        Configurar em Provedores de IA
                      </button>
                    ) : (
                      <>
                        {recovery.retry && (
                          <button className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover" onClick={retry}>
                            Tentar novamente
                          </button>
                        )}
                        {recovery.rerecord && snap && (
                          <button
                            className={
                              recovery.retry
                                ? "rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border"
                                : "rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover"
                            }
                            onClick={() => void start(snap, mic)}
                          >
                            Gravar de novo
                          </button>
                        )}
                        <button className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border" onClick={() => onOpenSettings()}>
                          Configurar
                        </button>
                      </>
                    )}
                    <button className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border" onClick={cancel}>
                      Descartar
                    </button>
                  </div>
                </div>
              );
            })()}
          {phase === "review" && (
            <div className="space-y-2">
              {warn && <div className="rounded bg-status-warn/15 p-2 text-[12px] font-semibold text-status-warn">{warn}</div>}
              {corrected !== null && corrected !== original && (
                <div className="bt-field bg-bg-panel p-2 text-[12px] leading-relaxed">
                  <div className="mb-1 flex items-center gap-2 text-[11px] text-text-3">
                    O que a correção mudou
                    <div className="flex-1" />
                    <button className="text-accent-text hover:underline" onClick={() => setText(text === original ? corrected : original)}>
                      {text === original ? "usar corrigido" : "usar original"}
                    </button>
                  </div>
                  {wordDiff(original, corrected).map((d, i) => (
                    <span
                      key={i}
                      className={cn(
                        d.kind === "added" && "rounded-sm bg-status-ok/20 text-text-1",
                        d.kind === "removed" && "text-text-3 line-through",
                        d.kind === "same" && "text-text-2",
                      )}
                    >
                      {d.text}
                    </span>
                  ))}
                </div>
              )}
              <label className="flex items-center gap-2 text-[12px] text-text-2">
                <input type="checkbox" checked={prefixOn} onChange={(e) => setPrefixOn(e.target.checked)} />
                Avisar o agente que veio de voz
              </label>
              {prefixOn && (
                <textarea
                  value={prefix}
                  onChange={(e) => setPrefix(e.target.value)}
                  className="h-14 w-full resize-y bt-field bg-bg-term p-2 text-[12px] text-text-2 outline-none"
                />
              )}
              <textarea
                autoFocus
                value={text}
                onChange={(e) => setText(e.target.value)}
                className="h-40 w-full resize-y bt-field bg-bg-term p-2 text-[13px] text-text-1 outline-none"
              />
              <div className="text-[11px] text-text-3">
                {info2}
                {cost !== null && ` · custo desta fala: ${formatUSD(cost)}`} · trechos marcados [? ] ficam para o agente ver a dúvida · {target === "chat" ? "entra no campo do chat, sem enviar" : "é colado sem Enter: confirme no próprio agente"}
              </div>
            </div>
          )}
          {showHistory && (
            <div className="bt-field bg-bg-panel">
              <div className="flex items-center gap-2 border-b border-border px-2 py-1.5 text-[11px] text-text-3">
                Últimas transcrições (guardadas só neste computador)
                <div className="flex-1" />
                {histNote && <span className="text-status-ok">{histNote}</span>}
                {history.length > 0 && (
                  <button className="text-accent-text hover:underline" onClick={() => commit(() => [])}>
                    limpar tudo
                  </button>
                )}
              </div>
              {history.length === 0 && <div className="p-3 text-[12px] text-text-3">Nada ainda: cada fala transcrita aparece aqui, mesmo se o envio falhar.</div>}
              <ul className="max-h-64 divide-y divide-border overflow-y-auto">
                {history.map((h) => (
                  <li key={h.id} className="p-2 text-[12px]">
                    <div className="flex items-center gap-2">
                      <button className="min-w-0 flex-1 truncate text-left text-text-1 hover:underline" title="Ver o texto inteiro" onClick={() => setOpenId(openId === h.id ? null : h.id)}>
                        {preview(h.text)}
                      </button>
                      <span className="shrink-0 text-[11px] text-text-3">
                        {new Date(h.at).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" })} · {h.text.length} car.{h.sent ? " · enviado" : ""}
                      </span>
                      <button
                        className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
                        title="Copiar o texto"
                        onClick={() => void copyText(h.text).then((ok) => { setHistNote(ok ? "copiado" : "não foi possível copiar"); window.setTimeout(() => setHistNote(""), 2000); })}
                      >
                        <Copy size={13} />
                      </button>
                      <button
                        className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1"
                        title={target === "chat" ? "Inserir de novo no campo do chat (sem o aviso de voz)" : "Colar de novo neste terminal (sem Enter e sem o aviso de voz)"}
                        onClick={() => send(h.text, false, "", h.id)}
                      >
                        <Send size={13} />
                      </button>
                      <button className="rounded p-1 text-text-2 hover:bg-bg-hover hover:text-text-1" title="Remover do histórico" onClick={() => commit((l) => removeEntry(l, h.id))}>
                        <Trash2 size={13} />
                      </button>
                    </div>
                    {openId === h.id && (
                      <textarea readOnly value={h.text} className="mt-2 h-40 w-full resize-y bt-field bg-bg-term p-2 text-[12px] text-text-1 outline-none" />
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
        {phase === "review" && (
          <div className="flex items-center gap-2 border-t border-border p-3">
            <button className="rounded px-3 py-1.5 text-text-2 hover:bg-bg-hover hover:text-text-1" onClick={cancel}>
              Descartar
            </button>
            {snap && (
              <button
                className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border"
                onClick={() => {
                  setCorrected(null);
                  setOriginal("");
                  setText("");
                  void start(snap, mic);
                }}
              >
                Gravar de novo
              </button>
            )}
            {snap?.settings.llm_enabled && original.trim() && (
              <button
                className="rounded bg-bg-hover px-3 py-1.5 text-text-1 hover:bg-border"
                onClick={retryCorrection}
                title="Reenvia o texto já transcrito para o corretor, sem gravar de novo"
              >
                Corrigir novamente
              </button>
            )}
            <div className="flex-1" />
            <button
              className="rounded bg-accent px-4 py-1.5 font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
              disabled={!text.trim()}
              onClick={() => send(text, prefixOn, prefix)}
              title={target === "chat" ? "Insere no campo do chat para revisar (Ctrl+Enter também)" : "Cola no terminal sem Enter (Ctrl+Enter também envia)"}
            >
              {target === "chat" ? "Inserir no chat" : "Enviar ao terminal"}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

function Busy({ text }: { text: string }) {
  return (
    <div className="flex items-center justify-center gap-2 py-8 text-text-2">
      <Loader2 size={16} className="animate-spin" /> {text}
    </div>
  );
}

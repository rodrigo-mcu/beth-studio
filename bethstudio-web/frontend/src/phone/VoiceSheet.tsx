import { useEffect, useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { AlertCircle, ChevronDown, CloudOff, Download, Mic, RotateCcw, Send, Square, Trash2, X } from "lucide-react";
import { clock } from "./audio";
import { WAVE_SLOTS, waveBars, type SheetView, type Wave } from "./dictation";

interface Props {
  view: SheetView;
  /** o microfone ainda está abrindo */
  starting: boolean;
  elapsedMs: number;
  /** null: o app não manda o nível do microfone (nada de onda inventada) */
  wave: Wave | null;
  /** título e explicação de "trabalhando" e de "não deu" */
  title: string;
  detail?: string;
  /** sem rede ou sem resposta: muda o ícone */
  waiting?: boolean;
  text: string;
  /** aviso na revisão (falha no envio, correção não aplicada…) */
  note: { text: string; err?: boolean } | null;
  /** linhas do que vai junto (aviso de voz, imagens) */
  extras: string[];
  sending: boolean;
  canSend: boolean;
  onText: (t: string) => void;
  onSend: () => void;
  /** ausentes = não se aplica agora */
  onStop?: () => void;
  onCancel?: () => void;
  onRedo?: () => void;
  onSkip?: () => void;
  onRaw?: () => void;
  onRetry?: () => void;
  onDownload?: () => void;
  onDiscard?: () => void;
  /** fecha a tela: o ditado continua no campo, embaixo do terminal */
  onMinimize?: () => void;
}

/** Gravação em tela cheia: grava, transcreve, mostra o texto para ler e editar, e só então envia. */
export function VoiceSheet(p: Props) {
  const ref = useRef<HTMLDivElement>(null);

  // A tela de trás fica parada e fora do leitor de tela; o teclado dela fecha.
  useEffect(() => {
    const back = document.querySelector<HTMLElement>(".p-col");
    back?.setAttribute("inert", "");
    return () => back?.removeAttribute("inert");
  }, []);
  // O botão tocado some quando a etapa muda: o foco volta para a tela (não para o texto, que abriria o teclado).
  useEffect(() => {
    const el = ref.current;
    if (el && !el.contains(document.activeElement)) el.focus({ preventScroll: true });
  }, [p.view]);

  const btn = (label: string, icon: ReactNode, on: (() => void) | undefined, cls = "", disabled = false) =>
    on && (
      <button type="button" className={`pv-btn ${cls}`} disabled={disabled} onClick={on}>
        {icon}
        {label}
      </button>
    );

  const bars = p.wave ? waveBars(p.wave) : null;
  const reading = p.view === "review" || p.view === "correcting";

  return createPortal(
    <div
      ref={ref}
      className="pv"
      data-view={p.view}
      role="dialog"
      aria-modal="true"
      aria-label="Ditado por voz"
      tabIndex={-1}
      onKeyDown={(e) => {
        if (e.key === "Escape" && p.onMinimize) p.onMinimize();
      }}
    >
      <header className="pv-head">
        <span className="pv-head__t" role="status">
          {p.view === "recording" && !p.starting && <span className="pv-dot" aria-hidden="true" />}
          {p.view === "recording" ? (p.starting ? "Abrindo o microfone…" : "Gravando") : p.view === "correcting" ? "Corrigindo…" : "Seu ditado"}
        </span>
        {p.onMinimize && (
          <button type="button" className="pv-min" onClick={p.onMinimize}>
            Ver terminal
            <ChevronDown size={18} aria-hidden="true" />
          </button>
        )}
      </header>

      {p.view === "recording" && (
        <div className="pv-main pv-rec">
          <div className="pv-time" role="timer" aria-label="Tempo de gravação">
            {clock(p.elapsedMs)}
          </div>
          {bars ? (
            <div className="pv-wave" aria-hidden="true">
              {Array.from({ length: WAVE_SLOTS }, (_, i) => (
                <span key={i} data-on={i < bars.length ? "" : undefined} style={{ height: `${i < bars.length ? Math.max(3, bars[i] * 100) : 3}%` }} />
              ))}
            </div>
          ) : (
            <Mic className="pv-mic" size={56} strokeWidth={1.5} aria-hidden="true" />
          )}
          {p.detail && <p className="pv-hint">{p.detail}</p>}
        </div>
      )}

      {(p.view === "working" || p.view === "problem") && (
        <div className="pv-main pv-state" role={p.view === "problem" ? "alert" : "status"}>
          {p.view === "problem" ? (
            <AlertCircle size={40} strokeWidth={1.6} className="pv-ico--err" aria-hidden="true" />
          ) : p.waiting ? (
            <CloudOff size={40} strokeWidth={1.6} className="pv-ico--wait" aria-hidden="true" />
          ) : (
            <span className="pv-spin" aria-hidden="true" />
          )}
          <strong className="pv-state__t">{p.title}</strong>
          {p.detail && <p className="pv-state__d">{p.detail}</p>}
        </div>
      )}

      {reading && (
        <div className="pv-main pv-read">
          <textarea
            className="pv-text"
            aria-label="Transcrição, toque para editar"
            value={p.text}
            readOnly={p.view === "correcting" || p.sending}
            onChange={(e) => p.onText(e.target.value)}
          />
          {p.note && (
            <p className={p.note.err ? "pv-note pv-note--err" : "pv-note"} role={p.note.err ? "alert" : "status"}>
              {p.note.text}
            </p>
          )}
          <div className="pv-foot-info">
            {p.extras.map((x) => (
              <span key={x}>{x}</span>
            ))}
            {p.onRaw && (
              <button type="button" className="pv-link" onClick={p.onRaw}>
                Voltar ao que foi transcrito
              </button>
            )}
          </div>
        </div>
      )}

      <footer className="pv-foot">
        {p.view === "recording" && btn("Parar", <Square size={20} fill="currentColor" aria-hidden="true" />, p.onStop, "pv-btn--rec", p.starting)}
        {p.view === "correcting" && btn("Pular correção", null, p.onSkip, "pv-btn--soft pv-btn--main")}
        {p.view === "review" && btn(p.sending ? "Enviando…" : "Enviar", <Send size={20} aria-hidden="true" />, p.onSend, "pv-btn--main", !p.canSend)}
        {p.view === "problem" && btn("Tentar de novo", <RotateCcw size={20} aria-hidden="true" />, p.onRetry, "pv-btn--main")}
        <div className="pv-row">
          {(p.view === "review" || p.view === "problem") &&
            btn(p.view === "problem" && !p.onRetry ? "Gravar de novo" : "Regravar", <Mic size={18} aria-hidden="true" />, p.onRedo, p.view === "problem" && !p.onRetry ? "pv-btn--main" : "pv-btn--soft", p.sending)}
          {p.view === "problem" && btn("Baixar", <Download size={18} aria-hidden="true" />, p.onDownload, "pv-btn--soft")}
          {p.view === "problem" && btn("Descartar", <Trash2 size={18} aria-hidden="true" />, p.onDiscard, "pv-btn--soft")}
          {p.view !== "problem" && btn("Cancelar", <X size={18} aria-hidden="true" />, p.onCancel, "pv-btn--soft", p.sending)}
        </div>
      </footer>
    </div>,
    document.querySelector(".p-app") ?? document.body,
  );
}

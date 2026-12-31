import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent, type MouseEvent as RMouseEvent, type MutableRefObject } from "react";
import { Check, Loader2, Mic, Pause, Play, RotateCcw, SlidersHorizontal } from "lucide-react";
import { SPEAK_REQUEST } from "@/lib/chatCompose";
import type { Connection } from "@/lib/connection";
import { audioInputs, micLabel, resolveMic, type MicChoice } from "@/lib/mic";
import { formatLevelDb, levelHint } from "@/lib/micTuning";
import type { SettingsSection } from "@/lib/settingsSection";
import { MIC_TAKEN, micOwner, parkedOf, subscribeParked } from "@/lib/speakSession";
import { useSpeak, type Phase, type Speak, type SpeakField } from "@/lib/useSpeak";
import { formatDuration, loadVoice, saveVoice } from "@/lib/voice";
import { errorRecovery, formatSeconds } from "@/lib/voicePipeline";
import { defaultMicLabel } from "@/lib/windowFrame";
import { cn } from "@/lib/utils";
import { GlassMenu, MenuItem, MenuRule } from "./GlassMenu";
import { LevelScope } from "./LevelScope";
import { MicInlineSelect, MicPicker, askMicNames, useMicDevices } from "./MicPicker";
import { GainRow, ProcToggles } from "./SpeakParts";
import "@/chatInput.css";

// Ditado dentro do campo do chat (e do Responder): o microfone com o menu do botão direito e a barra de gravação.
// Gravar, transcrever e corrigir é lib/useSpeak.ts, o mesmo da janela "Falar".

/** Configurações > seção: o App põe aqui como abrir (o chat fica fundo demais na árvore para receber por props). */
export const OPEN_SETTINGS = "bethstudio:open-settings";
const openSettings = (section: SettingsSection) => window.dispatchEvent(new CustomEvent(OPEN_SETTINGS, { detail: { section } }));

/** a seta de enviar durante a gravação */
export const DICT_SEND = "Transcrever e enviar";

export interface DictationCtl {
  on: boolean;
  recording: boolean;
  /** do microfone abrindo ao texto pronto; o aviso de privacidade e o erro, que esperam a pessoa, não contam */
  active: boolean;
  setPhase: (p: Phase) => void;
  /** clique no microfone: começa; gravando, transcreve */
  toggle: () => void;
  close: () => void;
  /** a seta de enviar: gravando, termina, transcreve e envia; true = o ditado cuidou do pedido */
  finish: () => boolean;
  /** o texto deste ditado vai ser enviado quando ficar pronto */
  sending: boolean;
  /** o mesmo, lido na hora (o texto fica pronto fora do desenho da tela) */
  willSend: () => boolean;
  /** o texto ficou pronto: diz se é para enviar, uma vez só */
  takeSend: () => boolean;
  /** Esc no campo: desiste do ditado; o campo fica como está */
  cancel: () => void;
  speak: MutableRefObject<Speak | null>;
  /** transcrevendo o que ficou para trás quando o campo saiu da tela */
  behind: boolean;
}

export function useDictation(key: string, onNote: (m: string) => void): DictationCtl {
  const [on, setOn] = useState(false);
  const [phase, setPhase] = useState<Phase>("loading");
  const [sending, setSending] = useState(false);
  const armed = useRef(false);
  const arm = (v: boolean) => {
    armed.current = v;
    setSending(v);
  };
  const speak = useRef<Speak | null>(null);
  const left = useSyncExternalStore(subscribeParked, () => parkedOf(key)?.state);
  // a transcrição falhou com o campo fora da tela: a barra volta com o erro e o mesmo áudio
  useEffect(() => {
    if (left === "failed") setOn(true);
  }, [left]);
  return {
    on,
    recording: on && phase === "recording",
    active: on && phase !== "privacy" && phase !== "error",
    setPhase,
    speak,
    behind: left === "working" && !on,
    sending: on && sending,
    willSend: () => armed.current,
    takeSend: () => {
      const v = armed.current;
      arm(false);
      return v;
    },
    finish: () => {
      if (armed.current) return true; // já vai: nem envia de novo, nem manda o campo sem o ditado
      if (speak.current?.phase !== "recording") return false;
      arm(true);
      speak.current.stop();
      return true;
    },
    cancel: () => speak.current?.cancel(),
    close: () => {
      arm(false);
      setPhase("loading");
      setOn(false);
    },
    toggle: () => {
      if (on) {
        if (speak.current?.phase === "recording") speak.current.stop();
        return;
      }
      const at = micOwner();
      if (at) return onNote(MIC_TAKEN[at]);
      if (left === "working") return onNote("Ainda transcrevendo o ditado anterior.");
      onNote("");
      setOn(true);
    },
  };
}

/** O microfone: clique grava aqui mesmo; botão direito (ou Shift+F10, ou seta para baixo) escolhe o microfone. */
export function MicButton({ conn, pane, ctl, size, className, disabled, onNote }: { conn: Connection; pane: number; ctl: DictationCtl; size: number; className: string; disabled?: boolean; onNote: (m: string) => void }) {
  const [menu, setMenu] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const recording = ctl.recording;
  const label = recording ? "Parar e transcrever" : "Ditar por voz";
  return (
    <>
      <button
        ref={btn}
        type="button"
        className={className}
        disabled={disabled}
        aria-label={label}
        aria-pressed={ctl.on}
        aria-haspopup="menu"
        aria-expanded={menu}
        title={recording ? label : "Ditar por voz: grava aqui e o texto entra onde está o cursor. Botão direito: trocar o microfone"}
        onClick={ctl.toggle}
        onContextMenu={(e: RMouseEvent) => {
          e.preventDefault();
          e.stopPropagation();
          setMenu(true);
        }}
        onKeyDown={(e) => {
          if (e.key !== "ArrowDown") return;
          e.preventDefault();
          setMenu(true);
        }}
      >
        <Mic size={size} />
      </button>
      {menu && (
        <MicMenu
          conn={conn}
          pane={pane}
          at={btn.current!.getBoundingClientRect()}
          speak={ctl.on ? ctl.speak.current : null}
          onNote={onNote}
          onClose={(back) => {
            setMenu(false);
            if (back) btn.current?.focus();
          }}
        />
      )}
    </>
  );
}

function MicMenu({ conn, pane, at, speak, onNote, onClose }: { conn: Connection; pane: number; at: DOMRect; speak: Speak | null; onNote: (m: string) => void; onClose: (back: boolean) => void }) {
  const { devices, refresh } = useMicDevices();
  const [saved, setSaved] = useState<MicChoice | null>(speak?.snap ? speak.mic : null);
  const box = useRef<HTMLDivElement>(null);
  const ins = audioInputs(devices);
  const noNames = ins.length > 0 && ins.every((d) => !d.label);
  const found = resolveMic(devices, saved ?? undefined);
  const current = saved?.id && found.found ? found.deviceId : "";
  useEffect(() => {
    if (saved) return;
    loadVoice(conn).then(
      (s) => setSaved({ id: s.settings.mic_device_id ?? "", label: s.settings.mic_label ?? "" }),
      () => undefined,
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [conn]);
  useEffect(() => box.current?.querySelector("button")?.focus(), []);

  const choose = (c: MicChoice) => {
    onClose(true);
    if (speak?.snap) return speak.changeMic(c); // gravando: recomeça com ele
    loadVoice(conn)
      .then((s) => saveVoice(conn, { ...s.settings, mic_device_id: c.id, mic_label: c.label }))
      .then(() => onNote(`Microfone: ${c.label || defaultMicLabel()}`))
      .catch((e: Error) => onNote(`O microfone não foi trocado: ${e.message}`));
  };
  const onKey = (e: KeyboardEvent) => {
    e.stopPropagation(); // o portal sobe pela árvore do React até os atalhos do chat
    if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      return onClose(true);
    }
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const all = [...(box.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + step + all.length) % all.length]?.focus();
  };
  const mark = (yes: boolean) => <span className="w-3.5 shrink-0">{yes && <Check size={14} aria-label="em uso" />}</span>;
  const rows = ins.length + 2 + (noNames ? 1 : 0);
  return (
    <GlassMenu x={at.left} y={at.top - rows * 31 - 42} onClose={() => onClose(false)} width={300} className="max-h-[60vh] overflow-y-auto text-[12.5px]">
      <div ref={box} role="menu" aria-label="Microfone" className="bd-menu" onKeyDown={onKey} onClick={(e) => e.stopPropagation()}>
        <div className="px-3 py-1 text-[11px] text-text-3">{speak?.phase === "recording" ? "Microfone (trocar recomeça a gravação)" : "Microfone"}</div>
        <MenuItem icon={mark(!!saved && !current)} label={defaultMicLabel()} onClick={() => choose({ id: "", label: "" })} />
        {ins.map((d, i) => (
          <MenuItem key={d.deviceId} icon={mark(d.deviceId === current)} label={micLabel(d, i)} title={micLabel(d, i)} onClick={() => choose({ id: d.deviceId, label: d.label })} />
        ))}
        {noNames && <MenuItem icon={mark(false)} label="Mostrar os nomes" onClick={() => void askMicNames(conn).then(refresh)} />}
        <MenuRule />
        <MenuItem
          icon={<SlidersHorizontal size={14} className="shrink-0" />}
          label="Ajustes de áudio e histórico…"
          onClick={() => {
            onClose(false);
            window.dispatchEvent(new CustomEvent(SPEAK_REQUEST, { detail: { pane } }));
          }}
        />
      </div>
    </GlassMenu>
  );
}

const stillMotion = () => !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

/** A gravação dentro da caixa do campo. Só existe enquanto se dita. */
export function DictationBar({ conn, pane, label, field, ctl, onNote }: { conn: Connection; pane: number; label?: string; field: SpeakField; ctl: DictationCtl; onNote: (m: string) => void }) {
  const s = useSpeak({ conn, pane, info: undefined, label, target: "chat", field, onClose: ctl.close, onSent: onNote });
  ctl.speak.current = s;
  const [tune, setTune] = useState(false);
  const main = useRef<HTMLButtonElement>(null);
  const [still] = useState(stillMotion);
  useEffect(
    () => () => {
      ctl.speak.current = null;
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );
  useEffect(() => {
    ctl.setPhase(s.phase);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [s.phase]);
  useEffect(() => main.current?.focus(), [s.phase]);
  // falhou: nada é enviado, e "Tentar novamente" só põe o texto no campo
  useEffect(() => {
    if (s.phase === "error") ctl.takeSend();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [s.phase]);
  const { phase, snap, paused } = s;
  const hint = levelHint(s.readout.hold);
  const stt = snap?.providers.find((p) => p.id === snap.settings.stt_provider);
  const llm = snap?.providers.find((p) => p.id === snap.settings.llm_provider);
  const history = () => window.dispatchEvent(new CustomEvent(SPEAK_REQUEST, { detail: { pane } }));
  const cancel = (
    <button type="button" className="bd-btn" onClick={s.cancel}>
      Cancelar
    </button>
  );
  let body;
  if (phase === "recording") {
    const warn = paused ? "Pausado: o que for dito agora não é gravado" : s.silent ? "Nenhum som captado: confira o microfone" : "";
    body = (
      <>
        <div className="bd-row">
          <span className="bd-dot" data-paused={paused || undefined} aria-hidden />
          <span className="bd-time" role="timer" aria-label={paused ? "Pausado" : "Gravando"}>
            {formatDuration(s.elapsed)}
          </span>
          {still ? (
            <span className="bd-still" aria-hidden>
              <i style={{ width: `${Math.round(s.readout.now * 100)}%` }} />
            </span>
          ) : (
            <LevelScope ref={s.scopeRef} className="bd-scope" />
          )}
          <span className="bd-hint" data-tone={hint.tone} title={`Pico ${formatLevelDb(s.readout.hold)}. 0 dB é o máximo antes de estourar.`}>
            {hint.text}
          </span>
        </div>
        <div className="bd-row bd-row--acts">
          <span className="bd-mic">
            <MicInlineSelect value={s.mic} onChange={s.changeMic} currentName={s.micName} className="min-w-0 flex-1" />
          </span>
          <button type="button" className="bd-btn" aria-expanded={tune} aria-label="Volume e ajustes de áudio" title="Volume e ajustes de áudio" onClick={() => setTune(!tune)}>
            <SlidersHorizontal size={13} />
          </button>
          <button type="button" className="bd-btn" onClick={s.togglePause}>
            {paused ? <Play size={12} fill="currentColor" /> : <Pause size={12} fill="currentColor" />} {paused ? "Continuar" : "Pausar"}
          </button>
          <button type="button" className="bd-btn" title="Descarta o que foi gravado até agora e começa de novo" onClick={s.restartRecording}>
            <RotateCcw size={12} /> Reiniciar
          </button>
          {cancel}
          <button ref={main} type="button" className="bd-btn bd-btn--rec" title="Para a gravação e põe o texto no campo (máx. 10 min por gravação)" onClick={s.stop}>
            <Check size={14} strokeWidth={3} aria-hidden /> Transcrever
          </button>
        </div>
        {warn && (
          <div className="bd-warn" role="status">
            {warn}
          </div>
        )}
        {tune && (
          <div className="bd-tune">
            <GainRow tuning={s.tuning} setGainDb={s.setGainDb} />
            <ProcToggles tuning={s.tuning} toggleProc={s.toggleProc} />
            <button type="button" className="bd-link" onClick={history}>
              Histórico das transcrições
            </button>
          </div>
        )}
      </>
    );
  } else if (phase === "privacy") {
    body = (
      <>
        <p className="bd-text">
          O áudio gravado vai para <b>{stt?.name ?? "o provedor de voz"}</b>
          {snap?.settings.llm_enabled && llm ? (
            <>
              {" "}
              e o texto para <b>{llm.name}</b>
            </>
          ) : null}
          , para ser transcrito. O texto entra no campo para você revisar; ele só é enviado sozinho se você clicar em Enviar durante a gravação.
        </p>
        <div className="bd-row bd-row--end">
          <button type="button" className="bd-btn" onClick={() => openSettings("ditado")}>
            Escolher provedor
          </button>
          {cancel}
          <button ref={main} type="button" className="bd-btn bd-btn--go" onClick={s.acceptPrivacy}>
            Entendi, gravar
          </button>
        </div>
      </>
    );
  } else if (phase === "error") {
    const r = errorRecovery(s.errorKind, s.hasAudio);
    body = (
      <>
        <p className="bd-text bd-text--err" role="alert">
          {r.authRequired ? `O provedor de voz${stt ? ` (${stt.name})` : ""} não está configurado ou recusou a chave. ` : ""}
          {(s.error ?? "").trim().replace(/([\p{L}\d])$/u, "$1.")}
          {s.hasAudio && " O áudio está guardado."}
        </p>
        {snap && !s.hasAudio && <MicPicker conn={conn} value={s.mic} onChange={s.changeMic} />}
        <div className="bd-row bd-row--end">
          <button type="button" className="bd-btn" onClick={() => openSettings(r.authRequired ? "provedores" : "ditado")}>
            {r.authRequired ? "Configurar o provedor" : "Configurar"}
          </button>
          <button type="button" className="bd-btn" onClick={s.cancel}>
            Descartar
          </button>
          {snap && (
            <button ref={s.hasAudio ? undefined : main} type="button" className={cn("bd-btn", !s.hasAudio && "bd-btn--go")} onClick={() => void s.start(snap, s.mic)}>
              Gravar de novo
            </button>
          )}
          {s.hasAudio && snap && (
            <button ref={main} type="button" className="bd-btn bd-btn--go" onClick={s.retry}>
              Tentar novamente
            </button>
          )}
        </div>
      </>
    );
  } else {
    const text = phase === "transcribing" ? `Transcrevendo${stt ? ` com ${stt.name}` : ""}… ${formatSeconds(s.workMs)}` : phase === "correcting" ? `Corrigindo${llm ? ` com ${llm.name}` : ""}… ${formatSeconds(s.workMs)}` : "Abrindo o microfone…";
    body = (
      <div className="bd-row">
        <Loader2 size={14} className="shrink-0 animate-spin motion-reduce:animate-none" aria-hidden />
        <span className="bd-grow" role="status">
          {text}
          {ctl.sending && "; envia ao terminar"}
        </span>
        {phase === "correcting" && (
          <button type="button" className="bd-btn" title="Usa o texto transcrito agora, sem esperar a correção" onClick={s.skip}>
            Pular correção
          </button>
        )}
        {cancel}
      </div>
    );
  }
  return (
    <div
      className="bd-bar"
      role="group"
      aria-label="Ditado por voz"
      data-phase={phase}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        e.preventDefault();
        e.stopPropagation();
        s.cancel();
      }}
    >
      {body}
    </div>
  );
}

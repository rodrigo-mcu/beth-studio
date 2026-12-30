import { useCallback, useEffect, useRef, useState } from "react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo } from "@/lib/types";
import { paneLabel } from "@/lib/panes";
import { loadPref, savePref } from "@/lib/filePreview";
import { MAX_RECORD_MS, composeMessage, isLongPaste, loadVoice, micErrorMessage, pasteAsFile, saveVoice, type VoiceSnapshot } from "@/lib/voice";
import { SILENCE_LEVEL, SilenceWatch, audioConstraints, blobProblem, micLog, pickMimeType, resolveMic, type MicChoice, type MicDevice } from "@/lib/mic";
import { DEFAULT_TUNING, MIC_TUNING_KEY, CaptureWatch, PeakHold, dbToGain, gainToDb, isMicTuning, hasSound, normalizeTuning, peakOf, rmsOfFloat, type MicTuning } from "@/lib/micTuning";
import { RecClock } from "@/lib/recClock";
import { defaultMicLabel } from "@/lib/windowFrame";
import { useMuteListening } from "@/components/Listen";
import type { ScopeHandle } from "@/components/LevelScope";
import { VoiceError, correctStreaming, correctTimeoutMs, formatSeconds, formatUSD, transcribe, type VoiceErrorKind } from "@/lib/voicePipeline";
import { CHAT_INSERT } from "@/lib/chatCompose";
import { deliverToChat, type Place } from "@/lib/speakTarget";
import { reportDiag } from "@/lib/diagReport";
import { SPEAK_HISTORY_KEY, addEntry, isEntryList, newEntryId, updateEntry, type SpeakEntry } from "@/lib/speakHistory";
import { MIC_TAKEN, claimMic, micOwner, park, releaseMic, takeParked } from "@/lib/speakSession";

// Gravar, transcrever e corrigir uma fala: a mesma máquina para a janela "Falar" (SpeakDialog) e para o ditado
// dentro do campo do chat (Dictation). Quem usa desenha; aqui não há tela.

const loadHistory = () => loadPref<SpeakEntry[]>(SPEAK_HISTORY_KEY, [], isEntryList);

/** Havia som na gravação? Pelo próprio áudio: a captação recomeçada grava sem medidor. Sem conseguir ler, vale que sim. */
async function blobHasSound(blob: Blob, log: (m: string) => void): Promise<boolean> {
  try {
    const audio = await new OfflineAudioContext(1, 1, 16000).decodeAudioData(await blob.arrayBuffer());
    return hasSound(audio.getChannelData(0), SILENCE_LEVEL);
  } catch (e) {
    log(`não deu para conferir se havia som (${(e as Error).name})`);
    return true;
  }
}

export type Phase = "loading" | "idle" | "privacy" | "recording" | "transcribing" | "correcting" | "review" | "error";

/** Ditado dentro de um campo: o texto pronto entra nele, sem a tela de revisão. */
export interface SpeakField {
  /** de quem é o ditado, para achar de novo o que ficou para trás */
  key: string;
  insert: (msg: string, body: string, notice: string, heard: boolean) => void;
  /** o texto vai ser enviado sem revisão: confere se havia som, porque o provedor inventa texto no silêncio */
  willSend?: () => boolean;
  /** o campo saiu da tela no meio: para onde vai o texto quando ele ficar pronto */
  whenGone: (msg: string, body: string, notice: string) => void;
}

export interface SpeakOptions {
  conn: Connection;
  pane: number;
  info: PaneInfo | undefined;
  onClose: () => void;
  onSent: (msg: string) => void;
  target: Place;
  /** false = abre sem gravar (histórico e ajustes) */
  record?: boolean;
  field?: SpeakField;
  /** nome do terminal no histórico, quando não há `info` */
  label?: string;
}

export type Speak = ReturnType<typeof useSpeak>;

export function useSpeak({ conn, pane, info, onClose, onSent, target, record = true, field, label }: SpeakOptions) {
  const [phase, setPhase] = useState<Phase>("loading");
  const [snap, setSnap] = useState<VoiceSnapshot | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [errorKind, setErrorKind] = useState<VoiceErrorKind>("");
  const errorRef = useRef<{ text: string; kind: VoiceErrorKind } | null>(null);
  errorRef.current = phase === "error" ? { text: error ?? "", kind: errorKind } : null;
  const lastAudio = useRef<{ blob: Blob; audioMs: number } | null>(null); // p/ "Tentar novamente" sem regravar
  const [elapsed, setElapsed] = useState(0);
  const [readout, setReadout] = useState<{ hold: number; now: number }>({ hold: 0, now: 0 });
  const [tuning, setTuning] = useState<MicTuning>(() => normalizeTuning(loadPref<MicTuning>(MIC_TUNING_KEY, DEFAULT_TUNING, isMicTuning)));
  const tuningRef = useRef(tuning);
  tuningRef.current = tuning;
  const scopeRef = useRef<ScopeHandle>(null);
  const gainRef = useRef<GainNode | null>(null);
  const trackRef = useRef<MediaStreamTrack | null>(null);
  const [silent, setSilent] = useState(false);
  const [micName, setMicName] = useState("");
  const [mic, setMic] = useState<MicChoice>({ id: "", label: "" });
  const [original, setOriginal] = useState("");
  const [corrected, setCorrected] = useState<string | null>(null);
  const [text, setText] = useState("");
  const [prefixOn, setPrefixOn] = useState(true);
  const [prefix, setPrefix] = useState("");
  const [info2, setInfo2] = useState("");
  const [workMs, setWorkMs] = useState(0); // tempo em "Transcrevendo…"/"Corrigindo…"
  const [streamText, setStreamText] = useState("");
  const [warn, setWarn] = useState<string | null>(null);
  const [cost, setCost] = useState<number | null>(null);
  const [overLimit, setOverLimit] = useState<string | null>(null);
  const [history, setHistory] = useState<SpeakEntry[]>(loadHistory);
  const entryId = useRef(""); // fala atual no histórico
  const [manualRetry, setManualRetry] = useState(false); // "Corrigir novamente": so' a correção, sem regravar
  const work = useRef<AbortController | null>(null); // transcricao/correcao em andamento
  const skipCorrection = useRef(false);
  const recStart = useRef(0);
  const clockRef = useRef<RecClock | null>(null); // tempo gravado, sem as pausas
  const [paused, setPaused] = useState(false);
  const recRef = useRef<MediaRecorder | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const acRef = useRef<AudioContext | null>(null);
  const discard = useRef(false); // o proximo onstop joga o audio fora
  const busy = useRef(false); // um getUserMedia/gravacao por vez
  const restart = useRef(false); // o proximo onstop recomeca a captacao
  const closed = useRef(false);
  const log = useCallback((m: string) => micLog(conn, m), [conn]);
  useMuteListening(phase === "loading" || phase === "recording");
  const propsRef = useRef({ onClose, onSent, target, field });
  propsRef.current = { onClose, onSent, target, field };
  const gone = useRef(false); // o campo saiu da tela com o ditado em andamento: a transcrição segue sem ele
  const mine = useRef({}).current; // quem sou eu para o dono do microfone

  const stopTracks = () => {
    releaseMic(mine);
    streamRef.current?.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    void acRef.current?.close().catch(() => undefined);
    acRef.current = null;
    gainRef.current = null;
    trackRef.current = null;
  };

  /** Muda o volume de entrada ao vivo e lembra para as próximas falas. */
  const setGainDb = (db: number) => {
    const next = { ...tuningRef.current, gain: dbToGain(db) };
    setTuning(next);
    savePref(MIC_TUNING_KEY, next);
    const gn = gainRef.current;
    if (gn) gn.gain.value = next.gain;
  };

  /** Liga/desliga um processamento do navegador; vale já na gravação em curso. */
  const toggleProc = (key: "agc" | "ns" | "echo") => {
    const next = { ...tuningRef.current, [key]: !tuningRef.current[key] };
    setTuning(next);
    savePref(MIC_TUNING_KEY, next);
    const tr = trackRef.current;
    if (tr && tr.readyState === "live") {
      const c: MediaTrackConstraints = { echoCancellation: next.echo, noiseSuppression: next.ns, autoGainControl: next.agc };
      tr.applyConstraints(c).catch((e) => log(`ajuste de áudio ao vivo recusado (${(e as Error).name}); vale na próxima gravação`));
    }
  };

  /** Grava/atualiza o histórico (localStorage) e a lista na tela. */
  const commit = (fn: (l: SpeakEntry[]) => SpeakEntry[]) => {
    const next = fn(loadHistory());
    savePref(SPEAK_HISTORY_KEY, next);
    setHistory(next);
  };

  const name = info ? paneLabel(info) : label || `terminal ${pane}`;
  const send = (body: string, pOn: boolean, p: string, id = entryId.current, heard = true) => {
    const msg = composeMessage(pOn, p, body);
    if (!msg.trim()) return;
    reportDiag({ kind: "ditado", pane, bytes: new TextEncoder().encode(msg).length });
    if (id) commit((l) => updateEntry(l, id, { text: body, sent: true }));
    const done = (note: string) => {
      if (note) propsRef.current.onSent(note);
      propsRef.current.onClose();
    };
    const f = propsRef.current.field;
    if (f) {
      const notice = pOn ? p : "";
      if (gone.current) {
        park(f.key, null);
        f.whenGone(msg, composeMessage(false, "", body), notice);
        return;
      }
      f.insert(msg, composeMessage(false, "", body), notice, heard);
      done("");
      return;
    }
    let where = "Texto colado no terminal";
    if (propsRef.current.target === "chat") {
      // o campo do chat recebe o texto no cursor; nada é enviado ao agente
      const offer = () => !window.dispatchEvent(new CustomEvent(CHAT_INSERT, { cancelable: true, detail: { pane, text: msg, body: composeMessage(false, "", body), notice: pOn ? p : "" } }));
      const got = deliverToChat(localStorage, pane, msg, offer, Date.now());
      if (got !== "failed") {
        done(got === "field" ? "Texto inserido no chat — revise e aperte Enter para enviar" : `Texto guardado no campo do chat de ${name}: aparece quando o chat abrir`);
        return;
      }
      where = "O chat não estava aberto: texto colado no terminal";
    }
    if (!isLongPaste(msg)) {
      conn.paste(pane, msg); // bracketed paste, sem Enter
      done(`${where} — revise e aperte Enter no agente`);
      return;
    }
    // Texto enorme: alguns agentes recusam a colagem. Grava num arquivo temporário
    // e cola só uma instrução curta apontando para ele; se falhar, cola o texto mesmo.
    void pasteAsFile(conn, pane, msg)
      .then((r) => {
        log(`texto longo (${msg.length} caracteres) salvo em arquivo`);
        conn.paste(pane, r.text);
        done("Texto longo salvo em arquivo; a instrução para ler foi colada — revise e aperte Enter no agente");
      })
      .catch((e) => {
        log(`texto longo: não consegui gravar o arquivo (${(e as Error).message}); colando o texto direto`);
        conn.paste(pane, msg);
        done(`${where} — revise e aperte Enter no agente`);
      });
  };

  /** Aviso da correção: na janela, em cima da revisão; no campo do chat, embaixo dele. */
  const say = (m: string) => {
    setWarn(m);
    if (propsRef.current.field && !gone.current) propsRef.current.onSent(m);
  };

  const process = async (blob: Blob, s: VoiceSnapshot, audioMs: number) => {
    const ac = new AbortController();
    work.current = ac;
    skipCorrection.current = false;
    setWarn(null);
    setErrorKind("");
    setStreamText("");
    setCost(null);
    const t0 = Date.now();
    setWorkMs(0);
    const clock = window.setInterval(() => setWorkMs(Date.now() - t0), 200);
    const sound = propsRef.current.field?.willSend?.() ? blobHasSound(blob, log) : true;
    try {
      setPhase("transcribing");
      log(`envio: ${blob.size} bytes (${blob.type || "sem tipo"}), ${formatSeconds(audioMs)} de áudio, para ${s.settings.stt_provider}`);
      const tr = await transcribe(conn, blob, { signal: ac.signal, audioMs, pane });
      if (closed.current) return;
      log(`transcrição ok: ${tr.text.length} caracteres em ${tr.ms} ms (1º byte ${tr.ttfb_ms} ms)`);
      let spent = tr.cost_usd || 0;
      setOriginal(tr.text);
      setText(tr.text);
      let final = tr.text;
      let note = `Transcrito por ${tr.provider} em ${formatSeconds(tr.ms)} (1º byte em ${formatSeconds(tr.ttfb_ms)})`;
      if (!tr.text.trim()) note += " · o provedor não reconheceu fala no áudio";
      if (s.settings.llm_enabled && tr.text.trim() && !skipCorrection.current) {
        setPhase("correcting");
        const limit = correctTimeoutMs(s.settings.correct_timeout_sec);
        log(`correção início: ${s.settings.llm_provider} / ${s.settings.llm_model || "(padrão)"}, ${tr.text.length} caracteres, prazo ${limit / 1000} s`);
        try {
          // o streaming continua (1º trecho e prazo); o texto chegando so' aparece se o usuario pediu
          const c = await correctStreaming(conn, tr.text, {
            signal: ac.signal,
            timeoutMs: limit,
            pane,
            onDelta: s.settings.show_correction_stream ? setStreamText : undefined,
          });
          if (closed.current) return;
          if (!c.text.trim()) throw new VoiceError("a correção voltou vazia", { kind: "empty" });
          log(`correção ok em ${c.ms} ms (1º trecho ${c.ttfb_ms} ms), ${c.model}`);
          spent += c.cost_usd || 0;
          setCorrected(c.text);
          setText(c.text);
          final = c.text;
          note += ` · corrigido por ${c.model} em ${formatSeconds(c.ms)}`;
        } catch (e) {
          if (closed.current) return;
          const ve = e as VoiceError;
          if (ve.canceled) {
            log("correção pulada pelo usuário");
            note += " · correção pulada";
          } else if (ve.timeout) {
            log(`correção TIMEOUT: ${ve.message}`);
            say("A correção demorou demais — usando o texto original");
          } else {
            log(`correção erro: ${ve.message}`);
            say(`A correção falhou (${ve.message}) — usando o texto original`);
          }
        }
      }
      // guarda ANTES de enviar: se o envio falhar ou o agente cortar o texto, dá para copiar daqui
      entryId.current = newEntryId();
      commit((l) =>
        addEntry(l, {
          id: entryId.current,
          at: Date.now(),
          text: final,
          original: final !== tr.text ? tr.text : undefined,
          target: name,
          sent: false,
        }),
      );
      setCost(spent);
      setInfo2(note);
      const pOn = s.settings.prefix_enabled !== false;
      if (propsRef.current.field && !final.trim()) throw new VoiceError("Nenhuma fala reconhecida no áudio.", { kind: "empty" });
      if ((s.settings.send_direct || propsRef.current.field) && final.trim()) {
        const heard = await sound;
        if (closed.current) return;
        send(final, pOn, s.settings.prefix_text, entryId.current, heard);
        return;
      }
      setPhase("review");
    } catch (e) {
      if (closed.current) return;
      const ve = e as VoiceError;
      if (ve.canceled) {
        log("transcrição cancelada pelo usuário");
        propsRef.current.onClose();
        return;
      }
      log(`transcrição erro: ${ve.message}${ve.kind ? ` (${ve.kind})` : ""}`);
      if (gone.current && propsRef.current.field) {
        park(propsRef.current.field.key, { state: "failed", blob, audioMs, error: ve.message, kind: ve.kind });
        return;
      }
      setError(ve.message);
      setErrorKind(ve.kind);
      setPhase("error");
    } finally {
      window.clearInterval(clock);
      if (work.current === ac) work.current = null;
    }
  };

  /** getUserMedia que não fica pendurado: o Windows às vezes nunca responde. */
  const openMic = (c: MediaStreamConstraints) =>
    new Promise<MediaStream>((res, rej) => {
      let late = false;
      const t = window.setTimeout(() => {
        late = true;
        rej(new DOMException("getUserMedia não respondeu em 8 s", "TimeoutError"));
      }, 8000);
      navigator.mediaDevices.getUserMedia(c).then(
        (st) => {
          window.clearTimeout(t);
          if (late) st.getTracks().forEach((x) => x.stop());
          else res(st);
        },
        (e) => {
          window.clearTimeout(t);
          if (!late) rej(e);
        },
      );
    });

  // attempt 1 = recomeço automático, sem ganho nem medidor (grava o fluxo cru)
  const start = async (s: VoiceSnapshot, choice: MicChoice, attempt = 0): Promise<void> => {
    if (busy.current || closed.current || gone.current) {
      log("start ignorado: já há uma gravação em andamento");
      return;
    }
    if (!claimMic(mine, propsRef.current.field ? "field" : "window")) {
      const other = micOwner();
      setError(other ? MIC_TAKEN[other] : "O microfone está em uso.");
      setErrorKind("");
      setPhase("error");
      return;
    }
    busy.current = true;
    discard.current = false;
    setError(null);
    setSilent(false);
    setElapsed(0);
    setReadout({ hold: 0, now: 0 });
    scopeRef.current?.clear();
    try {
      let deviceId = "";
      if (choice.id) {
        const r = resolveMic((await navigator.mediaDevices.enumerateDevices()) as MicDevice[], choice);
        deviceId = r.deviceId;
        if (!r.found) log(`microfone salvo "${choice.label}" não encontrado; usando o padrão`);
      }
      log(`getUserMedia (${deviceId ? `"${choice.label}"` : defaultMicLabel().toLowerCase()})`);
      const tn = tuningRef.current;
      const stream = await openMic({ audio: audioConstraints(deviceId, tn) });
      if (closed.current) {
        stream.getTracks().forEach((t) => t.stop());
        releaseMic(mine);
        busy.current = false;
        return;
      }
      streamRef.current = stream;
      const track = stream.getAudioTracks()[0];
      trackRef.current = track ?? null;
      // Grafo de áudio: microfone -> ganho -> (medidor + gravador). O gravador
      // pega a saída do ganho, então o volume escolhido vai para o áudio enviado.
      // Se o AudioContext falhar, grava o fluxo cru (sem ganho e sem medidor).
      let recStream: MediaStream = stream;
      let an: AnalyserNode | null = null;
      try {
        if (attempt > 0) throw new Error("recomeço: sem grafo de áudio");
        const ac = new AudioContext();
        acRef.current = ac;
        // contexto "suspended" não entrega áudio ao gravador: espera ligar de verdade
        await Promise.race([ac.resume().catch(() => undefined), new Promise((r) => window.setTimeout(r, 1500))]);
        if (ac.state !== "running") throw new Error(`AudioContext ${ac.state}`);
        const src = ac.createMediaStreamSource(stream);
        const gn = ac.createGain();
        gn.gain.value = dbToGain(gainToDb(tn.gain));
        gainRef.current = gn;
        an = ac.createAnalyser();
        an.fftSize = 1024;
        const dest = ac.createMediaStreamDestination();
        src.connect(gn);
        gn.connect(an);
        gn.connect(dest);
        recStream = dest.stream;
      } catch (e) {
        log(`grafo de áudio falhou (${(e as Error).message ?? "?"}); gravando sem ganho e sem medidor`);
        void acRef.current?.close().catch(() => undefined);
        acRef.current = null;
        gainRef.current = null;
        an = null;
        recStream = stream;
      }
      const name = track?.label || choice.label || "microfone padrão";
      setMicName(name);
      log(`getUserMedia ok: "${name}" (enabled=${track?.enabled}, muted=${track?.muted}, estado=${track?.readyState})`);
      const mime = pickMimeType((m) => MediaRecorder.isTypeSupported(m));
      log(`MediaRecorder mimeType "${mime || "(padrão do navegador)"}"`);
      const rec = new MediaRecorder(recStream, mime ? { mimeType: mime } : undefined);
      const chunks: Blob[] = [];
      let bytes = 0;
      rec.ondataavailable = (e) => {
        if (e.data.size) {
          chunks.push(e.data);
          bytes += e.data.size;
        }
        if (chunks.length <= 3 || chunks.length % 20 === 0) log(`dataavailable #${chunks.length}: ${e.data.size} bytes (total ${bytes})`);
      };
      rec.onerror = (e) => log(`MediaRecorder erro: ${(e as unknown as { error?: DOMException }).error?.name ?? "?"}`);
      rec.onstop = () => {
        stopTracks();
        recRef.current = null;
        busy.current = false;
        if (restart.current && !gone.current) {
          // captação morta: recomeça sozinho, uma vez, sem o usuário cancelar
          restart.current = false;
          discard.current = false;
          log("recomeçando a captação (sem sinal nenhum nos primeiros 2 s)");
          void start(s, choice, attempt + 1);
          return;
        }
        const blob = new Blob(chunks, { type: rec.mimeType || mime || "audio/webm" });
        log(`stop: ${chunks.length} pedaços, blob ${blob.size} bytes${discard.current ? " (descartado)" : ""}`);
        if (discard.current || closed.current) {
          if (gone.current && propsRef.current.field) park(propsRef.current.field.key, null); // captação morta: não havia áudio
          return;
        }
        const problem = blobProblem(blob.size, chunks.length);
        if (problem) {
          lastAudio.current = null; // audio inutilizavel: "Tentar novamente" nao ajudaria
          if (gone.current && propsRef.current.field) park(propsRef.current.field.key, null);
          setError(problem);
          setErrorKind("");
          setPhase("error");
          return;
        }
        const audioMs = clockRef.current ? clockRef.current.elapsed(Date.now()) : Date.now() - recStart.current;
        setPaused(false);
        lastAudio.current = { blob, audioMs };
        void process(blob, s, audioMs);
      };
      recRef.current = rec;
      rec.start(250);
      recStart.current = Date.now();
      clockRef.current = new RecClock(recStart.current);
      setPaused(false);
      log(`start (estado ${rec.state})`);
      setPhase("recording");
      // nivel, tempo e aviso de silencio
      const buf = new Float32Array(an?.fftSize ?? 1024);
      const watch = new SilenceWatch();
      const holder = new PeakHold();
      const dead = new CaptureWatch();
      let warned = false;
      let lastShown = 0;
      const tick = () => {
        // pausado continua no laço: o medidor segue vivo para ver quando o barulho passou
        if (recRef.current !== rec || (rec.state !== "recording" && rec.state !== "paused")) return;
        let l = 0;
        if (an) {
          an.getFloatTimeDomainData(buf);
          const pk = peakOf(buf);
          l = rmsOfFloat(buf);
          const hold = holder.feed(pk, performance.now());
          if (attempt === 0 && dead.feed(pk, clockRef.current?.elapsed(Date.now()) ?? 0)) {
            restart.current = true;
            discard.current = true;
            rec.stop();
            return;
          }
          scopeRef.current?.push(pk, l, hold);
          if (performance.now() - lastShown >= 100) {
            lastShown = performance.now();
            setReadout({ hold, now: pk });
          }
        }
        const now = Date.now();
        // na pausa o silêncio é esperado: não avisa e zera a contagem
        const quiet = an ? watch.feed(rec.state === "paused" ? 1 : l, now) : false;
        setSilent(quiet);
        if (quiet && !warned) {
          warned = true;
          log("aviso: nenhum som captado por 3 s");
        }
        const el = clockRef.current?.elapsed(now) ?? 0;
        setElapsed(el);
        if (el >= MAX_RECORD_MS) rec.stop();
        else requestAnimationFrame(tick);
      };
      requestAnimationFrame(tick);
    } catch (e) {
      busy.current = false;
      stopTracks();
      const name = (e as DOMException).name || "Error";
      log(`getUserMedia/MediaRecorder erro: ${name} ${(e as Error).message ?? ""}`);
      lastAudio.current = null;
      if (closed.current) return;
      setError(`${micErrorMessage(name)} (${name})`);
      setErrorKind("");
      setPhase("error");
    }
  };

  // Uma vez so' ao abrir.
  const startRef = useRef(start);
  startRef.current = start;
  const [leftover] = useState(() => (field ? takeParked(field.key) : undefined));
  const kept = useRef(leftover);
  useEffect(() => {
    closed.current = false;
    loadVoice(conn)
      .then((s) => {
        if (closed.current) return;
        setSnap(s);
        setPrefixOn(s.settings.prefix_enabled !== false);
        setPrefix(s.settings.prefix_text);
        const choice = { id: s.settings.mic_device_id ?? "", label: s.settings.mic_label ?? "" };
        setMic(choice);
        const old = kept.current;
        kept.current = undefined;
        if (old?.blob) {
          // o ditado que falhou com o chat fechado: o mesmo áudio, para tentar de novo
          lastAudio.current = { blob: old.blob, audioMs: old.audioMs ?? 0 };
          setError(old.error ?? "A transcrição falhou.");
          setErrorKind(old.kind ?? "");
          setPhase("error");
        } else if (!record) setPhase("idle");
        else if (!s.settings.privacy_ack) setPhase("privacy");
        else void startRef.current(s, choice);
      })
      .catch((e: Error) => {
        setError(e.message);
        setPhase("error");
      });
    // alerta de gasto mensal (so' avisa)
    conn
      .api<{ over_limit: boolean; limit_usd: number; month: { usd: number } }>("/api/ai-usage?recent=0")
      .then((u) => {
        if (u.over_limit && !closed.current)
          setOverLimit(`Gasto com IA neste mês: ${formatUSD(u.month.usd)} — passou do limite de ${formatUSD(u.limit_usd)} (só um aviso).`);
      })
      .catch(() => undefined);
    return () => {
      const f = propsRef.current.field;
      const live = recRef.current;
      if (f && !discard.current) {
        // o campo saiu da tela (troca de aba, de visão, chat fechado): o microfone desliga e nada do que foi dito se perde
        if ((live && live.state !== "inactive") || work.current) {
          gone.current = true;
          park(f.key, { state: "working" });
          if (live && live.state !== "inactive") live.stop();
          return;
        }
        if (lastAudio.current && errorRef.current) park(f.key, { state: "failed", ...lastAudio.current, error: errorRef.current.text, kind: errorRef.current.kind });
      }
      closed.current = true;
      work.current?.abort();
      discard.current = true;
      if (recRef.current && recRef.current.state !== "inactive") recRef.current.stop();
      streamRef.current?.getTracks().forEach((t) => t.stop());
      if (!live || live.state === "inactive") releaseMic(mine);
      busy.current = false;
    };
  }, [conn]);

  const stop = () => {
    const st = recRef.current?.state;
    if (recRef.current && (st === "recording" || st === "paused")) {
      log(`parar (usuário${st === "paused" ? ", estava pausado" : ""})`);
      recRef.current.stop();
    }
  };
  /** Pausa/continua: o áudio dito na pausa não entra na gravação. */
  const togglePause = () => {
    const rec = recRef.current;
    const clock = clockRef.current;
    if (!rec || !clock) return;
    if (rec.state === "recording") {
      rec.pause();
      clock.pause(Date.now());
      setPaused(true);
      log("pausar (usuário)");
    } else if (rec.state === "paused") {
      rec.resume();
      clock.resume(Date.now());
      setPaused(false);
      log("continuar (usuário)");
    }
  };
  const cancel = () => {
    discard.current = true;
    work.current?.abort();
    stop();
    onClose();
  };
  /** "Tentar novamente": reenvia o MESMO audio ja' gravado, sem regravar. */
  const retry = () => {
    const a = lastAudio.current;
    if (!a || !snap) return;
    log("tentar novamente: reenviando o áudio já gravado");
    void process(a.blob, snap, a.audioMs);
  };
  /** Usa o texto transcrito ja' (cancela a correcao em andamento). */
  const skip = () => {
    skipCorrection.current = true;
    if (phase === "correcting") work.current?.abort();
  };
  /**
   * "Corrigir novamente": reenvia o texto JA' TRANSCRITO ao corretor, sem
   * regravar (diferente de "Gravar de novo", que descarta tudo). Disponivel
   * sempre que a correção estiver ligada — depois de uma correção ruim/vazia
   * ou so' porque o usuário quer tentar de novo.
   */
  const retryCorrection = () => {
    if (!snap || !original.trim() || work.current) return;
    const ac = new AbortController();
    work.current = ac;
    setManualRetry(true);
    setWarn(null);
    setStreamText("");
    const t0 = Date.now();
    setWorkMs(0);
    const clock = window.setInterval(() => setWorkMs(Date.now() - t0), 200);
    setPhase("correcting");
    const limit = correctTimeoutMs(snap.settings.correct_timeout_sec);
    log(`corrigir novamente: ${snap.settings.llm_provider} / ${snap.settings.llm_model || "(padrão)"}, ${original.length} caracteres, prazo ${limit / 1000} s`);
    correctStreaming(conn, original, {
      signal: ac.signal,
      timeoutMs: limit,
      pane,
      onDelta: snap.settings.show_correction_stream ? setStreamText : undefined,
    })
      .then((c) => {
        if (closed.current) return;
        if (!c.text.trim()) throw new VoiceError("a correção voltou vazia", { kind: "empty" });
        log(`corrigir novamente: ok em ${c.ms} ms (1º trecho ${c.ttfb_ms} ms), ${c.model}`);
        setCorrected(c.text);
        setText(c.text);
        if (entryId.current) commit((l) => updateEntry(l, entryId.current, { text: c.text }));
        setCost((v) => (v ?? 0) + (c.cost_usd || 0));
        setInfo2((prev) => `${prev} · corrigido de novo por ${c.model} em ${formatSeconds(c.ms)}`);
      })
      .catch((e) => {
        if (closed.current) return;
        const ve = e as VoiceError;
        if (ve.canceled) log("corrigir novamente: cancelado pelo usuário");
        else if (ve.timeout) {
          log(`corrigir novamente: TIMEOUT: ${ve.message}`);
          setWarn("A correção demorou demais — mantendo o texto anterior");
        } else {
          log(`corrigir novamente: erro: ${ve.message}`);
          setWarn(`A correção falhou (${ve.message}) — mantendo o texto anterior`);
        }
      })
      .finally(() => {
        window.clearInterval(clock);
        if (work.current === ac) work.current = null;
        setManualRetry(false);
        if (!closed.current) setPhase("review");
      });
  };
  /** Cancela so' o "Corrigir novamente" (volta a revisar, sem fechar o popup). */
  const cancelManualRetry = () => {
    work.current?.abort();
  };
  /** Troca de microfone: salva e, se estiver gravando, recomeça com o novo. */
  const changeMic = (c: MicChoice) => {
    setMic(c);
    log(`microfone escolhido: ${c.id ? `"${c.label}"` : defaultMicLabel().toLowerCase()}`);
    if (!snap) return;
    const next = { ...snap.settings, mic_device_id: c.id, mic_label: c.label };
    const s2 = { ...snap, settings: next };
    setSnap(s2);
    void saveVoice(conn, next).catch(() => undefined);
    const rec = recRef.current;
    if (rec && (rec.state === "recording" || rec.state === "paused")) {
      discard.current = true;
      const prev = rec.onstop;
      rec.onstop = (ev) => {
        prev?.call(rec, ev);
        void startRef.current(s2, c);
      };
      rec.stop();
    }
  };

  /** Começa a gravar quando a janela abriu sem gravar (histórico e ajustes). */
  const record0 = () => {
    if (!snap) return;
    if (!snap.settings.privacy_ack) setPhase("privacy");
    else void start(snap, mic);
  };
  const acceptPrivacy = () => {
    if (!snap) return;
    const next = { ...snap.settings, privacy_ack: true };
    void saveVoice(conn, next).catch(() => undefined);
    const s2 = { ...snap, settings: next };
    setSnap(s2);
    void start(s2, mic);
  };

  /** Descarta a gravação em curso e começa outra, com o mesmo microfone. */
  const restartRecording = () => {
    const rec = recRef.current;
    if (!rec || !snap || (rec.state !== "recording" && rec.state !== "paused")) return;
    log("reiniciar gravação (usuário)");
    discard.current = true;
    const prev = rec.onstop;
    rec.onstop = (ev) => {
      prev?.call(rec, ev);
      void startRef.current(snap, mic);
    };
    rec.stop();
  };

  return {
    phase, snap, error, errorKind, elapsed, readout, tuning, scopeRef, silent, micName, mic, original, corrected, setCorrected, setOriginal, text, setText,
    prefixOn, setPrefixOn, prefix, setPrefix, info2, workMs, streamText, warn, cost, overLimit, history, manualRetry, paused,
    hasAudio: !!lastAudio.current, skipping: skipCorrection.current,
    setGainDb, toggleProc, commit, send, start, stop, togglePause, cancel, retry, skip, retryCorrection, cancelManualRetry, changeMic, restartRecording, record: record0, acceptPrivacy,
  };
}

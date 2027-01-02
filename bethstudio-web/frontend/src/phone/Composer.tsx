import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from "react";
import { AlertCircle, Check, ClipboardPaste, CloudOff, ImagePlus, Loader2, Mic, Send, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { composeMessage, isLongPaste } from "@/lib/voice";
import { phonePaste } from "@/lib/phoneScreen";
import { clearPcInputKeys, pcInputLabel, pcInputOffer, pcInputPreview, type PcInput } from "@/lib/pcInput";
import {
  micMode,
  announceNativeRecUi,
  cancelNativeMic,
  nativeRecInfo,
  nativeRecording,
  nativeVoice,
  nativeVoiceAction,
  NATIVE_LEVEL_EVENT,
  NATIVE_DRAFT_EVENT,
  nativeDraft,
  postNativeDraft,
  NATIVE_REC_EVENT,
  NATIVE_TEXT_EVENT,
  NATIVE_VOICE_EVENT,
  takeNativeText,
  toggleNativeMic,
  type MicMode,
} from "@/lib/phoneNative";
import { correctStreaming, correctTimeoutMs, transcribe, VoiceError } from "@/lib/voicePipeline";
import { appendDictation, clock } from "./audio";
import { speaker } from "@/lib/deviceVoice";
import { PhoneRecorder } from "./recorder";
import { prepareImage } from "./image";
import { pastedImages } from "./imageFit";
import { PASTE_WAIT_MS, PASTE_WAITING, pastePlace, pasteProblem, readPaste, type PasteClipboard } from "./clipPaste";
import { runWithRetry } from "./retry";
import { outbox } from "./outbox";
import { OutLine } from "./OutStatus";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { clearTake, loadTake, saveTake } from "./takeStore";
import { AGENT_NAMES, QUICK_KEYS, modelCommands, readsChat, type AgentKind } from "./text";
import { ACTION_LABEL, nativeVoiceStatus, webVoiceStatus, type VoiceAction, type VoiceStatus } from "./voiceStatus";
import type { AgentCommand, AgentMenu } from "@/lib/agentMenu";
import { MenuCard } from "./MenuCard";
import { PermissionCard } from "./PermissionCard";
import { permissionView } from "@/lib/permission";
import { VoiceSheet } from "./VoiceSheet";
import { EMPTY_WAVE, isThisTake, pushLevel, sheetView, withoutTitle, type SheetStage } from "./dictation";
import { CommandSheet } from "./CommandSheet";
import { PhoneQuestions } from "./PhoneQuestions";

/** O que o PC deixa o celular saber da voz (phone_gate.go, phoneVoiceView). */
interface PhoneVoice {
  settings: {
    privacy_ack: boolean;
    llm_enabled: boolean;
    prefix_enabled: boolean;
    prefix_text: string;
    correct_timeout_sec?: number;
  };
}

type Phase = "idle" | "privacy" | "starting" | "recording" | "transcribing" | "correcting";

interface Draft {
  text: string;
  /** o texto veio (ao menos em parte) de um ditado: vai com o prefixo de voz */
  voice: boolean;
  /** transcrição antes da correção, para desfazer */
  raw: string | null;
  /** veio da caixa do PC (Editar): ao enviar, a caixa do PC é limpa antes */
  fromPc?: boolean;
}

// Rascunho por terminal: sair e voltar não perde o que foi ditado.
const drafts = new Map<number, Draft>();
const EMPTY: Draft = { text: "", voice: false, raw: null };

interface Attachment {
  id: number;
  /** miniatura (object URL) */
  preview: string;
  /** link que vai ao terminal, ![image](...); null enquanto sobe */
  text: string | null;
  error?: string;
}

// Imagens anexadas por terminal, como o rascunho.
const attachmentsByPane = new Map<number, Attachment[]>();
let nextAttachment = 1;
const BARS = 36;
/** O app parou de gravar e não disse nada do áudio: depois disto, a tela avisa. */
const NATIVE_SILENCE_MS = 6000;

/** Um ditado na tela cheia: o rascunho de antes dele (Cancelar e Regravar voltam para cá). */
interface Dictation {
  base: Draft;
  /** cancelado: o que ainda chegar da correção é ignorado */
  dropped: boolean;
}


interface ComposerProps {
  conn: Connection;
  paneId: number;
  readOnly: boolean;
  /** o terminal chama isto quando a pessoa toca no texto: abre o teclado no campo */
  focusRef?: MutableRefObject<(() => void) | null>;
  /** "Editar" numa mensagem que não foi (balão do chat): volta para o campo */
  editRef?: MutableRefObject<((id: string) => void) | null>;
  /** "Responder" do chat: entrega o texto pela fila, sem mexer no campo; devolve o motivo quando não foi */
  replyRef?: MutableRefObject<((text: string) => string | null) | null>;
  /** pasta do terminal */
  cwd?: string;
  /** conversa na tela e a última mensagem dela, para achar a que for enviada agora */
  seen?: { session: string; seq: number } | null;
  /** o estado dos envios aparece nos balões: nada de linha acima do campo */
  bubbles?: boolean;
  /** tamanho da fonte do terminal (A−/A+): o campo usa o mesmo */
  fontSize?: number;
  /** agente detectado neste terminal (null = não é agente): mostra o botão Modelo */
  agentKind?: AgentKind | null;
  /** caixa de entrada do Claude no PC (claude_input.go); undefined = não mostrar */
  pcInput?: PcInput | null;
  /** menu de escolha do agente na tela do PC (agent_menu.go): vira botões no lugar das teclas */
  menu?: AgentMenu | null;
  /** a conversa (não a tela do terminal) está à vista */
  chatView?: boolean;
}

/** Espera a caixa do PC sair do estado "rascunho" (depois de apagar). */
function waitPcCleared(get: () => PcInput | null | undefined, ms: number): Promise<boolean> {
  return new Promise((resolve) => {
    const start = Date.now();
    const tick = () => {
      if (get()?.kind !== "draft") return resolve(true);
      if (Date.now() - start >= ms) return resolve(false);
      window.setTimeout(tick, 100);
    };
    tick();
  });
}

export function Composer({ conn, paneId, readOnly, focusRef, editRef, replyRef, cwd, seen, bubbles, fontSize, agentKind, pcInput, menu, chatView }: ComposerProps) {
  const [models, setModels] = useState(false);
  const [cmds, setCmds] = useState(false);
  const [draft, setDraftState] = useState<Draft>(() => {
    // no app com o seletor Chat | Terminal, vale o que está escrito no Chat
    const app = nativeDraft(paneId);
    if (app) drafts.set(paneId, { ...EMPTY, ...app });
    return drafts.get(paneId) ?? EMPTY;
  });
  const [attachments, setAttachmentsState] = useState<Attachment[]>(() => attachmentsByPane.get(paneId) ?? []);
  const attachRef = useRef(attachments);
  attachRef.current = attachments;
  const fileRef = useRef<HTMLInputElement>(null);
  const [phase, setPhase] = useState<Phase>("idle");
  const [note, setNote] = useState<{ text: string; err?: boolean } | null>(null);
  const [voice, setVoice] = useState<PhoneVoice | null>(null);
  const [levels, setLevels] = useState<number[]>(() => new Array(BARS).fill(0));
  const [elapsed, setElapsed] = useState(0);
  // áudio gravado que ainda não virou texto: fica guardado até dar certo ou ser descartado
  const [pending, setPending] = useState<{ blob: Blob; seconds: number } | null>(null);
  const recRef = useRef<PhoneRecorder | null>(null);
  const abortRef = useRef<AbortController | null>(null);
  const fieldRef = useRef<HTMLTextAreaElement>(null);
  /** a pessoa já pôs o cursor no campo */
  const fieldUsed = useRef(false);
  /** último toque em Colar */
  const pasteTurn = useRef(0);
  const savingRef = useRef(false);
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const pcInputRef = useRef(pcInput);
  pcInputRef.current = pcInput;
  // Enviado daqui: a linha some até a caixa do PC mudar.
  const [pcDone, setPcDone] = useState<string | null>(null);
  const [pcOpen, setPcOpen] = useState(false);
  const pcKey = pcInput ? JSON.stringify({ kind: pcInput.kind, text: pcInput.text.trim() }) : "";
  useEffect(() => {
    // A caixa do PC mudou: o que foi enviado antes pode voltar a aparecer, e a linha fecha.
    setPcDone((d) => (d === pcKey ? d : null));
    setPcOpen(false);
  }, [pcKey]);

  // Tela cheia da gravação (VoiceSheet.tsx); null = fechada, o ditado segue na barra e no campo.
  const [stage, setStageState] = useState<SheetStage>(null);
  const stageRef = useRef<SheetStage>(null);
  const setStage = (s: SheetStage) => {
    stageRef.current = s;
    setStageState(s);
  };
  const dictRef = useRef<Dictation | null>(null);
  const [wave, setWave] = useState(EMPTY_WAVE);
  const [problem, setProblem] = useState({ title: "", text: "" });
  const [sending, setSending] = useState(false);

  /** Falha do ditado: na tela cheia, se estiver aberta, e na nota do campo. */
  const fail = (title: string, text: string) => {
    setProblem({ title, text: withoutTitle(title, text) });
    setNote({ text, err: true });
    if (stageRef.current) setStage("problem");
  };

  const setDraft = (d: Draft) => {
    draftRef.current = d;
    drafts.set(paneId, d);
    setDraftState(d);
    postNativeDraft(paneId, d);
  };

  useEffect(() => {
    const sync = () => {
      const app = nativeDraft(paneId);
      if (!app || (app.text === draftRef.current.text && app.voice === draftRef.current.voice && !!app.fromPc === !!draftRef.current.fromPc)) return;
      const next = { ...EMPTY, ...app };
      draftRef.current = next;
      drafts.set(paneId, next);
      setDraftState(next);
    };
    window.addEventListener(NATIVE_DRAFT_EVENT, sync);
    return () => window.removeEventListener(NATIVE_DRAFT_EVENT, sync);
  }, [paneId]);

  const setAttachments = (fn: (prev: Attachment[]) => Attachment[]) => {
    const next = fn(attachRef.current);
    attachRef.current = next;
    attachmentsByPane.set(paneId, next);
    setAttachmentsState(next);
  };

  if (focusRef) focusRef.current = () => fieldRef.current?.focus();

  // Um microfone só (lib/phoneNative.ts): no app, o botão daqui grava pelo app ou some.
  const [mic, setMic] = useState<MicMode>(() => micMode());
  const [nativeRec, setNativeRec] = useState(() => nativeRecording());
  const [recInfo, setRecInfo] = useState(() => nativeRecInfo());
  const nativeRecRef = useRef(nativeRec);
  const nativeStart = useRef(0);
  const [noNews, setNoNews] = useState(false);
  useEffect(() => {
    const sync = () => {
      const rec = nativeRecording();
      const info = nativeRecInfo();
      setMic(micMode());
      setNativeRec(rec);
      setRecInfo(info);
      // O app começou a gravar com este terminal aberto: abre a tela cheia.
      if (rec && !nativeRecRef.current && !readOnly) {
        nativeStart.current = info?.startedAt ?? Date.now();
        dictRef.current = { base: draftRef.current, dropped: false };
        setWave(EMPTY_WAVE);
        setElapsed(0);
        setNote(null);
        setStage("capture");
      }
      nativeRecRef.current = rec;
    };
    const onLevel = (e: Event) => {
      const level = (e as CustomEvent).detail;
      if (typeof level === "number" && nativeRecRef.current) setWave((w) => pushLevel(w, level));
    };
    window.addEventListener(NATIVE_REC_EVENT, sync);
    window.addEventListener(NATIVE_LEVEL_EVENT, onLevel);
    return () => {
      window.removeEventListener(NATIVE_REC_EVENT, sync);
      window.removeEventListener(NATIVE_LEVEL_EVENT, onLevel);
    };
  }, [readOnly]);
  // Diz ao app se a gravação dele aparece aqui em tela cheia (ele esconde a barra vermelha).
  const showsNativeRec = mic === "native" && !readOnly && !(nativeRec && !stage);
  useEffect(() => {
    if (!showsNativeRec) return;
    announceNativeRecUi(true);
    return () => void announceNativeRecUi(false);
  }, [showsNativeRec]);
  // Voz do app (lib/phoneNative.ts): o estado do áudio que acabou de ser gravado, e o texto pronto.
  const [nv, setNv] = useState(() => nativeVoice());
  const [clockNow, setClockNow] = useState(() => Date.now());
  useEffect(() => {
    const sync = () => {
      setNv(nativeVoice());
      setClockNow(Date.now());
    };
    window.addEventListener(NATIVE_VOICE_EVENT, sync);
    return () => window.removeEventListener(NATIVE_VOICE_EVENT, sync);
  }, []);
  // contagem até a próxima tentativa do app
  useEffect(() => {
    if (nv?.phase !== "waiting") return;
    const t = window.setInterval(() => setClockNow(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [nv?.phase]);
  // Parou de gravar e o app não disse nada do áudio (descartado na barra dele, sem som, app antigo).
  const waitingNative = stage === "capture" && mic === "native" && !nativeRec && !nv;
  useEffect(() => {
    setNoNews(false);
    if (!waitingNative) return;
    const t = window.setTimeout(() => setNoNews(true), NATIVE_SILENCE_MS);
    return () => window.clearTimeout(t);
  }, [waitingNative]);
  const placeHeardRef = useRef<(heard: string, id?: unknown) => void>(() => undefined);
  useEffect(() => {
    const onText = (e: Event) => {
      if (readOnly) return;
      const detail = (e as CustomEvent).detail;
      const heard = takeNativeText(detail);
      if (heard) placeHeardRef.current(heard, (detail as { id?: unknown }).id);
    };
    window.addEventListener(NATIVE_TEXT_EVENT, onText);
    return () => window.removeEventListener(NATIVE_TEXT_EVENT, onText);
  }, [readOnly]);

  // gravando ou com o ditado na tela, o aparelho não lê em voz alta (entraria na gravação)
  const micInUse = phase !== "idle" || stage !== null;
  useEffect(() => {
    speaker.setMuted(micInUse);
    return () => speaker.setMuted(false);
  }, [micInUse]);

  const talk = () => {
    speaker.stop();
    if (mic === "native") {
      if (!readOnly) toggleNativeMic();
      return;
    }
    onTalk();
  };

  const addImages = (files: FileList | File[] | null) => {
    if (!files?.length || readOnly) return;
    setNote(null);
    for (const file of Array.from(files)) {
      const id = nextAttachment++;
      const preview = URL.createObjectURL(file);
      setAttachments((prev) => [...prev, { id, preview, text: null }]);
      void (async () => {
        try {
          const blob = await prepareImage(file);
          const r = await conn.upload<{ text: string }>(`/api/phone/image?pane_id=${paneId}`, blob, blob.type || file.type);
          setAttachments((prev) => prev.map((a) => (a.id === id ? { ...a, text: r.text } : a)));
        } catch (e) {
          setAttachments((prev) => prev.map((a) => (a.id === id ? { ...a, error: (e as Error).message } : a)));
        }
      })();
    }
  };

  /**
   * Botão Colar: o toque longo do celular nem sempre aparece no campo. Texto entra onde está o cursor; imagem
   * vira anexo; o que não deu para colar diz o motivo (clipPaste.ts).
   */
  const pasteFromClipboard = async () => {
    if (readOnly || busy) return;
    const turn = ++pasteTurn.current;
    // Primeira coisa do toque: o iPhone só deixa ler aqui.
    const reading = readPaste(navigator.clipboard as PasteClipboard | undefined);
    setNote(null);
    const slow = window.setTimeout(() => {
      if (turn === pasteTurn.current) setNote({ text: PASTE_WAITING });
    }, PASTE_WAIT_MS);
    const r = await reading;
    window.clearTimeout(slow);
    // Outro toque em Colar veio depois: quem responde é ele.
    if (turn !== pasteTurn.current) return;
    setNote(null);
    if (r.kind === "images") return addImages(r.files);
    if (r.kind !== "text") {
      const place = pastePlace(navigator, !!(window as { ReactNativeWebView?: unknown }).ReactNativeWebView);
      setNote({ text: pasteProblem(r.kind, place), err: r.kind !== "empty" });
      return;
    }
    const el = fieldRef.current;
    const cur = draftRef.current;
    // Campo em que ninguém tocou ainda (rascunho que voltou): o cursor dele está no começo; cola no fim.
    const used = el && fieldUsed.current;
    const a = used ? el.selectionStart : cur.text.length;
    const b = used ? el.selectionEnd : a;
    setDraft({ ...cur, text: cur.text.slice(0, a) + r.text + cur.text.slice(b) });
    const pos = a + r.text.length;
    window.setTimeout(() => el?.setSelectionRange(pos, pos), 0);
  };

  const removeAttachment = (id: number) => {
    setAttachments((prev) => {
      const gone = prev.find((a) => a.id === id);
      if (gone) URL.revokeObjectURL(gone.preview);
      return prev.filter((a) => a.id !== id);
    });
  };

  useEffect(() => {
    void conn
      .api<PhoneVoice>("/api/voice")
      .then(setVoice)
      .catch(() => undefined);
  }, [conn]);

  useEffect(() => {
    let off = false;
    void loadTake(paneId).then((t) => {
      if (off || !t) return;
      setPending({ blob: t.blob, seconds: t.seconds });
      setNote({ text: "Há um áudio gravado que ainda não virou texto. Toque em Tentar de novo.", err: true });
    });
    return () => {
      off = true;
    };
  }, [paneId]);

  useEffect(
    () => () => {
      recRef.current?.cancel();
      abortRef.current?.abort();
    },
    [],
  );

  // O campo cresce com o texto (até ~38% da tela) para a revisão caber.
  useLayoutEffect(() => {
    const el = fieldRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight + 2}px`;
  }, [draft.text, phase]);

  useEffect(() => {
    if (phase !== "recording" && !nativeRec) return;
    const tick = () => setElapsed(nativeRec ? Date.now() - nativeStart.current : (recRef.current?.elapsedMs ?? 0));
    tick();
    const t = window.setInterval(tick, 250);
    return () => window.clearInterval(t);
  }, [phase, nativeRec]);

  const busy = phase !== "idle" && phase !== "privacy";

  const startRecording = () => {
    setNote(null);
    setLevels(new Array(BARS).fill(0));
    setWave(EMPTY_WAVE);
    setElapsed(0);
    dictRef.current = { base: draftRef.current, dropped: false };
    setStage("capture");
    // Criado aqui, dentro do toque: o iPhone só libera o áudio assim.
    const rec = new PhoneRecorder((level) => {
      setLevels((prev) => [...prev.slice(1), level]);
      setWave((w) => pushLevel(w, level));
    });
    recRef.current = rec;
    setPhase("starting");
    rec
      .start()
      .then(() => {
        if (recRef.current !== rec) return;
        navigator.vibrate?.(12);
        setPhase("recording");
      })
      .catch((e: Error) => {
        if (recRef.current !== rec) return;
        recRef.current = null;
        setPhase("idle");
        fail("Não deu para gravar", e.message);
      });
  };

  const onTalk = () => {
    if (readOnly || busy) return;
    if (!voice) {
      setNote({ text: "Ainda carregando a voz do PC. Tente de novo em instantes.", err: true });
      return;
    }
    if (!voice.settings.privacy_ack) {
      setPhase("privacy");
      return;
    }
    // Um áudio guardado por terminal: gravar outro por cima apagaria o que ainda não virou texto.
    if (pending) {
      dictRef.current = { base: draftRef.current, dropped: false };
      setProblem({ title: "Há um áudio guardado", text: "Ele ainda não virou texto. Tente de novo, baixe, ou regrave para trocá-lo por outro." });
      setStage("problem");
      return;
    }
    startRecording();
  };

  const cancelRecording = () => {
    recRef.current?.cancel();
    recRef.current = null;
    setPhase("idle");
    setStage(null);
    setNote({ text: "Gravação descartada." });
  };

  const finishRecording = async () => {
    const rec = recRef.current;
    if (!rec) return;
    recRef.current = null;
    setPhase("transcribing");
    // Já aqui, para o Cancelar valer enquanto o arquivo da gravação fecha.
    const ac = new AbortController();
    abortRef.current = ac;
    const take = await rec.stop();
    if (take.choice === "silent") {
      setPhase("idle");
      fail("O microfone não captou som", "O microfone não captou som. Veja se outro app está usando o microfone ou se o som do site está bloqueado, e tente de novo.");
      return;
    }
    if (take.choice === "empty") {
      setPhase("idle");
      fail("O áudio não chegou", "Este navegador não entregou o áudio gravado. Tente de novo; se repetir, atualize o navegador.");
      return;
    }
    setPending({ blob: take.blob, seconds: take.seconds });
    await saveTake({ paneId, blob: take.blob, seconds: take.seconds, savedAt: Date.now() }).catch(() => undefined);
    await transcribeSaved(take.blob, take.seconds, ac);
  };

  /** Texto pronto (cursor no fim): o campo recebe o foco para revisar e tocar em Enviar. */
  const focusEnd = () =>
    window.setTimeout(() => {
      const el = fieldRef.current;
      if (!el) return;
      el.focus();
      const end = el.value.length;
      el.setSelectionRange(end, end);
    }, 0);

  /**
   * O que foi ouvido entra na caixa (no fim do que já estava escrito, com um espaço) e, se o PC
   * corrige o texto, passa pela correção ("Corrigindo…"). Nunca envia: quem envia é a pessoa.
   */
  const placeHeard = async (heard: string, ac: AbortController) => {
    const base = draftRef.current;
    const own = stageRef.current ? dictRef.current : null;
    // Na tela cheia, o texto aparece ali para ler e editar.
    if (stageRef.current) setStage("review");
    const raw = appendDictation(base.text, heard);
    setDraft({ text: raw, voice: true, raw: null, fromPc: base.fromPc });
    if (voice?.settings.llm_enabled) {
      setPhase("correcting");
      try {
        const c = await correctStreaming(conn, heard, {
          signal: ac.signal,
          timeoutMs: correctTimeoutMs(voice.settings.correct_timeout_sec),
          pane: paneId,
          onDelta: (soFar) => {
            if (!own?.dropped) setDraft({ text: appendDictation(base.text, soFar), voice: true, raw, fromPc: base.fromPc });
          },
        });
        if (own?.dropped) return;
        const fixed = c.text.trim() ? appendDictation(base.text, c.text) : raw;
        setDraft({ text: fixed, voice: true, raw: fixed !== raw ? raw : null, fromPc: base.fromPc });
      } catch (e) {
        if (own?.dropped) return;
        setDraft({ text: raw, voice: true, raw: null, fromPc: base.fromPc });
        if (!(e instanceof VoiceError && e.canceled)) setNote({ text: `Correção não aplicada: ${(e as Error).message}` });
      }
    }
    setPhase("idle");
    // Na tela cheia o teclado não abre sozinho: primeiro a pessoa lê.
    if (!stageRef.current) focusEnd();
  };

  // Texto do microfone do app: mesma entrada e correção do microfone da página.
  placeHeardRef.current = (heard: string, id?: unknown) => {
    if (stage && !isThisTake({ stage, nativeRec, voiceId: nv?.id, textId: id })) {
      // Texto da fila antiga com um ditado na tela: entra no campo e fica, mesmo se este for cancelado.
      const add = (d: Draft): Draft => ({ ...d, text: appendDictation(d.text, heard), voice: true, raw: null });
      if (dictRef.current) dictRef.current.base = add(dictRef.current.base);
      abortRef.current?.abort();
      setDraft(add(draftRef.current));
      return;
    }
    if (phase === "transcribing" || phase === "correcting") {
      // a página está ocupada com outro ditado: só acrescenta, sem corrigir
      const cur = draftRef.current;
      setDraft({ ...cur, text: appendDictation(cur.text, heard), voice: true });
      return;
    }
    setNote(null);
    const ac = new AbortController();
    abortRef.current = ac;
    void placeHeard(heard, ac).finally(() => {
      if (abortRef.current === ac) abortRef.current = null;
    });
  };

  /** Envia o áudio guardado (tenta de novo sozinho se a rede ou o PC falharem). O áudio só some depois de dar certo. */
  const transcribeSaved = async (blob: Blob, seconds: number, ac = new AbortController()) => {
    setNote(null);
    setPhase("transcribing");
    abortRef.current = ac;
    try {
      const tr = await runWithRetry(() => transcribe(conn, blob, { signal: ac.signal, audioMs: seconds * 1000, pane: paneId }), {
        signal: ac.signal,
        onWait: ({ attempt, delayMs }) =>
          setNote({
            text:
              typeof navigator !== "undefined" && navigator.onLine === false
                ? `Sem conexão. O áudio está guardado neste aparelho; tento de novo em ${Math.round(delayMs / 1000)} s (tentativa ${attempt}).`
                : `Sem resposta do PC. Tentando de novo em ${Math.round(delayMs / 1000)} s (tentativa ${attempt}). O áudio está guardado.`,
          }),
      });
      const heard = tr.text.trim();
      if (!heard) {
        setPhase("idle");
        fail("Não reconheci fala", "Não reconheci fala nesse áudio. Tente de novo ou descarte.");
        return;
      }
      await clearTake(paneId);
      setPending(null);
      setNote(null);
      await placeHeard(heard, ac);
    } catch (e) {
      setPhase("idle");
      if ((e as Error).name === "AbortError" || (e instanceof VoiceError && e.canceled)) {
        fail("Transcrição cancelada", "Transcrição cancelada. O áudio continua guardado.");
        return;
      }
      fail("Não deu para transcrever", `Não deu para transcrever: ${(e as Error).message}. O áudio está guardado: toque em Tentar de novo.`);
    } finally {
      if (abortRef.current === ac) abortRef.current = null;
    }
  };

  const retryPending = () => {
    if (!pending) return;
    dictRef.current = { base: draftRef.current, dropped: false };
    setStage("capture");
    void transcribeSaved(pending.blob, pending.seconds);
  };

  const discardPending = () => {
    setPending(null);
    setStage(null);
    setNote({ text: "Áudio descartado." });
    void clearTake(paneId);
  };

  const downloadPending = () => {
    if (!pending) return;
    const url = URL.createObjectURL(pending.blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `audio-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, "-")}.${pending.blob.type.includes("wav") ? "wav" : pending.blob.type.includes("mp4") ? "m4a" : "webm"}`;
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 10000);
  };

  const message = (): string | null => {
    const s = voice?.settings;
    if (draft.voice && s) {
      const m = composeMessage(s.prefix_enabled !== false, s.prefix_text, draft.text);
      return m.trim() ? m : null;
    }
    return phonePaste(draft.text);
  };

  const uploading = attachments.some((a) => a.text == null && !a.error);
  const ready = attachments.filter((a) => a.text).map((a) => a.text as string);

  const send = async (): Promise<boolean> => {
    if (readOnly || busy || uploading || savingRef.current) return false;
    const body = message() ?? "";
    if (!body && !ready.length) return false;
    // o Enter da mensagem responderia ao pedido de permissão que está na tela
    if (menu?.kind === "permission") {
      setNote({ text: "O agente espera a resposta ao pedido de permissão. Responda primeiro; o texto continua aqui.", err: true });
      return false;
    }
    // Texto trazido da caixa do PC (Editar): apaga a de lá antes, para não duplicar.
    const pcNow = pcInputRef.current;
    if (draft.fromPc && pcNow?.kind === "draft") {
      savingRef.current = true;
      setNote({ text: "Limpando a caixa do PC…" });
      const cleared = conn.send(paneId, clearPcInputKeys(pcNow.text)) && (await waitPcCleared(() => pcInputRef.current, 2500));
      savingRef.current = false;
      if (!cleared) {
        setNote({ text: "Não consegui limpar a caixa do PC. Nada foi enviado; o texto continua aqui.", err: true });
        return false;
      }
    }
    // Sai do campo já; o estado (Enviando…, Entregue, Não enviada) aparece no balão ou na
    // linha acima do campo. Quem entrega, confirma e repete é outbox.ts.
    post(body, { images: ready, edit: [...ready, draft.text].join("\n"), voice: draft.voice, long: isLongPaste(body) });
    navigator.vibrate?.(10);
    setDraft(EMPTY);
    attachRef.current.forEach((a) => URL.revokeObjectURL(a.preview));
    setAttachments(() => []);
    setNote(null);
    conn.scroll(paneId, 0);
    return true;
  };

  const post = (body: string, d: { images: string[]; edit: string; voice: boolean; long: boolean }) =>
    outbox.send(conn, { pane: paneId, body, ...d, chat: readsChat(agentKind), cwd, session: seen?.session, afterSeq: seen?.seq });

  /** Mensagem que não foi volta para o campo, depois do que já estiver escrito. */
  const editSent = (id: string) => {
    if (readOnly) return;
    if (busy || stage) {
      setNote({ text: "Termine o ditado antes de editar a mensagem." });
      return;
    }
    const m = outbox.take(id);
    if (!m) return;
    const cur = draftRef.current;
    // m.pasted: o texto ficou na caixa do PC; ao enviar, ela é limpa antes (fromPc)
    setDraft({ text: cur.text.trim() ? `${cur.text}\n${m.edit}` : m.edit, voice: cur.voice || m.voice, raw: null, fromPc: cur.fromPc || m.pasted });
    setNote(null);
    focusEnd();
  };
  if (editRef) editRef.current = editSent;
  if (replyRef)
    replyRef.current = (text) => {
      const body = phonePaste(text);
      if (readOnly) return "O PC está em somente leitura.";
      if (!body) return "Não há nada escrito.";
      // o texto escolheria uma opção da pergunta que está na tela
      if (menu || screenLooksLikePrompt(conn.lastScreenText(paneId))) return "O agente espera uma escolha no terminal. Responda lá primeiro; o texto continua aqui.";
      post(body, { images: [], edit: body, voice: false, long: isLongPaste(body) });
      conn.scroll(paneId, 0);
      return null;
    };

  // --- tela cheia da gravação

  const editText = (text: string) => {
    const d = draftRef.current;
    setDraft({ text, voice: d.voice && text.trim() !== "", raw: d.raw, fromPc: d.fromPc && text.trim() !== "" });
    if (note) setNote(null);
  };

  const backToRaw = () => setDraft({ text: draft.raw ?? draft.text, voice: true, raw: null, fromPc: draft.fromPc });

  /** Tira da caixa só o ditado que está na tela: o que havia antes dele volta. */
  const dropDictation = () => {
    const d = dictRef.current;
    if (!d) return;
    d.dropped = true;
    dictRef.current = null;
    abortRef.current?.abort();
    setDraft(d.base);
    setPhase("idle");
  };

  const sheetSend = async () => {
    setSending(true);
    try {
      if (await send()) setStage(null);
    } finally {
      setSending(false);
    }
  };

  const sheetRedo = () => {
    dropDictation();
    if (mic === "native") {
      // a tela abre de novo quando o app avisa que está gravando
      setStage(null);
      toggleNativeMic();
    } else startRecording();
  };

  const sheetCancel = () => {
    if (sheet === "recording") {
      if (mic === "native") {
        cancelNativeMic();
        setStage(null);
      } else cancelRecording();
    } else if (sheet === "working") {
      // Só para de transcrever: o áudio fica guardado e a tela oferece o que fazer com ele.
      if (mic === "native") {
        if (nv) nativeVoiceAction("cancel", nv.id);
      } else abortRef.current?.abort();
    } else {
      dropDictation();
      setStage(null);
      setNote({ text: "Ditado descartado." });
    }
  };

  // Sugestão: cola o texto e manda Enter (a caixa do PC está vazia). Rascunho: o texto
  // já está lá, vai só o Enter.
  const sendPcInput = (offer: PcInput) => {
    if (readOnly || busy) return;
    if (offer.kind === "draft") quick("enter", "", "Enviado.", () => setPcDone(null));
    else {
      const text = phonePaste(offer.text);
      if (!text) return;
      post(text, { images: [], edit: offer.text, voice: false, long: false });
      setNote(null);
    }
    navigator.vibrate?.(10);
    setPcDone(JSON.stringify(offer));
    setPcOpen(false);
    conn.scroll(paneId, 0);
  };

  /** Comando "/" ou só o Enter: sem balão, mas a falha aparece. */
  const quick = (kind: "command" | "enter", text: string, done: string, onFail?: () => void) => {
    setNote({ text: "Enviando…" });
    outbox.quick(conn, paneId, kind, text).then(
      () => setNote({ text: done }),
      (e: Error) => {
        setNote({ text: `Não enviado${text ? ` (${text})` : ""}: ${e.message}`, err: true });
        onFail?.();
      },
    );
  };

  const editPcInput = (offer: PcInput) => {
    if (readOnly || busy) return;
    setDraft({ text: offer.text, voice: false, raw: null, fromPc: offer.kind === "draft" });
    setPcOpen(false);
    setNote(offer.kind === "draft" ? { text: "Ao enviar, a caixa do PC é limpa antes." } : null);
    window.setTimeout(() => fieldRef.current?.focus(), 0);
  };

  const key = (data: string) => {
    if (readOnly) return;
    if (!conn.send(paneId, data)) setNote({ text: "Sem conexão com o PC.", err: true });
  };

  // Digita o comando como teclas (o agente abre o autocompletar do "/") e
  // só depois manda o Enter, para ele não entrar no meio do texto.
  const command = (text: string) => {
    setModels(false);
    if (readOnly) return;
    quick("command", text, `Enviado: ${text}`);
    navigator.vibrate?.(10);
    conn.scroll(paneId, 0);
  };

  // Barra de voz depois de parar: o ditado da página (transcrevendo/corrigindo) vem antes do do app.
  const voiceBar: VoiceStatus | null = webVoiceStatus(phase) ?? (mic === "native" && !readOnly ? nativeVoiceStatus(nv, clockNow) : null);
  const native = mic === "native";
  const nativeError = recInfo?.error ?? (noNews ? "O app não disse se o áudio foi para a transcrição. Se foi, o texto aparece aqui. Se a gravação foi descartada ou saiu sem som, grave de novo." : null);
  const sheet = sheetView({ stage, phase, native, nativeRec, voice: nv, nativeError });
  const nvStatus = native && stage === "capture" ? nativeVoiceStatus(nv, clockNow) : null;
  const sheetTitle =
    nvStatus?.title ?? (stage === "problem" ? problem.title : sheet === "problem" ? "Nenhum áudio para transcrever" : note ? "Esperando a conexão" : "Transcrevendo…");
  const sheetDetail =
    sheet === "recording"
      ? native && !recInfo
        ? "Para descartar, use o X da barra vermelha, em cima."
        : dictRef.current?.base.text.trim()
          ? "Entra depois do texto que já está no campo."
          : undefined
      : (nvStatus?.detail ?? (stage === "problem" ? problem.text : sheet === "problem" ? (nativeError ?? undefined) : note?.text));
  const voiceAct = (a: VoiceAction) => {
    if (a === "cancel" || a === "skip") {
      if (webVoiceStatus(phase)) abortRef.current?.abort();
      else if (nv) nativeVoiceAction("cancel", nv.id);
      return;
    }
    if (nv) nativeVoiceAction(a, nv.id);
  };

  // Botão "/": o que abre uma lista vai na hora; o que aceita argumento (ou apaga/encerra)
  // vai para o campo, na frente do que já estiver escrito, para completar e enviar.
  const pickCommand = (c: AgentCommand) => {
    setCmds(false);
    if (readOnly) return;
    if (c.send === "now" && !draft.text.trim()) {
      command(c.name);
      return;
    }
    const rest = draft.text.trim();
    setDraft({ text: rest ? `${c.name} ${rest}` : `${c.name} `, voice: draft.voice, raw: null, fromPc: draft.fromPc });
    setNote(null);
    window.setTimeout(() => {
      const f = fieldRef.current;
      if (!f) return;
      f.focus();
      f.setSelectionRange(f.value.length, f.value.length);
    }, 0);
  };

  const hasText = draft.text.trim().length > 0 || attachments.length > 0;
  const menuShown = !!menu && !readOnly && phase === "idle";
  const perm = readOnly ? null : permissionView(menu);
  // permissão não reconhecida com segurança: no chat fica só o aviso com o atalho; as opções estão na tela do terminal
  const menuCard = menuShown && !perm && (menu.kind !== "permission" || !chatView);
  const slash = agentKind === "claude";
  const pcOffer = phase === "idle" && !readOnly && !menu ? pcInputOffer(pcInput, draft.text) : null;
  const pcShown = pcOffer && JSON.stringify(pcOffer) !== pcDone ? pcOffer : null;
  const pcView = pcShown ? pcInputPreview(pcShown.text, pcOpen) : null;
  const showPrefix = draft.voice && hasText && voice?.settings.prefix_enabled !== false && voice?.settings.prefix_text.trim();

  return (
    <div className="p-dock">
      <PermissionCard conn={conn} paneId={paneId} menu={perm ? (menu ?? null) : null} fontSize={fontSize} />
      {menuCard && <MenuCard conn={conn} paneId={paneId} menu={menu} fontSize={fontSize} onWrite={() => fieldRef.current?.focus()} />}
      {phase === "idle" && !hasText && !readOnly && !menuShown && (
        <div className={agentKind ? (slash ? "p-keys p-keys--model p-keys--slash" : "p-keys p-keys--model") : "p-keys"} role="toolbar" aria-label="Teclas rápidas">
          {slash && (
            <button type="button" className="p-key" aria-label="Comandos do Claude Code" aria-expanded={cmds} onClick={() => setCmds((o) => !o)}>
              /
            </button>
          )}
          {QUICK_KEYS.map((k) => (
            <button key={k.label} type="button" className="p-key" aria-label={k.aria} onClick={() => key(k.data)}>
              {k.label}
            </button>
          ))}
          {agentKind && (
            <button type="button" className="p-key" aria-label="Trocar o modelo do agente" aria-expanded={models} onClick={() => setModels((m) => !m)}>
              Modelo
            </button>
          )}
        </div>
      )}
      {cmds && slash && <CommandSheet conn={conn} paneId={paneId} agent={agentKind ?? ""} onPick={pickCommand} onClose={() => setCmds(false)} />}
      {models && agentKind && (
        <>
          <div className="p-scrim" onClick={() => setModels(false)} />
          <div className="p-menu p-menu--up" role="dialog" aria-label="Trocar o modelo">
            <div className="p-menu__hint">Trocar o modelo · {AGENT_NAMES[agentKind]}</div>
            {modelCommands(agentKind).map((c) => (
              <button key={c.text} type="button" onClick={() => command(c.text)}>
                {c.label}
                <code className="p-menu__cmd">{c.text}</code>
              </button>
            ))}
            <div className="p-menu__hint">Na lista do agente, use ↑ ↓ e Enter.</div>
          </div>
        </>
      )}

      {phase === "privacy" && (
        <div className="p-card">
          O áudio vai para o PC, que o transcreve com o provedor de voz configurado lá. Nada entra no terminal antes de você revisar e tocar em Enviar.
          <div className="p-card__row">
            <button
              type="button"
              className="p-btn p-btn--primary"
              onClick={() => {
                if (!voice) return;
                const next = { ...voice, settings: { ...voice.settings, privacy_ack: true } };
                setVoice(next);
                // Objeto inteiro: no domínio do celular o Go só lê privacy_ack; aberto no PC
                // (teste local) a rota é a do Studio, que troca as configurações todas.
                void conn.api("/api/voice/settings", next.settings).catch(() => undefined);
                startRecording();
              }}
            >
              Entendi, gravar
            </button>
            <button type="button" className="p-btn p-btn--quiet" onClick={() => setPhase("idle")}>
              Agora não
            </button>
          </div>
        </div>
      )}

      {phase === "idle" && draft.voice && hasText && (
        <div className="p-review">
          Revise o ditado. Nada foi enviado ainda.
          {showPrefix && <div className="p-prefix">Vai com o aviso de ditado por voz na primeira linha.</div>}
          <div className="p-review__row">
            {draft.raw != null && (
              <button type="button" className="p-link" onClick={backToRaw}>
                Voltar ao que foi transcrito
              </button>
            )}
            <button
              type="button"
              className="p-link"
              onClick={() => {
                setDraft(EMPTY);
                setNote(null);
              }}
            >
              Apagar
            </button>
          </div>
        </div>
      )}

      {phase === "idle" && !readOnly && !menuShown && agentKind === "claude" && (
        <PhoneQuestions onSend={(text) => post(text, { images: [], edit: text, voice: false, long: false })} conn={conn} paneId={paneId} />
      )}

      {pcShown && pcView && (
        <div className="p-review p-pcin" role="group" aria-label={pcInputLabel(pcShown.kind)}>
          <div className="p-pcin__text">
            <span className="p-pcin__label">{pcInputLabel(pcShown.kind)}:</span> {pcView.text}
            {(pcView.cut || pcOpen) && (
              <button type="button" className="p-link p-pcin__more" aria-expanded={pcOpen} onClick={() => setPcOpen((o) => !o)}>
                {pcOpen ? "menos" : "mais"}
              </button>
            )}
          </div>
          <div className="p-review__row">
            <button type="button" className="p-link p-link--touch" disabled={busy} onClick={() => sendPcInput(pcShown)}>
              Enviar
            </button>
            <button type="button" className="p-link p-link--touch" disabled={busy} onClick={() => editPcInput(pcShown)}>
              Editar
            </button>
          </div>
        </div>
      )}

      {attachments.length > 0 && (
        <div className="p-thumbs" aria-label="Imagens anexadas">
          {attachments.map((a) => (
            <div key={a.id} className={a.error ? "p-thumb p-thumb--err" : "p-thumb"} title={a.error}>
              <img src={a.preview} alt="Imagem anexada" />
              {a.text == null && !a.error && (
                <span className="p-thumb__busy">
                  <Loader2 size={18} className="p-spin" />
                </span>
              )}
              <button type="button" aria-label="Tirar esta imagem" onClick={() => removeAttachment(a.id)}>
                <X size={14} />
              </button>
            </div>
          ))}
        </div>
      )}
      {attachments.some((a) => a.error) && (
        <p className="p-note p-note--err" role="alert">
          {attachments.find((a) => a.error)?.error} Toque no × para tirar a imagem.
        </p>
      )}

      {note && (
        <p className={note.err ? "p-note p-note--err" : "p-note"} role={note.err ? "alert" : "status"}>
          {note.text}
        </p>
      )}

      {!bubbles && <OutLine conn={conn} pane={paneId} cwd={cwd} onEdit={editSent} />}

      {pending && phase === "idle" && (
        <div className="p-busy" role="group" aria-label="Áudio guardado">
          <span className="p-busy__txt">Áudio guardado ({clock(pending.seconds * 1000)})</span>
          <button type="button" className="p-btn" onClick={retryPending}>
            Tentar de novo
          </button>
          <button type="button" className="p-btn p-btn--quiet" onClick={downloadPending}>
            Baixar
          </button>
          <button type="button" className="p-btn p-btn--quiet" onClick={discardPending}>
            Descartar
          </button>
        </div>
      )}

      {voiceBar && (
        <div
          className={`p-vstat p-vstat--${voiceBar.tone}`}
          role={voiceBar.tone === "err" ? "alert" : "status"}
          aria-live="polite"
          style={fontSize ? { fontSize: `${Math.min(20, Math.max(14, fontSize))}px` } : undefined}
        >
          <span className="p-vstat__icon" aria-hidden="true">
            {voiceBar.tone === "busy" ? (
              <span className="p-vstat__wave">
                <span />
                <span />
                <span />
                <span />
              </span>
            ) : voiceBar.tone === "wait" ? (
              <CloudOff size={18} />
            ) : (
              <AlertCircle size={18} />
            )}
          </span>
          <span className="p-vstat__txt">
            <strong>{voiceBar.title}</strong>
            {voiceBar.detail && <span className="p-vstat__detail">{voiceBar.detail}</span>}
          </span>
          <span className="p-vstat__acts">
            {voiceBar.actions.map((a) => (
              <button key={a} type="button" className={a === "retry" ? "p-btn" : "p-btn p-btn--quiet"} onClick={() => voiceAct(a)}>
                {ACTION_LABEL[a]}
              </button>
            ))}
          </span>
        </div>
      )}

      <input
        ref={fileRef}
        type="file"
        accept="image/*"
        multiple
        hidden
        onChange={(e) => {
          addImages(e.target.files);
          e.target.value = "";
        }}
      />

      {phase === "recording" || phase === "starting" ? (
        <div className="p-rec">
          <button type="button" className="p-round p-round--soft" aria-label="Descartar gravação" onClick={cancelRecording}>
            <X size={22} />
          </button>
          <button type="button" className="p-rec__meter" aria-label={`Gravando, ${clock(elapsed)}. Abrir em tela cheia`} onClick={() => setStage("capture")}>
            <span className="p-rec__dot" aria-hidden="true" />
            <span className="p-rec__time">{phase === "starting" ? "0:00" : clock(elapsed)}</span>
            <span className="p-rec__bars" aria-hidden="true">
              {levels.map((l, i) => (
                <span key={i} style={{ height: `${Math.max(3, Math.round(l * 26))}px` }} />
              ))}
            </span>
          </button>
          <button
            type="button"
            className="p-round p-round--rec"
            aria-label="Terminar e transcrever"
            disabled={phase === "starting"}
            onClick={() => void finishRecording()}
          >
            <Check size={24} />
          </button>
        </div>
      ) : (
        <div className="p-compose">
          <button
            type="button"
            className="p-round p-round--ghost"
            aria-label="Anexar imagem ou print"
            disabled={readOnly || busy || phase === "privacy"}
            onClick={() => fileRef.current?.click()}
          >
            <ImagePlus size={22} />
          </button>
          <button
            type="button"
            className="p-round p-round--ghost"
            aria-label="Colar"
            disabled={readOnly || busy || phase === "privacy"}
            onClick={() => void pasteFromClipboard()}
          >
            <ClipboardPaste size={22} />
          </button>
          <textarea
            ref={fieldRef}
            className={busy ? "p-field p-field--busy" : "p-field"}
            rows={1}
            style={fontSize ? { fontSize: `${fontSize}px` } : undefined}
            value={draft.text}
            readOnly={phase === "correcting"}
            disabled={readOnly || phase === "transcribing"}
            placeholder={readOnly ? "O PC está em somente leitura" : mic === "none" ? "Escreva aqui" : "Escreva ou toque no microfone"}
            aria-label="Mensagem para o terminal"
            enterKeyHint="enter"
            onFocus={() => (fieldUsed.current = true)}
            onPaste={(e) => {
              // Print/imagem colada: vira anexo, como o botão de imagem.
              const imgs = pastedImages(e.clipboardData);
              if (!imgs.length) return;
              e.preventDefault();
              addImages(imgs);
            }}
            onChange={(e) => {
              const text = e.target.value;
              // App sem o evento "bethapp:text": ele escreve direto neste campo, por baixo da tela cheia.
              if (stage === "capture" && native && !nativeRec) {
                setDraft({ ...draftRef.current, text, voice: true, raw: null });
                setStage("review");
                return;
              }
              editText(text);
            }}
          />
          {hasText ? (
            <>
              {mic !== "none" && (
                <button
                  type="button"
                  className="p-round p-round--ghost p-push"
                  aria-label={nativeRec ? "Parar e transcrever" : "Ditar mais"}
                  disabled={readOnly || busy || phase === "privacy"}
                  onClick={talk}
                >
                  {nativeRec ? <Check size={20} strokeWidth={3} /> : <Mic size={22} />}
                </button>
              )}
              <button
                type="button"
                className={mic === "none" ? "p-round p-round--brand p-push" : "p-round p-round--brand"}
                aria-label={uploading ? "Subindo imagem" : "Enviar"}
                disabled={readOnly || busy || uploading}
                onClick={() => void send()}
              >
                {uploading ? <Loader2 size={20} className="p-spin" /> : <Send size={20} />}
              </button>
            </>
          ) : mic !== "none" ? (
            <button
              type="button"
              className="p-round p-round--brand p-push"
              aria-label={nativeRec ? "Parar e transcrever" : "Falar"}
              disabled={readOnly || busy || phase === "privacy"}
              onClick={talk}
            >
              {nativeRec ? <Check size={20} strokeWidth={3} /> : <Mic size={22} />}
            </button>
          ) : null}
        </div>
      )}

      {sheet && (
        <VoiceSheet
          view={sheet}
          starting={phase === "starting"}
          elapsedMs={elapsed}
          wave={native && !recInfo ? null : wave}
          title={sheetTitle}
          detail={sheetDetail}
          waiting={nvStatus ? nvStatus.tone === "wait" : !!note}
          text={draft.text}
          note={note}
          extras={[
            ...(showPrefix ? ["Vai com o aviso de ditado por voz."] : []),
            ...(ready.length ? [ready.length === 1 ? "1 imagem vai junto." : `${ready.length} imagens vão junto.`] : []),
            ...(uploading ? ["Subindo imagem…"] : []),
            ...(attachments.some((a) => a.error) ? ["Uma imagem falhou e não vai."] : []),
          ]}
          sending={sending}
          canSend={hasText && !uploading && !sending && !readOnly}
          onText={editText}
          onSend={() => void sheetSend()}
          onStop={() => (native ? toggleNativeMic() : void finishRecording())}
          onCancel={(sheet === "recording" && native && !recInfo) || (sheet === "working" && native && !nv) ? undefined : sheetCancel}
          onRedo={sheet === "problem" && native && nv ? undefined : sheetRedo}
          onSkip={() => abortRef.current?.abort()}
          onRaw={sheet === "review" && draft.raw != null && !sending ? backToRaw : undefined}
          onRetry={native ? (nv ? () => nativeVoiceAction("retry", nv.id) : undefined) : pending ? retryPending : undefined}
          onDownload={!native && pending ? downloadPending : undefined}
          onDiscard={
            native
              ? nv
                ? () => {
                    nativeVoiceAction("discard", nv.id);
                    setStage(null);
                  }
                : undefined
              : pending
                ? discardPending
                : undefined
          }
          onMinimize={sending ? undefined : () => setStage(null)}
        />
      )}
    </div>
  );
}

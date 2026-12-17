import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject } from "react";
import { AlertCircle, Check, ClipboardPaste, CloudOff, ImagePlus, Loader2, Mic, Send, Square, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { composeMessage, isLongPaste } from "@/lib/voice";
import { phonePaste } from "@/lib/phoneScreen";
import { clearPcInputKeys, pcInputLabel, pcInputOffer, pcInputPreview, type PcInput } from "@/lib/pcInput";
import {
  micMode,
  nativeRecording,
  nativeVoice,
  nativeVoiceAction,
  NATIVE_REC_EVENT,
  NATIVE_TEXT_EVENT,
  NATIVE_VOICE_EVENT,
  takeNativeText,
  toggleNativeMic,
  type MicMode,
} from "@/lib/phoneNative";
import { correctStreaming, correctTimeoutMs, transcribe, VoiceError } from "@/lib/voicePipeline";
import { appendDictation, clock } from "./audio";
import { PhoneRecorder } from "./recorder";
import { prepareImage } from "./image";
import { pastedImages } from "./imageFit";
import { runWithRetry } from "./retry";
import { clearTake, loadTake, saveTake } from "./takeStore";
import { AGENT_NAMES, QUICK_KEYS, modelCommands, type AgentKind } from "./text";
import { ACTION_LABEL, nativeVoiceStatus, webVoiceStatus, type VoiceAction, type VoiceStatus } from "./voiceStatus";
import type { AgentCommand, AgentMenu } from "@/lib/agentMenu";
import { MenuCard } from "./MenuCard";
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

/** Pausa entre colar e mandar o Enter (ver send). */
export const enterDelayMs = (text: string) => Math.min(1500, 400 + Math.floor(text.length / 10));

interface ComposerProps {
  conn: Connection;
  paneId: number;
  readOnly: boolean;
  /** o terminal chama isto quando a pessoa toca no texto: abre o teclado no campo */
  focusRef?: MutableRefObject<(() => void) | null>;
  /** tamanho da fonte do terminal (A−/A+): o campo usa o mesmo */
  fontSize?: number;
  /** agente detectado neste terminal (null = não é agente): mostra o botão Modelo */
  agentKind?: AgentKind | null;
  /** caixa de entrada do Claude no PC (claude_input.go); undefined = não mostrar */
  pcInput?: PcInput | null;
  /** menu de escolha do agente na tela do PC (agent_menu.go): vira botões no lugar das teclas */
  menu?: AgentMenu | null;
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

export function Composer({ conn, paneId, readOnly, focusRef, fontSize, agentKind, pcInput, menu }: ComposerProps) {
  const [models, setModels] = useState(false);
  const [cmds, setCmds] = useState(false);
  const [draft, setDraftState] = useState<Draft>(() => drafts.get(paneId) ?? EMPTY);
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

  const setDraft = (d: Draft) => {
    drafts.set(paneId, d);
    setDraftState(d);
  };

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
  useEffect(() => {
    const sync = () => {
      setMic(micMode());
      setNativeRec(nativeRecording());
    };
    window.addEventListener(NATIVE_REC_EVENT, sync);
    return () => window.removeEventListener(NATIVE_REC_EVENT, sync);
  }, []);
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
  const placeHeardRef = useRef<(heard: string) => void>(() => undefined);
  useEffect(() => {
    const onText = (e: Event) => {
      if (readOnly) return;
      const heard = takeNativeText((e as CustomEvent).detail);
      if (heard) placeHeardRef.current(heard);
    };
    window.addEventListener(NATIVE_TEXT_EVENT, onText);
    return () => window.removeEventListener(NATIVE_TEXT_EVENT, onText);
  }, [readOnly]);

  const talk = () => {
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

  /** Botão Colar: o toque longo do celular nem sempre aparece no campo. Texto entra onde está o cursor; imagem vira anexo. */
  const pasteFromClipboard = async () => {
    if (readOnly || busy) return;
    setNote(null);
    try {
      const text = await navigator.clipboard.readText();
      if (text) {
        const el = fieldRef.current;
        const cur = draftRef.current;
        const a = el?.selectionStart ?? cur.text.length;
        const b = el?.selectionEnd ?? a;
        const next = cur.text.slice(0, a) + text + cur.text.slice(b);
        setDraft({ text: next, voice: cur.voice, raw: cur.raw });
        const pos = a + text.length;
        window.setTimeout(() => el?.setSelectionRange(pos, pos), 0);
        return;
      }
      const items = await navigator.clipboard.read();
      const imgs: File[] = [];
      for (const it of items) {
        const type = it.types.find((t) => t.startsWith("image/"));
        if (type) imgs.push(new File([await it.getType(type)], "colado", { type }));
      }
      if (imgs.length) addImages(imgs);
      else setNote({ text: "A área de transferência está vazia." });
    } catch {
      setNote({ text: "Não consegui ler a área de transferência. Permita o acesso ou toque e segure no campo para colar.", err: true });
    }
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
    if (phase !== "recording") return;
    const t = window.setInterval(() => setElapsed(recRef.current?.elapsedMs ?? 0), 250);
    return () => window.clearInterval(t);
  }, [phase]);

  const busy = phase !== "idle" && phase !== "privacy";

  const startRecording = () => {
    setNote(null);
    setLevels(new Array(BARS).fill(0));
    setElapsed(0);
    // Criado aqui, dentro do toque: o iPhone só libera o áudio assim.
    const rec = new PhoneRecorder((level) => setLevels((prev) => [...prev.slice(1), level]));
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
        recRef.current = null;
        setPhase("idle");
        setNote({ text: e.message, err: true });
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
    startRecording();
  };

  const cancelRecording = () => {
    recRef.current?.cancel();
    recRef.current = null;
    setPhase("idle");
    setNote({ text: "Gravação descartada." });
  };

  const finishRecording = async () => {
    const rec = recRef.current;
    if (!rec) return;
    recRef.current = null;
    setPhase("transcribing");
    const take = await rec.stop();
    if (take.choice === "silent") {
      setPhase("idle");
      setNote({
        text: "O microfone não captou som. Veja se outro app está usando o microfone ou se o som do site está bloqueado, e tente de novo.",
        err: true,
      });
      return;
    }
    if (take.choice === "empty") {
      setPhase("idle");
      setNote({ text: "Este navegador não entregou o áudio gravado. Tente de novo; se repetir, atualize o navegador.", err: true });
      return;
    }
    setPending({ blob: take.blob, seconds: take.seconds });
    await saveTake({ paneId, blob: take.blob, seconds: take.seconds, savedAt: Date.now() }).catch(() => undefined);
    await transcribeSaved(take.blob, take.seconds);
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
    const raw = appendDictation(base.text, heard);
    setDraft({ text: raw, voice: true, raw: null, fromPc: base.fromPc });
    if (voice?.settings.llm_enabled) {
      setPhase("correcting");
      try {
        const c = await correctStreaming(conn, heard, {
          signal: ac.signal,
          timeoutMs: correctTimeoutMs(voice.settings.correct_timeout_sec),
          pane: paneId,
          onDelta: (soFar) => setDraft({ text: appendDictation(base.text, soFar), voice: true, raw, fromPc: base.fromPc }),
        });
        const fixed = c.text.trim() ? appendDictation(base.text, c.text) : raw;
        setDraft({ text: fixed, voice: true, raw: fixed !== raw ? raw : null, fromPc: base.fromPc });
      } catch (e) {
        setDraft({ text: raw, voice: true, raw: null, fromPc: base.fromPc });
        if (!(e instanceof VoiceError && e.canceled)) setNote({ text: `Correção não aplicada: ${(e as Error).message}` });
      }
    }
    setPhase("idle");
    focusEnd();
  };

  // Texto do microfone do app: mesma entrada e correção do microfone da página.
  placeHeardRef.current = (heard: string) => {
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
  const transcribeSaved = async (blob: Blob, seconds: number) => {
    setNote(null);
    setPhase("transcribing");
    const ac = new AbortController();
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
        setNote({ text: "Não reconheci fala nesse áudio. Tente de novo ou descarte.", err: true });
        return;
      }
      await clearTake(paneId);
      setPending(null);
      setNote(null);
      await placeHeard(heard, ac);
    } catch (e) {
      setPhase("idle");
      if ((e as Error).name === "AbortError" || (e instanceof VoiceError && e.canceled)) {
        setNote({ text: "Transcrição cancelada. O áudio continua guardado.", err: true });
        return;
      }
      setNote({ text: `Não deu para transcrever: ${(e as Error).message}. O áudio está guardado: toque em Tentar de novo.`, err: true });
    } finally {
      abortRef.current = null;
    }
  };

  const discardPending = () => {
    setPending(null);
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

  const send = async () => {
    if (readOnly || busy || uploading || savingRef.current) return;
    let body = message();
    if (body && isLongPaste(body)) {
      savingRef.current = true;
      // Texto enorme: alguns agentes recusam a colagem. O PC grava num arquivo e
      // vai só uma instrução curta apontando para ele (como o Falar no desktop).
      // Se falhar, cola o texto mesmo.
      setNote({ text: "Texto longo: salvando em arquivo no PC…" });
      try {
        const r = await conn.api<{ text: string }>("/api/phone/text", { pane_id: paneId, text: body, voice: draft.voice });
        body = r.text;
      } catch {
        setNote(null);
      } finally {
        savingRef.current = false;
      }
    }
    // Imagens primeiro, uma por linha; depois o texto.
    const m = [...ready, ...(body ? [body] : [])].join("\n");
    if (!m) return;
    // Texto trazido da caixa do PC (Editar): apaga a de lá antes, para não duplicar.
    const pcNow = pcInputRef.current;
    if (draft.fromPc && pcNow?.kind === "draft") {
      savingRef.current = true;
      setNote({ text: "Limpando a caixa do PC…" });
      const cleared = conn.send(paneId, clearPcInputKeys(pcNow.text)) && (await waitPcCleared(() => pcInputRef.current, 2500));
      savingRef.current = false;
      if (!cleared) {
        setNote({ text: "Não consegui limpar a caixa do PC. Nada foi enviado; o texto continua aqui.", err: true });
        return;
      }
    }
    if (!conn.paste(paneId, m)) {
      setNote({ text: "Sem conexão com o PC. O texto continua aqui; envie quando voltar.", err: true });
      return;
    }
    // O Enter vai depois de uma pausa. No WSL a colagem chega marcada
    // (bracketed paste) e o agente sabe onde ela acaba. No PowerShell/cmd a
    // ConPTY tira essas marcas: o agente (Claude Code etc.) adivinha a colagem
    // pelo ritmo, e um Enter que chega logo atrás entra como quebra de linha
    // dentro dela em vez de enviar. Texto maior leva mais tempo para passar.
    window.setTimeout(() => conn.send(paneId, "\r"), enterDelayMs(m));
    navigator.vibrate?.(10);
    setDraft(EMPTY);
    attachRef.current.forEach((a) => URL.revokeObjectURL(a.preview));
    setAttachments(() => []);
    setNote({ text: "Enviado." });
    conn.scroll(paneId, 0);
  };

  // Sugestão: cola o texto e manda Enter (a caixa do PC está vazia). Rascunho: o texto
  // já está lá, vai só o Enter.
  const sendPcInput = (offer: PcInput) => {
    if (readOnly || busy) return;
    const ok =
      offer.kind === "draft"
        ? conn.send(paneId, "\r")
        : (() => {
            const paste = phonePaste(offer.text);
            if (!paste || !conn.paste(paneId, paste)) return false;
            window.setTimeout(() => conn.send(paneId, "\r"), enterDelayMs(paste));
            return true;
          })();
    if (!ok) {
      setNote({ text: "Sem conexão com o PC.", err: true });
      return;
    }
    navigator.vibrate?.(10);
    setPcDone(JSON.stringify(offer));
    setPcOpen(false);
    setNote({ text: "Enviado." });
    conn.scroll(paneId, 0);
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
    if (!conn.send(paneId, text)) {
      setNote({ text: "Sem conexão com o PC.", err: true });
      return;
    }
    window.setTimeout(() => conn.send(paneId, "\r"), 250);
    navigator.vibrate?.(10);
    setNote({ text: `Enviado: ${text}` });
    conn.scroll(paneId, 0);
  };

  // Barra de voz depois de parar: o ditado da página (transcrevendo/corrigindo) vem antes do do app.
  const voiceBar: VoiceStatus | null = webVoiceStatus(phase) ?? (mic === "native" && !readOnly ? nativeVoiceStatus(nv, clockNow) : null);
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
  const slash = agentKind === "claude";
  const pcOffer = phase === "idle" && !readOnly && !menu ? pcInputOffer(pcInput, draft.text) : null;
  const pcShown = pcOffer && JSON.stringify(pcOffer) !== pcDone ? pcOffer : null;
  const pcView = pcShown ? pcInputPreview(pcShown.text, pcOpen) : null;
  const showPrefix = draft.voice && hasText && voice?.settings.prefix_enabled !== false && voice?.settings.prefix_text.trim();

  return (
    <div className="p-dock">
      {menuShown && menu && <MenuCard conn={conn} paneId={paneId} menu={menu} fontSize={fontSize} />}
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
              <button type="button" className="p-link" onClick={() => setDraft({ text: draft.raw ?? draft.text, voice: true, raw: null })}>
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

      {phase === "idle" && !readOnly && !menuShown && agentKind === "claude" && <PhoneQuestions conn={conn} paneId={paneId} />}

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

      {pending && phase === "idle" && (
        <div className="p-busy" role="group" aria-label="Áudio guardado">
          <span className="p-busy__txt">Áudio guardado ({clock(pending.seconds * 1000)})</span>
          <button type="button" className="p-btn" onClick={() => void transcribeSaved(pending.blob, pending.seconds)}>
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
          <div className="p-rec__meter" aria-label={phase === "starting" ? "Abrindo o microfone" : `Gravando, ${clock(elapsed)}`}>
            <span className="p-rec__dot" aria-hidden="true" />
            <span className="p-rec__time">{phase === "starting" ? "0:00" : clock(elapsed)}</span>
            <span className="p-rec__bars" aria-hidden="true">
              {levels.map((l, i) => (
                <span key={i} style={{ height: `${Math.max(3, Math.round(l * 26))}px` }} />
              ))}
            </span>
          </div>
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
            onPaste={(e) => {
              // Print/imagem colada: vira anexo, como o botão de imagem.
              const imgs = pastedImages(e.clipboardData);
              if (!imgs.length) return;
              e.preventDefault();
              addImages(imgs);
            }}
            onChange={(e) => {
              const text = e.target.value;
              setDraft({ text, voice: draft.voice && text.trim() !== "", raw: draft.raw, fromPc: draft.fromPc && text.trim() !== "" });
              if (note) setNote(null);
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
                  {nativeRec ? <Square size={20} /> : <Mic size={22} />}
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
              {nativeRec ? <Square size={20} /> : <Mic size={22} />}
            </button>
          ) : null}
        </div>
      )}
    </div>
  );
}

import Ionicons from "@expo/vector-icons/Ionicons";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Image, Keyboard, Platform, Pressable, ScrollView, Text, TextInput, useWindowDimensions, View } from "react-native";
import type { ChatController, ChatSnapshot } from "@/chat/controller";
import { takeInProgress } from "@/chat/dictation";
import { EMPTY_DRAFT, type DraftStore } from "@/chat/drafts";
import { insertAt, type Pasted } from "@/chat/paste";
import type { Reader } from "@/chat/reader";
import { chatTexts } from "@/chat/texts";
import { pcInputOffer, pcInputPreview, type PcInput } from "@/shared/pcInput";
import { ACTION_LABEL, nativeVoiceStatus, type VoiceAction } from "@/shared/voiceStatus";
import { clock } from "@/voice/describe";
import { pageVoiceState } from "@/voice/pageState";
import { voice } from "@/voice/service";
import { askPrivacy } from "../askPrivacy";
import type { Palette } from "../phoneColors";
import { ReadBar } from "./Listen";
import { PasteButton } from "./PasteButton";
import { PermissionCard } from "./PermissionCard";
import type { ChatStyles } from "./styles";
import type { useDictation } from "./useDictation";
import { useAttachments } from "./usePaste";

// O rodapé do chat nativo: cartão de permissão, ditado, campo e botões. Mesmas regras do Composer.tsx da página,
// menos o que fica para a etapa 2 (escolher foto, "/"): para isso há o lado Terminal.

/** O teclado do iPhone pode devolver o texto antigo logo depois de o campo ser limpo (correção automática). */
const ECHO_MS = 400;

interface Props {
  chat: ChatController;
  reader: Reader | null;
  snap: ChatSnapshot;
  drafts: DraftStore;
  pane: number;
  online: boolean;
  dictation: ReturnType<typeof useDictation>;
  s: ChatStyles;
  c: Palette;
  /** altura do teclado aberto; 0 = fechado */
  keyboard: number;
  bottom: number;
  onSent: () => void;
  /** mostrar a sugestão (ou o rascunho) da caixa do Claude no PC */
  suggestions: boolean;
}

export function Composer({ chat, reader, snap, drafts, pane, online, dictation, s, c, keyboard, bottom, onSent, suggestions }: Props) {
  const { height } = useWindowDimensions();
  const draft = useSyncExternalStore(drafts.subscribe, () => drafts.get(pane));
  const vs = useSyncExternalStore(voice.subscribe, voice.getSnapshot);
  const field = useRef<TextInput>(null);
  const sent = useRef({ text: "", at: 0 });
  const [refused, setRefused] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const busy = useRef(false);

  const recording = !!vs.recording;
  const inProgress = takeInProgress(vs.takes, pane);
  const [now, setNow] = useState(() => Date.now());
  const ticking = recording || inProgress?.status === "pending";
  useEffect(() => {
    if (!ticking) return;
    const t = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [ticking]);
  const status = recording ? null : nativeVoiceStatus(pageVoiceState(inProgress, online), now);

  const hasText = draft.text.trim() !== "";
  const { correcting } = dictation;
  const att = useAttachments(chat);
  const canSend = (hasText || att.links.length > 0) && !att.uploading;

  // --- colar: o texto entra onde está o cursor; num campo em que ninguém tocou, no fim
  const selection = useRef<{ start: number; end: number } | null>(null);
  const [pasteNote, setPasteNote] = useState<{ text: string; err: boolean } | null>(null);
  const [pcNote, setPcNote] = useState<{ text: string; err: boolean } | null>(null);
  const paste = (p: Pasted) => {
    if (snap.readOnly || correcting) return;
    const t = chatTexts();
    setPasteNote(null);
    if (p.kind === "image") return att.add(p.data);
    if (p.kind === "empty") return setPasteNote({ text: t.pasteEmpty, err: false });
    if (p.kind === "denied") return setPasteNote({ text: Platform.OS === "ios" ? t.pasteDeniedIos : t.pasteDenied, err: true });
    const cur = drafts.get(pane);
    const next = insertAt(cur.text, selection.current, p.text);
    selection.current = { start: next.cursor, end: next.cursor };
    setRefused(null);
    drafts.set(pane, { text: next.text, voice: cur.voice && next.text.trim() !== "", raw: cur.raw, fromPc: cur.fromPc });
    // depois de o texto novo chegar ao campo
    setTimeout(() => field.current?.setSelection?.(next.cursor, next.cursor), 0);
  };

  const onText = (text: string) => {
    if (text === sent.current.text && Date.now() - sent.current.at < ECHO_MS) return;
    setRefused(null);
    setPasteNote(null);
    setPcNote(null);
    drafts.set(pane, { text, voice: draft.voice && text.trim() !== "", raw: draft.raw, fromPc: draft.fromPc });
  };

  // --- a caixa do Claude no PC: mesma linha e mesmos toques do Composer.tsx da página
  // enviado daqui: a linha some até a caixa do PC mudar
  const [pcDone, setPcDone] = useState<string | null>(null);
  const [pcOpen, setPcOpen] = useState(false);
  const pcKey = snap.pcInput ? JSON.stringify([snap.pcInput.kind, snap.pcInput.text.trim()]) : null;
  const [pcSeen, setPcSeen] = useState(pcKey);
  // sem notícia do PC (reconectando) não conta como mudança
  if (pcKey !== null && pcKey !== pcSeen) {
    setPcSeen(pcKey);
    setPcDone(null);
    setPcOpen(false);
  }
  const clearing = useRef(false);

  const offer = suggestions && !snap.readOnly && !snap.blocked && !recording && !correcting && inProgress?.status !== "pending" ? pcInputOffer(snap.pcInput, draft.text) : null;
  // a sugestão também some com o agente trabalhando e com algo já começado no celular
  const hidden = offer?.kind === "suggestion" && (snap.model.phase === "busy" || hasText || att.list.length > 0);
  const pcShown = offer && !hidden && pcKey !== pcDone ? offer : null;
  const pcView = pcShown ? pcInputPreview(pcShown.text, pcOpen) : null;

  const sendPcInput = (o: PcInput) => {
    const t = chatTexts();
    setPcNote(null);
    if (o.kind === "draft") {
      setPcNote({ text: t.sending, err: false });
      chat.enterPcDraft().then(
        () => setPcNote({ text: t.sent, err: false }),
        (e: Error) => {
          setPcDone(null);
          setPcNote({ text: t.notSent(e.message), err: true });
        },
      );
    } else {
      const why = chat.sendSuggestion(o.text);
      if (why) return setPcNote({ text: why, err: true });
    }
    setPcDone(pcKey);
    setPcOpen(false);
    onSent();
  };

  const editPcInput = (o: PcInput) => {
    const cur = drafts.get(pane);
    // o que já estava no campo fica
    const text = cur.text.trim() ? `${cur.text}\n${o.text}` : o.text;
    drafts.set(pane, { text, voice: cur.voice, raw: null, fromPc: cur.fromPc || o.kind === "draft" });
    selection.current = null;
    setPcOpen(false);
    setPcNote(o.kind === "draft" ? { text: chatTexts().willClear, err: false } : null);
    setTimeout(() => field.current?.focus?.(), 0);
  };

  const sendDraft = () => {
    if (correcting) return;
    const text = drafts.get(pane).text;
    if (att.uploading || (!text.trim() && !att.links.length)) return;
    const why = chat.send(att.links);
    setRefused(why);
    if (why) return;
    sent.current = { text, at: Date.now() };
    selection.current = null;
    setPasteNote(null);
    att.clear();
    onSent();
  };

  /** Texto trazido da caixa do PC: apaga a de lá antes, para não duplicar. */
  const clearThenSend = async () => {
    if (clearing.current) return;
    clearing.current = true;
    setPcNote({ text: chatTexts().clearing, err: false });
    const why = await chat.clearPcBox();
    clearing.current = false;
    if (why) return setPcNote({ text: why, err: true });
    setPcNote(null);
    sendDraft();
  };

  const send = () => {
    if (correcting || att.uploading) return;
    if (drafts.get(pane).fromPc) void clearThenSend();
    else sendDraft();
  };

  /** Um toque por vez: dois toques rápidos não abrem dois gravadores. */
  const mic = async () => {
    if (busy.current) return;
    busy.current = true;
    setStarting(true);
    try {
      if (recording) await voice.stopRecording(pane);
      else if (await voice.ensurePrivacy(askPrivacy)) {
        Keyboard.dismiss();
        // a leitura para e devolve o áudio antes de o gravador escolher o modo dele
        await reader?.setMuted(true);
        setNow(Date.now());
        await voice.startRecording();
      }
    } finally {
      if (!voice.getSnapshot().recording) void reader?.setMuted(false);
      busy.current = false;
      setStarting(false);
    }
  };

  const voiceAct = (a: VoiceAction) => {
    if (!inProgress) return;
    if (a === "cancel") voice.cancelSend(inProgress.id);
    else if (a === "retry") voice.retry(inProgress.id);
    else if (a === "discard") voice.discard(inProgress.id);
  };

  // o aviso some sozinho quando o motivo passa
  const note = refused && snap.blocked === refused ? refused : null;
  const prefix = draft.voice && hasText && chat.voice?.prefix_enabled !== false && !!chat.voice?.prefix_text.trim();

  return (
    <View style={[s.dock, { paddingBottom: keyboard > 0 ? 8 : Math.max(8, bottom) }]}>
      {!snap.readOnly && <PermissionCard chat={chat} snap={snap} s={s} c={c} keyboard={keyboard} />}
      {reader && <ReadBar reader={reader} s={s} c={c} />}

      {draft.voice && hasText && !correcting && !recording && (
        <View style={s.review}>
          <Text style={s.reviewText}>Revise o ditado. Nada foi enviado ainda.</Text>
          {prefix && <Text style={s.small}>Vai com o aviso de ditado por voz na primeira linha.</Text>}
          <View style={s.acts}>
            {draft.raw !== null && (
              <Pressable style={s.link} onPress={() => drafts.set(pane, { text: draft.raw ?? draft.text, voice: true, raw: null })} accessibilityRole="button">
                <Text style={s.linkLabel}>Voltar ao que foi transcrito</Text>
              </Pressable>
            )}
            <Pressable style={s.link} onPress={() => drafts.set(pane, EMPTY_DRAFT)} accessibilityRole="button">
              <Text style={s.linkLabel}>Apagar</Text>
            </Pressable>
          </View>
        </View>
      )}

      {note && (
        <Text style={[s.note, s.noteErr]} accessibilityRole="alert">
          {note}
        </Text>
      )}
      {dictation.note && <Text style={s.note}>{dictation.note}</Text>}
      {pasteNote && (
        <Text style={[s.note, pasteNote.err && s.noteErr]} accessibilityRole="alert">
          {pasteNote.text}
        </Text>
      )}
      {att.error && (
        <Text style={[s.note, s.noteErr]} accessibilityRole="alert">
          {att.error}
        </Text>
      )}
      {vs.notice && (
        <Pressable onPress={voice.dismissNotice} accessibilityRole="button" accessibilityHint="Toque para fechar o aviso">
          <Text style={[s.note, vs.notice.error && s.noteErr]} accessibilityRole={vs.notice.error ? "alert" : "text"}>
            {vs.notice.text}
          </Text>
        </Pressable>
      )}

      {correcting && (
        <View style={s.vstat} accessibilityLiveRegion="polite">
          <ActivityIndicator color={c.brand} />
          <View style={s.vstatText}>
            <Text style={s.vstatTitle}>Corrigindo…</Text>
            <Text style={s.vstatDetail}>O texto já está na caixa; a correção o melhora.</Text>
          </View>
          <Pressable style={s.btn} onPress={dictation.skip} accessibilityRole="button">
            <Text style={[s.btnText, { color: c.muted }]}>Pular correção</Text>
          </Pressable>
        </View>
      )}
      {status && (
        <View style={[s.vstat, status.tone === "wait" && { backgroundColor: c.waitSoft }, status.tone === "err" && { backgroundColor: c.recSoft }]} accessibilityLiveRegion="polite">
          {status.tone === "busy" ? <ActivityIndicator color={c.brand} /> : <Ionicons name={status.tone === "wait" ? "cloud-offline-outline" : "alert-circle-outline"} size={18} color={status.tone === "wait" ? c.wait : c.rec} />}
          <View style={s.vstatText}>
            <Text style={s.vstatTitle}>{status.title}</Text>
            {status.detail && <Text style={s.vstatDetail}>{status.detail}</Text>}
          </View>
          {status.actions.map((a) => (
            <Pressable key={a} style={[s.btn, { paddingHorizontal: 12 }, a === "retry" && { backgroundColor: c.surface }]} onPress={() => voiceAct(a)} accessibilityRole="button">
              <Text style={[s.btnText, a !== "retry" && { color: c.muted }]}>{ACTION_LABEL[a]}</Text>
            </Pressable>
          ))}
        </View>
      )}

      {recording && (
        <View style={s.rec}>
          <Pressable style={[s.round, s.soft]} onPress={() => void voice.cancelRecording()} accessibilityRole="button" accessibilityLabel="Descartar gravação">
            <Ionicons name="close" size={22} color={c.ink} />
          </Pressable>
          <View style={s.recMeter} accessible accessibilityLabel={`Gravando, ${clock(now - (vs.recording?.startedAt ?? now))}`}>
            <View style={[s.dot, { backgroundColor: c.rec }]} />
            <Text style={s.recTime}>{clock(Math.max(0, now - (vs.recording?.startedAt ?? now)))}</Text>
            <View style={s.recTrack}>
              <View style={[s.recFill, { width: `${Math.round(vs.level * 100)}%` }]} />
            </View>
          </View>
          <Pressable style={[s.round, { backgroundColor: c.rec }]} disabled={starting} onPress={() => void mic()} accessibilityRole="button" accessibilityLabel="Terminar e transcrever">
            <Ionicons name="checkmark" size={24} color="#fff" />
          </Pressable>
        </View>
      )}
      {pcNote && (
        <Text style={[s.note, pcNote.err && s.noteErr]} accessibilityRole={pcNote.err ? "alert" : "text"}>
          {pcNote.text}
        </Text>
      )}
      {pcShown && pcView && (
        <View style={s.review}>
          <ScrollView style={{ maxHeight: Math.max(88, (height - keyboard) * 0.25) }} keyboardShouldPersistTaps="handled">
            <Text style={s.reviewText}>
              <Text style={s.small}>{`${pcShown.kind === "draft" ? chatTexts().onPc : chatTexts().suggestion}: `}</Text>
              {pcView.text}
            </Text>
          </ScrollView>
          <View style={s.acts}>
            <Pressable style={s.link} onPress={() => sendPcInput(pcShown)} accessibilityRole="button" accessibilityLabel={pcShown.kind === "draft" ? chatTexts().sendPcDraft : chatTexts().sendSuggestion}>
              <Text style={s.linkLabel}>{chatTexts().send}</Text>
            </Pressable>
            <Pressable style={s.link} onPress={() => editPcInput(pcShown)} accessibilityRole="button" accessibilityLabel={pcShown.kind === "draft" ? chatTexts().editPcDraft : chatTexts().editSuggestion}>
              <Text style={s.linkLabel}>{chatTexts().edit}</Text>
            </Pressable>
            {(pcView.cut || pcOpen) && (
              <Pressable style={s.link} onPress={() => setPcOpen((v) => !v)} accessibilityRole="button" accessibilityState={{ expanded: pcOpen }}>
                <Text style={s.linkLabel}>{pcOpen ? chatTexts().less : chatTexts().more}</Text>
              </Pressable>
            )}
          </View>
        </View>
      )}
      {/* gravando, o campo sai da vista mas fica montado: o texto e o cursor continuam */}
      <View style={[s.compose, recording && { display: "none" }]}>
        {att.list.length > 0 && (
          <View style={s.thumbs}>
            {att.list.map((a) => (
              <View key={a.id} style={s.thumb}>
                <Image source={{ uri: a.uri }} style={s.thumbImg} accessibilityLabel={chatTexts().pastedImage} />
                {a.link === null && a.error === null && <ActivityIndicator color={c.brand} accessibilityLabel={chatTexts().uploading} />}
                {a.error !== null && <Ionicons name="alert-circle" size={22} color={c.rec} />}
                <Pressable style={s.thumbX} onPress={() => att.remove(a.id)} accessibilityRole="button" accessibilityLabel={chatTexts().removeImage}>
                  <Ionicons name="close-circle" size={20} color={c.ink} />
                </Pressable>
              </View>
            ))}
          </View>
        )}
        <TextInput
          ref={field}
          style={[s.field, { maxHeight: Math.max(88, (height - keyboard) * 0.3) }, correcting && s.off]}
          value={draft.text}
          onChangeText={onText}
          onSelectionChange={(e) => {
            selection.current = e.nativeEvent.selection;
          }}
          multiline
          editable={!snap.readOnly && !correcting}
          placeholder={snap.readOnly ? "O PC está em somente leitura" : "Escreva ou toque no microfone"}
          placeholderTextColor={c.faint}
          accessibilityLabel="Mensagem para o agente"
          keyboardAppearance={c.dark ? "dark" : "light"}
          selectionColor={c.brand}
        />
        <View style={s.bar}>
          {snap.canStop && (
            <Pressable style={s.stop} onPress={() => void chat.stopAgent()} accessibilityRole="button" accessibilityLabel="Parar o agente" accessibilityHint="Interrompe o agente, como o Esc no terminal">
              <Ionicons name="stop" size={16} color={c.ink} />
              <Text style={s.btnText}>Parar</Text>
            </Pressable>
          )}
          <PasteButton disabled={snap.readOnly || correcting} onPaste={paste} s={s} c={c} />
          <View style={s.grow} />
          <Pressable
            style={[s.round, !hasText && s.brand, (snap.readOnly || starting || correcting) && s.off]}
            disabled={snap.readOnly || starting || correcting}
            onPress={() => void mic()}
            accessibilityRole="button"
            accessibilityLabel={hasText ? "Ditar mais" : "Falar"}
          >
            <Ionicons name="mic" size={22} color={hasText ? c.muted : c.brandInk} />
          </Pressable>
          {(hasText || att.list.length > 0) && (
            <Pressable style={[s.round, s.brand, (snap.readOnly || correcting || !canSend) && s.off]} disabled={snap.readOnly || correcting || !canSend} onPress={send} accessibilityRole="button" accessibilityLabel="Enviar">
              <Ionicons name="send" size={19} color={c.brandInk} />
            </Pressable>
          )}
        </View>
      </View>
    </View>
  );
}

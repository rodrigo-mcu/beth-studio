import Ionicons from "@expo/vector-icons/Ionicons";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Keyboard, Pressable, Text, TextInput, useWindowDimensions, View } from "react-native";
import type { ChatController, ChatSnapshot } from "@/chat/controller";
import { takeInProgress } from "@/chat/dictation";
import { EMPTY_DRAFT, type DraftStore } from "@/chat/drafts";
import { ACTION_LABEL, nativeVoiceStatus, type VoiceAction } from "@/shared/voiceStatus";
import { clock } from "@/voice/describe";
import { pageVoiceState } from "@/voice/pageState";
import { voice } from "@/voice/service";
import { askPrivacy } from "../askPrivacy";
import type { Palette } from "../phoneColors";
import { PermissionCard } from "./PermissionCard";
import type { ChatStyles } from "./styles";
import type { useDictation } from "./useDictation";

// O rodapé do chat nativo: cartão de permissão, ditado, campo e botões. Mesmas regras do Composer.tsx da página,
// menos o que fica para a etapa 2 (imagem, "/", sugestão do Claude): para isso há "Abrir na página".

/** O teclado do iPhone pode devolver o texto antigo logo depois de o campo ser limpo (correção automática). */
const ECHO_MS = 400;

interface Props {
  chat: ChatController;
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
}

export function Composer({ chat, snap, drafts, pane, online, dictation, s, c, keyboard, bottom, onSent }: Props) {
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

  const onText = (text: string) => {
    if (text === sent.current.text && Date.now() - sent.current.at < ECHO_MS) return;
    setRefused(null);
    drafts.set(pane, { text, voice: draft.voice && text.trim() !== "", raw: draft.raw });
  };

  const send = () => {
    if (correcting) return;
    const text = drafts.get(pane).text;
    if (!text.trim()) return;
    const why = chat.send();
    setRefused(why);
    if (why) return;
    sent.current = { text, at: Date.now() };
    onSent();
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
        setNow(Date.now());
        await voice.startRecording();
      }
    } finally {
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
      {/* gravando, o campo sai da vista mas fica montado: o texto e o cursor continuam */}
      <View style={[s.compose, recording && { display: "none" }]}>
        <TextInput
          ref={field}
          style={[s.field, { maxHeight: Math.max(88, (height - keyboard) * 0.3) }, correcting && s.off]}
          value={draft.text}
          onChangeText={onText}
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
          {hasText && (
            <Pressable style={[s.round, s.brand, (snap.readOnly || correcting) && s.off]} disabled={snap.readOnly || correcting} onPress={send} accessibilityRole="button" accessibilityLabel="Enviar">
              <Ionicons name="send" size={19} color={c.brandInk} />
            </Pressable>
          )}
        </View>
      </View>
    </View>
  );
}

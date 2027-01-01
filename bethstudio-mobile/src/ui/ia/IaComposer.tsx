import Ionicons from "@expo/vector-icons/Ionicons";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Keyboard, Pressable, Text, TextInput, useWindowDimensions, View } from "react-native";
import { placeTake } from "@/chat/dictation";
import type { DraftStore } from "@/chat/drafts";
import { ACTION_LABEL, nativeVoiceStatus, type VoiceAction } from "@/shared/voiceStatus";
import { clock } from "@/voice/describe";
import { pageVoiceState } from "@/voice/pageState";
import { voice } from "@/voice/service";
import { askPrivacy } from "../askPrivacy";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";

// Rodapé da conversa com IA: campo, microfone e Enviar/Parar. O ditado entra no campo como veio da
// transcrição (sem a correção por IA do PC, que mandaria o texto a mais uma empresa) e a pessoa revisa.

/** O teclado do iPhone pode devolver o texto antigo logo depois de o campo ser limpo. */
const ECHO_MS = 400;

interface Props {
  conv: string;
  drafts: DraftStore<string>;
  /** a tela está à vista */
  active: boolean;
  online: boolean;
  answering: boolean;
  canSend: boolean;
  onSend: () => void;
  onStop: () => void;
  s: ChatStyles;
  c: Palette;
  keyboard: number;
  bottom: number;
}

export function IaComposer({ conv, drafts, active, online, answering, canSend, onSend, onStop, s, c, keyboard, bottom }: Props) {
  const { height } = useWindowDimensions();
  const draft = useSyncExternalStore(drafts.subscribe, () => drafts.get(conv));
  const vs = useSyncExternalStore(voice.subscribe, voice.getSnapshot);
  const sent = useRef({ text: "", at: 0 });
  const busy = useRef(false);
  const [starting, setStarting] = useState(false);

  // o áudio desta conversa vira texto no campo, e só então sai da fila
  const handled = useRef(new Set<string>());
  const { takes } = vs;
  useEffect(() => {
    if (!active) return;
    for (const t of takes) {
      if (t.status !== "ready" || t.chat !== conv || handled.current.has(t.id)) continue;
      handled.current.add(t.id);
      void placeTake(t, conv, drafts, (id) => voice.delivered(id));
    }
  }, [active, takes, conv, drafts]);

  const recording = !!vs.recording;
  const mine = [...takes].reverse().find((t) => t.chat === conv && t.status !== "recording" && t.status !== "ready");
  const [now, setNow] = useState(() => Date.now());
  const ticking = recording || mine?.status === "pending";
  useEffect(() => {
    if (!ticking) return;
    const t = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [ticking]);
  const status = recording ? null : nativeVoiceStatus(pageVoiceState(mine, online), now);
  const hasText = draft.text.trim() !== "";
  const elapsed = clock(Math.max(0, now - (vs.recording?.startedAt ?? now)));

  const onText = (text: string) => {
    if (text === sent.current.text && Date.now() - sent.current.at < ECHO_MS) return;
    drafts.set(conv, { text, voice: draft.voice && text.trim() !== "", raw: null });
  };
  const send = () => {
    sent.current = { text: draft.text, at: Date.now() };
    onSend();
  };
  /** Um toque por vez: dois toques rápidos não abrem dois gravadores. */
  const mic = async () => {
    if (busy.current) return;
    busy.current = true;
    setStarting(true);
    try {
      if (recording) await voice.stopRecording(undefined, conv);
      else if (await voice.ensurePrivacy(() => askPrivacy(true))) {
        Keyboard.dismiss();
        setNow(Date.now());
        await voice.startRecording();
      }
    } finally {
      busy.current = false;
      setStarting(false);
    }
  };
  const act = (a: VoiceAction) => {
    if (!mine) return;
    if (a === "cancel") voice.cancelSend(mine.id);
    else if (a === "retry") voice.retry(mine.id);
    else if (a === "discard") voice.discard(mine.id);
  };

  return (
    <View style={[s.dock, { paddingBottom: keyboard > 0 ? 8 : Math.max(8, bottom) }]}>
      {draft.voice && hasText && !recording && <Text style={s.note}>Revise o ditado. Nada foi enviado ainda.</Text>}
      {vs.notice && (
        <Pressable onPress={voice.dismissNotice} accessibilityRole="button" accessibilityHint="Toque para fechar o aviso">
          <Text style={[s.note, vs.notice.error && s.noteErr]} accessibilityRole={vs.notice.error ? "alert" : "text"}>
            {vs.notice.text}
          </Text>
        </Pressable>
      )}
      {status && (
        <View style={[s.vstat, status.tone === "wait" && { backgroundColor: c.waitSoft }, status.tone === "err" && { backgroundColor: c.recSoft }]} accessibilityLiveRegion="polite">
          {status.tone === "busy" ? <ActivityIndicator color={c.brand} /> : <Ionicons name={status.tone === "wait" ? "cloud-offline-outline" : "alert-circle-outline"} size={18} color={status.tone === "wait" ? c.wait : c.rec} />}
          <View style={s.vstatText}>
            <Text style={s.vstatTitle}>{status.title}</Text>
            {status.detail && <Text style={s.vstatDetail}>{status.detail}</Text>}
          </View>
          {status.actions.map((a) => (
            <Pressable key={a} style={[s.btn, { paddingHorizontal: 12 }]} onPress={() => act(a)} accessibilityRole="button">
              <Text style={s.btnText}>{ACTION_LABEL[a]}</Text>
            </Pressable>
          ))}
        </View>
      )}
      {recording && (
        <View style={s.rec}>
          <Pressable style={[s.round, s.soft]} onPress={() => void voice.cancelRecording()} accessibilityRole="button" accessibilityLabel="Descartar gravação">
            <Ionicons name="close" size={22} color={c.ink} />
          </Pressable>
          <View style={s.recMeter} accessible accessibilityLabel={`Gravando, ${elapsed}`}>
            <View style={[s.dot, { backgroundColor: c.rec }]} />
            <Text style={s.recTime}>{elapsed}</Text>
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
      <View style={[s.compose, { flexDirection: "row", alignItems: "flex-end" }, recording && { display: "none" }]}>
        <TextInput
          style={[s.field, { flex: 1, maxHeight: Math.max(88, (height - keyboard) * 0.3) }]}
          value={draft.text}
          onChangeText={onText}
          multiline
          placeholder="Mensagem"
          placeholderTextColor={c.faint}
          accessibilityLabel="Mensagem para o modelo"
          keyboardAppearance={c.dark ? "dark" : "light"}
          selectionColor={c.brand}
        />
        <Pressable style={[s.round, starting && s.off]} disabled={starting} onPress={() => void mic()} accessibilityRole="button" accessibilityLabel={hasText ? "Ditar mais" : "Falar"}>
          <Ionicons name="mic" size={22} color={c.muted} />
        </Pressable>
        {answering ? (
          <Pressable style={[s.round, s.soft]} onPress={onStop} accessibilityRole="button" accessibilityLabel="Parar a resposta">
            <Ionicons name="stop" size={18} color={c.ink} />
          </Pressable>
        ) : (
          <Pressable style={[s.round, s.brand, (!hasText || !canSend) && s.off]} disabled={!hasText || !canSend} onPress={send} accessibilityRole="button" accessibilityLabel="Enviar">
            <Ionicons name="send" size={19} color={c.brandInk} />
          </Pressable>
        )}
      </View>
    </View>
  );
}

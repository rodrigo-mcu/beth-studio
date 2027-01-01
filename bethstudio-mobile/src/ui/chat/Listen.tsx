import Ionicons from "@expo/vector-icons/Ionicons";
import { createContext, useContext, useSyncExternalStore } from "react";
import { ActivityIndicator, Pressable, Text, View } from "react-native";
import { problemText, type Reader, type ReaderApi } from "@/chat/reader";
import { chatTexts } from "@/chat/texts";
import { rateLabel } from "@/shared/speaker";
import type { Palette } from "../phoneColors";
import type { ChatStyles } from "./styles";

// "Ouvir": o botão de cada resposta e a barra acima do campo. Cada um assina só o que mostra: avançar a
// leitura não redesenha a lista de mensagens.

export const ReaderContext = createContext<{ reader: Reader; api: ReaderApi } | null>(null);

const none = () => () => undefined;

export function ListenButton({ id, text, s, c }: { id: string; text: string; s: ChatStyles; c: Palette }) {
  const ctx = useContext(ReaderContext);
  const status = useSyncExternalStore(ctx?.reader.subscribe ?? none, () => {
    const r = ctx?.reader.getSnapshot();
    return r?.loading === id ? "loading" : r && r.status !== "idle" && r.key === id ? "active" : "idle";
  });
  if (!ctx) return null;
  const t = chatTexts();
  return (
    <Pressable style={s.action} hitSlop={6} onPress={() => void ctx.reader.toggle(id, text, ctx.api)} accessibilityRole="button" accessibilityLabel={status === "idle" ? t.listenReply : t.stopReading}>
      {status === "loading" ? <ActivityIndicator size="small" color={c.muted} /> : <Ionicons name={status === "active" ? "stop" : "volume-medium-outline"} size={16} color={c.muted} />}
      <Text style={s.actionText}>{status === "idle" ? t.listen : t.stop}</Text>
    </Pressable>
  );
}

export function ReadBar({ reader, s, c }: { reader: Reader; s: ChatStyles; c: Palette }) {
  const r = useSyncExternalStore(reader.subscribe, reader.getSnapshot);
  const t = chatTexts();
  if (r.status === "idle" && !r.loading && !r.note) return null;
  const playing = r.status === "playing";
  const line = r.note ?? (r.loading ? t.preparing : r.problem ? problemText(r) : `${playing ? t.reading : t.paused} ${r.index + 1}/${r.total}`);
  return (
    <View style={s.readBar} accessibilityLabel={t.readingBar}>
      {r.status !== "idle" && (
        <Pressable style={s.round} onPress={() => (playing ? reader.pause() : void reader.resume())} accessibilityRole="button" accessibilityLabel={playing ? t.pause : t.resume}>
          <Ionicons name={playing ? "pause" : "play"} size={20} color={c.ink} />
        </Pressable>
      )}
      <Text style={[s.readText, r.problem && s.noteErr]} accessibilityRole={r.problem ? "alert" : "text"}>
        {line}
      </Text>
      {r.status !== "idle" && (
        <Pressable style={s.round} onPress={() => reader.cycleRate()} accessibilityRole="button" accessibilityLabel={t.speed(rateLabel(r.rate))}>
          <Text style={s.btnText}>{rateLabel(r.rate)}</Text>
        </Pressable>
      )}
      <Pressable style={s.round} onPress={() => void reader.stop()} accessibilityRole="button" accessibilityLabel={t.stopReading}>
        <Ionicons name="close" size={22} color={c.muted} />
      </Pressable>
    </View>
  );
}

import { memo, useState } from "react";
import { ActivityIndicator, Pressable, Text, View } from "react-native";
import { broken, replyNote, splitStable, usd } from "@/ia/texts";
import { running, type Message } from "@/ia/types";
import { MarkdownView, useCopy } from "../chat/MarkdownView";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";

interface Props {
  m: Message;
  /** nome do modelo, se ainda está na lista */
  model: string;
  /** última resposta: pode ser gerada de novo */
  last: boolean;
  /** acompanhando a resposta agora */
  live: boolean;
  /** o que ela está usando agora; "" = nada */
  using: string;
  canRedo: boolean;
  onRedo: () => void;
  onReport: (m: Message) => void;
  s: ChatStyles;
  c: Palette;
  k: number;
}

export const IaRow = memo(function IaRow({ m, model, last, live, using, canRedo, onRedo, onReport, s, c, k }: Props) {
  const [done, copy] = useCopy();
  const [open, setOpen] = useState(false);
  if (m.papel === "pessoa") {
    return (
      <View style={[s.brow, s.browUser, s.rowFirst]}>
        <Pressable style={[s.bubble, s.bubbleUser]} onLongPress={() => copy(m.texto)} accessibilityHint="Toque e segure para copiar">
          <Text style={s.text} selectable>
            {m.texto}
          </Text>
          {done && <Text style={s.small}>Copiado</Text>}
        </Pressable>
      </View>
    );
  }
  if (m.substituida && !open) {
    return (
      <Pressable style={[s.chip, s.rowFirst]} onPress={() => setOpen(true)} accessibilityRole="button">
        <Text style={s.chipText}>Mostrar a resposta anterior</Text>
      </Pressable>
    );
  }
  const busy = running(m.estado);
  const note = replyNote(m);
  const [head, tail] = busy ? splitStable(m.texto) : [m.texto, ""];
  const act = (label: string, onPress: () => void, disabled = false) => (
    <Pressable style={[s.link, disabled && s.off]} disabled={disabled} onPress={onPress} accessibilityRole="button">
      <Text style={s.linkLabel}>{label}</Text>
    </Pressable>
  );
  return (
    <View style={[s.rowFirst, { gap: 4 }, m.substituida && { opacity: 0.7 }]}>
      <View style={[s.bubble, s.bubbleAgent]} accessibilityLiveRegion={busy ? "none" : "polite"}>
        {head !== "" && <MarkdownView text={head} s={s} k={k} />}
        {tail !== "" && <MarkdownView text={tail} s={s} k={k} />}
        {busy && live && (m.texto === "" || using !== "") && (
          <View style={{ flexDirection: "row", gap: 8, marginTop: m.texto === "" ? 0 : 8 }} accessibilityLiveRegion="polite">
            <ActivityIndicator color={c.muted} />
            <Text style={[s.small, { flexShrink: 1 }]}>{using || "Pensando…"}</Text>
          </View>
        )}
        {busy && !live && <Text style={s.small}>A resposta continua no PC. Ela aparece quando a conexão voltar.</Text>}
        {note && <Text style={[s.small, m.texto !== "" && { marginTop: 8 }, broken(m) && { color: c.rec }]}>{note}</Text>}
      </View>
      {!busy && (
        <View style={[s.acts, { paddingHorizontal: 6, alignItems: "center" }]}>
          {m.texto !== "" && act(done ? "Copiado" : "Copiar", () => copy(m.texto))}
          {last && act(broken(m) ? "Tentar de novo" : "Gerar de novo", onRedo, !canRedo)}
          {m.texto !== "" && act("Denunciar", () => onReport(m))}
          {m.substituida && act("Esconder", () => setOpen(false))}
          <Text style={[s.meta, { flexShrink: 1 }]}>{[model, m.custo_usd ? `${m.custo_estimado ? "até " : ""}${usd(m.custo_usd)}` : ""].filter(Boolean).join(" · ")}</Text>
        </View>
      )}
    </View>
  );
});

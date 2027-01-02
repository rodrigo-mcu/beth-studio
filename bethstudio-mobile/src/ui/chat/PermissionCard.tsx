import { useState } from "react";
import { Pressable, ScrollView, Text, useWindowDimensions, View } from "react-native";
import type { ChatController, ChatSnapshot } from "@/chat/controller";
import { optionText, type PermissionKind } from "@/shared/permission";
import type { Palette } from "../phoneColors";
import type { ChatStyles } from "./styles";

/**
 * Pedido de permissão do agente: o que será permitido, inteiro e rolável, com Permitir e Negar sempre à vista.
 * A proteção (uma resposta por id, 600 ms num cartão novo) está em src/chat/permission.ts.
 */
interface Props {
  chat: Pick<ChatController, "answer">;
  snap: Pick<ChatSnapshot, "permission" | "perm" | "canAnswer" | "conn">;
  s: ChatStyles;
  c: Palette;
  keyboard: number;
  /** um terceiro botão, embaixo dos outros: responde "option" */
  extra?: string;
}

export function PermissionCard({ chat, snap, s, c, keyboard, extra }: Props) {
  const { height } = useWindowDimensions();
  const view = snap.permission;
  const perm = snap.perm;
  const [box, setBox] = useState(0);
  const [content, setContent] = useState(0);
  const [end, setEnd] = useState(false);
  const more = box > 0 && content - box > 8 && !end;
  if (!view) {
    return perm.note ? (
      <Text style={[s.note, s.noteErr]} accessibilityRole="alert">
        {perm.note}
      </Text>
    ) : null;
  }
  const off = !snap.canAnswer;
  // o id é o do pedido DESENHADO: se ele mudou antes do toque, nada é respondido
  const answer = (kind: PermissionKind, label = "") => void chat.answer(kind, view.id, label);
  const status = snap.conn !== "open" ? "Sem conexão com o PC." : perm.phase === "sent" || view.answered ? "Respondido. Esperando o agente…" : perm.phase === "sending" ? "Respondendo…" : "";
  return (
    <View style={[s.card, { maxHeight: Math.max(200, (height - keyboard) * 0.62) }]} accessibilityLabel="O agente pede permissão">
      <ScrollView
        key={view.id}
        style={{ flexShrink: 1 }}
        nestedScrollEnabled
        persistentScrollbar
        keyboardShouldPersistTaps="handled"
        onScroll={(e) => {
          const { contentOffset, contentSize, layoutMeasurement } = e.nativeEvent;
          setEnd(contentSize.height - contentOffset.y - layoutMeasurement.height <= 8);
        }}
        scrollEventThrottle={100}
        onLayout={(e) => setBox(e.nativeEvent.layout.height)}
        onContentSizeChange={(_, h) => {
          setContent(h);
          setEnd(false);
        }}
      >
        <Text style={s.cardTitle}>{view.question}</Text>
        <Text style={s.cardSub}>{view.tool}</Text>
        <Text style={s.cardBody} selectable>
          {view.body}
        </Text>
        {view.others.map((o) => (
          <Pressable key={o.label} style={[s.opt, off && s.off]} disabled={off} onPress={() => answer("option", o.label)} accessibilityRole="button">
            <Text style={s.optText}>{optionText(o)}</Text>
          </Pressable>
        ))}
      </ScrollView>
      {more && <Text style={[s.small, { textAlign: "center", paddingTop: 4 }]}>Role para ver o resto do pedido</Text>}
      {perm.note ? (
        <Text style={[s.note, s.noteErr, { marginHorizontal: 4 }]} accessibilityRole="alert">
          {perm.note}
        </Text>
      ) : (
        !!status && (
          <Text style={[s.note, { marginHorizontal: 4 }]} accessibilityLiveRegion="polite">
            {status}
          </Text>
        )
      )}
      <View style={s.permRow}>
        <Pressable style={[s.btn, s.grow, { borderWidth: 1, borderColor: c.line, backgroundColor: c.surface }, off && s.off]} disabled={off} onPress={() => answer("deny")} accessibilityRole="button" accessibilityState={{ disabled: off }}>
          <Text style={s.btnText}>Negar</Text>
        </Pressable>
        <Pressable style={[s.btn, s.grow, s.brand, off && s.off]} disabled={off} onPress={() => answer("allow")} accessibilityRole="button" accessibilityState={{ disabled: off }}>
          <Text style={[s.btnText, { color: c.brandInk }]}>Permitir</Text>
        </Pressable>
      </View>
      {extra && (
        <Pressable style={[s.opt, { alignItems: "center" }, off && s.off]} disabled={off} onPress={() => answer("option")} accessibilityRole="button" accessibilityState={{ disabled: off }}>
          <Text style={s.optText}>{extra}</Text>
        </Pressable>
      )}
    </View>
  );
}

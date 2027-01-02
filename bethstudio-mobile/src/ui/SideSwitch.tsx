// O seletor Chat | Terminal: a faixa do topo das duas telas de um terminal, sempre no mesmo lugar.

import Ionicons from "@expo/vector-icons/Ionicons";
import { Pressable, StyleSheet, Text, View } from "react-native";
import type { Side } from "@/chat/side";
import type { Palette } from "./phoneColors";

/** Altura da faixa, sem a área do relógio. */
export const SWITCH_HEIGHT = 46;

const SIDES: { id: Side; label: string; icon: "chatbubble-outline" | "terminal-outline" }[] = [
  { id: "chat", label: "Chat", icon: "chatbubble-outline" },
  { id: "term", label: "Terminal", icon: "terminal-outline" },
];

export function SideSwitch({ side, onPick, top, c }: { side: Side; onPick: (s: Side) => void; top: number; c: Palette }) {
  return (
    <View style={{ paddingTop: top, backgroundColor: c.bg }}>
      <View style={[s.bar, { backgroundColor: c.bg }]} accessibilityRole="tablist">
        {SIDES.map((o) => {
          const on = side === o.id;
          return (
            <Pressable key={o.id} style={[s.btn, o.id === "chat" ? s.left : s.right, { borderColor: on ? c.brand : c.faint }, on && { backgroundColor: c.brand }]} onPress={() => onPick(o.id)} accessibilityRole="tab" accessibilityLabel={o.label} accessibilityState={{ selected: on }}>
              <Ionicons name={o.icon} size={16} color={on ? c.brandInk : c.muted} />
              <Text style={[s.text, { color: on ? c.brandInk : c.muted }]}>{o.label}</Text>
            </Pressable>
          );
        })}
      </View>
    </View>
  );
}

const s = StyleSheet.create({
  bar: { height: SWITCH_HEIGHT, flexDirection: "row", paddingHorizontal: 12, paddingVertical: 5 },
  btn: { flex: 1, flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 6, borderWidth: 1 },
  left: { borderTopLeftRadius: 10, borderBottomLeftRadius: 10 },
  right: { borderTopRightRadius: 10, borderBottomRightRadius: 10 },
  text: { fontSize: 15, fontWeight: "600" },
});

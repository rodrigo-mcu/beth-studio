import type { ReactNode } from "react";
import { KeyboardAvoidingView, Modal, Platform, Pressable, ScrollView, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";

interface Props {
  title: string;
  onClose: () => void;
  s: ChatStyles;
  c: Palette;
  children: ReactNode;
  /** botões fixos embaixo */
  foot?: ReactNode;
}

/** Folha de baixo para cima, com as cores e os botões do chat nativo. */
export function Sheet({ title, onClose, s, c, children, foot }: Props) {
  const insets = useSafeAreaInsets();
  return (
    <Modal visible transparent animationType="slide" onRequestClose={onClose}>
      <KeyboardAvoidingView behavior={Platform.OS === "ios" ? "padding" : undefined} style={{ flex: 1, justifyContent: "flex-end" }}>
        <Pressable style={s.scrim} onPress={onClose} accessibilityLabel="Fechar" />
        <View style={{ maxHeight: "88%", backgroundColor: c.surface, borderTopLeftRadius: 18, borderTopRightRadius: 18, paddingTop: 16, paddingBottom: Math.max(12, insets.bottom) }} accessibilityViewIsModal>
          <Text style={[s.title, { paddingHorizontal: 18, paddingBottom: 8 }]} accessibilityRole="header">
            {title}
          </Text>
          <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ paddingHorizontal: 18, paddingBottom: 12, gap: 10 }}>
            {children}
          </ScrollView>
          {foot && <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: 10, paddingHorizontal: 18, paddingTop: 8 }}>{foot}</View>}
        </View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

export function Btn({ label, onPress, main, disabled, s, c }: { label: string; onPress: () => void; main?: boolean; disabled?: boolean; s: ChatStyles; c: Palette }) {
  return (
    <Pressable style={[s.btn, main ? s.brand : s.soft, disabled && s.off]} disabled={disabled} onPress={onPress} accessibilityRole="button" accessibilityState={{ disabled: !!disabled }}>
      <Text style={[s.btnText, main && { color: c.brandInk }]}>{label}</Text>
    </Pressable>
  );
}

import Ionicons from "@expo/vector-icons/Ionicons";
import * as Clipboard from "expo-clipboard";
import { useCallback, useEffect, useState } from "react";
import { AppState, Platform, Pressable } from "react-native";
import { clipboard, IMAGE_OPTIONS } from "@/chat/clipboardNative";
import { readClipboard, type Pasted } from "@/chat/paste";
import { chatTexts } from "@/chat/texts";
import type { Palette } from "../phoneColors";
import type { ChatStyles } from "./styles";

// Colar. No iPhone (iOS 16+) é o botão do sistema (UIPasteControl): um toque cola, sem o alerta "Permitir colar"
// que apareceria a cada vez com um botão próprio. Ele só fica ativo com algo copiado e não responde quando não há;
// por isso, sem nada copiado (e no Android) vale o botão comum, que diz o que falta.

interface Props {
  disabled: boolean;
  onPaste: (p: Pasted) => void;
  s: ChatStyles;
  c: Palette;
}

export function PasteButton({ disabled, onPaste, s, c }: Props) {
  const system = Platform.OS === "ios" && Clipboard.isPasteButtonAvailable;
  const [has, setHas] = useState(false);
  /** conferir não mostra o aviso de permissão; ler mostraria */
  const check = useCallback(() => {
    if (!system) return;
    void Promise.all([clipboard.hasText(), clipboard.hasImage()]).then(
      ([a, b]) => setHas(a || b),
      () => undefined,
    );
  }, [system]);
  useEffect(() => {
    if (!system) return;
    check();
    // copiou aqui mesmo, ou voltou de outro app
    const clip = Clipboard.addClipboardListener(check);
    const app = AppState.addEventListener("change", (st) => st === "active" && check());
    return () => {
      clip.remove();
      app.remove();
    };
  }, [system, check]);

  const t = chatTexts();
  if (system && has && !disabled)
    return (
      <Clipboard.ClipboardPasteButton
        style={s.pasteSystem}
        displayMode="iconOnly"
        cornerStyle="capsule"
        backgroundColor={c.surface2}
        foregroundColor={c.ink}
        acceptedContentTypes={["plain-text", "image"]}
        imageOptions={IMAGE_OPTIONS}
        accessibilityLabel={t.paste}
        onPress={(d) => onPaste(d.type === "text" ? { kind: "text", text: d.text } : { kind: "image", data: d.data })}
      />
    );
  return (
    <Pressable style={[s.round, disabled && s.off]} disabled={disabled} onPress={() => void readClipboard(clipboard).then(onPaste).finally(check)} accessibilityRole="button" accessibilityLabel={t.paste}>
      <Ionicons name="clipboard-outline" size={21} color={c.muted} />
    </Pressable>
  );
}

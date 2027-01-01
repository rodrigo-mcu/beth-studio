import { useState } from "react";
import { TextInput } from "react-native";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";
import { Btn, Sheet } from "./Sheet";

export function RenameSheet({ title, onSave, onClose, s, c }: { title: string; onSave: (t: string) => void; onClose: () => void; s: ChatStyles; c: Palette }) {
  const [text, setText] = useState(title);
  const save = () => {
    if (text.trim()) onSave(text.trim());
  };
  return (
    <Sheet
      title="Nome da conversa"
      onClose={onClose}
      s={s}
      c={c}
      foot={
        <>
          <Btn label="Cancelar" onPress={onClose} s={s} c={c} />
          <Btn label="Salvar" main disabled={!text.trim()} onPress={save} s={s} c={c} />
        </>
      }
    >
      <TextInput style={s.field} value={text} onChangeText={setText} maxLength={80} autoFocus selectTextOnFocus returnKeyType="done" onSubmitEditing={save} accessibilityLabel="Nome da conversa" keyboardAppearance={c.dark ? "dark" : "light"} />
    </Sheet>
  );
}

import * as Clipboard from "expo-clipboard";
import Constants from "expo-constants";
import { useState } from "react";
import { Pressable, Text, TextInput } from "react-native";
import { MAX_EXCERPT, REASONS, reportUrl, sendReport } from "@/ia/report";
import type { Message } from "@/ia/types";
import { nativeHttp } from "@/voice/http";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";
import { Btn, Sheet } from "./Sheet";

/** Denunciar uma resposta sem sair do app. Vai só o que está nos campos. */
export function ReportSheet({ message, onClose, onSent, s, c }: { message: Message; onClose: () => void; onSent: () => void; s: ChatStyles; c: Palette }) {
  const url = reportUrl(Constants.expoConfig?.extra);
  const [motivo, setMotivo] = useState<string | null>(null);
  const [trecho, setTrecho] = useState(message.texto.slice(0, MAX_EXCERPT));
  const [comentario, setComentario] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const send = async () => {
    if (!url || !motivo) return;
    setBusy(true);
    const err = await sendReport(nativeHttp, url, { motivo, trecho, comentario, provedor: message.provedor ?? "", modelo: message.modelo ?? "", app: Constants.expoConfig?.version ?? "" });
    setBusy(false);
    setError(err);
    if (!err) onSent();
  };
  const input = [s.field, { borderRadius: 12, maxHeight: 180 }];
  return (
    <Sheet
      title="Denunciar resposta"
      onClose={onClose}
      s={s}
      c={c}
      foot={
        <>
          <Btn label="Cancelar" onPress={onClose} s={s} c={c} />
          {url ? <Btn label="Enviar denúncia" main disabled={busy || !motivo} onPress={() => void send()} s={s} c={c} /> : <Btn label="Copiar o trecho" main onPress={() => void Clipboard.setStringAsync(trecho)} s={s} c={c} />}
        </>
      }
    >
      {!url && (
        <Text style={[s.note, s.noteErr, { marginHorizontal: 0, marginTop: 0 }]} accessibilityRole="alert">
          Esta versão do app ainda não tem para onde enviar denúncias. Nada será enviado.
        </Text>
      )}
      <Text style={s.small}>{url ? "Vai para a MCU só o que está abaixo, com o nome do modelo. Apague o que não quiser enviar." : "Você pode copiar o trecho para guardar."}</Text>
      {url &&
        REASONS.map((x) => (
          <Pressable key={x} style={[s.opt, { marginBottom: 0 }, motivo === x && { borderColor: c.brand }]} onPress={() => setMotivo(x)} accessibilityRole="radio" accessibilityState={{ selected: motivo === x }}>
            <Text style={s.optText}>{x}</Text>
          </Pressable>
        ))}
      <TextInput style={input} value={trecho} onChangeText={setTrecho} multiline maxLength={MAX_EXCERPT} accessibilityLabel="Trecho da resposta" keyboardAppearance={c.dark ? "dark" : "light"} />
      {url && <TextInput style={input} value={comentario} onChangeText={setComentario} multiline maxLength={1000} placeholder="Comentário (opcional)" placeholderTextColor={c.faint} accessibilityLabel="Comentário" keyboardAppearance={c.dark ? "dark" : "light"} />}
      {error && (
        <Text style={[s.note, s.noteErr, { marginHorizontal: 0 }]} accessibilityRole="alert">
          {error}
        </Text>
      )}
    </Sheet>
  );
}

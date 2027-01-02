import { useState } from "react";
import { Linking, Pressable, Text, View } from "react-native";
import type { Provider } from "@/ia/types";
import type { ChatStyles } from "../chat/styles";
import type { Palette } from "../phoneColors";
import { Btn, Sheet } from "./Sheet";

// Permissão antes do primeiro envio a cada empresa (regra 5.1.2 da App Store: dizer para quem vai e pedir). Curta:
// uma frase e os avisos da empresa; o resto fica em "Ver detalhes". O texto comum é daqui; o que muda de uma empresa para outra
// (país, treino, idade) vem do PC em `avisos`. Mudou o sentido do texto comum? Suba CONSENT_VERSION
// (src/ia/types.ts) e ConsentVersion (bethstudio-web/internal/iachat/types.go) juntos: todos respondem de novo.

export function ConsentSheet({ provider, busy, error, onAllow, onClose, s, c }: { provider: Provider; busy: boolean; error: string | null; onAllow: () => void; onClose: () => void; s: ChatStyles; c: Palette }) {
  const [more, setMore] = useState(false);
  const how = provider.tipo === "conta" ? "pela conta já logada no seu PC" : provider.tipo === "provedor" ? "com a chave guardada no Claude Studio do seu PC" : "com a sua chave de API";
  const notSent = provider.tipo ? "• O que mais pode ir: o que a IA ler na web ou nos servidores MCP do PC para responder. Seus terminais e outras conversas não vão sozinhos." : "• O que não vai: seus terminais, arquivos e outras conversas.";
  return (
    <Sheet
      title={`Enviar texto para ${provider.empresa}?`}
      onClose={onClose}
      s={s}
      c={c}
      foot={
        <>
          <Btn label="Agora não" onPress={onClose} s={s} c={c} />
          <Btn label="Permitir" main disabled={busy} onPress={onAllow} s={s} c={c} />
        </>
      }
    >
      <Text style={s.text}>{`Para responder, a sua mensagem e todo o histórico desta conversa vão para ${provider.empresa}, ${how}. Perguntamos só uma vez.`}</Text>
      {more && <Text style={s.text}>{`• O que vai: a sua mensagem e todo o histórico desta conversa, a cada envio.\n${notSent}\n• Caminho: deste celular para o seu PC, e do PC para a empresa, ${how}. Não passa pela MCU.`}</Text>}
      {!!provider.avisos?.length && (
        <View style={[s.review, { marginTop: 0, marginHorizontal: 0 }]}>
          <Text style={s.cardTitle}>{`Sobre ${provider.nome}`}</Text>
          {provider.avisos.map((a) => (
            <Text key={a} style={s.text}>{`• ${a}`}</Text>
          ))}
        </View>
      )}
      {!more && (
        <Pressable style={s.link} onPress={() => setMore(true)} accessibilityRole="button">
          <Text style={s.linkLabel}>Ver detalhes</Text>
        </Pressable>
      )}
      {more && <Text style={s.text}>{`A empresa pode guardar o texto pelo prazo dela, mesmo que você apague a conversa aqui. ${provider.uso ?? `O uso é cobrado na sua conta em ${provider.gasto_em}.`}`}</Text>}
      {more && <Text style={s.small}>Você pode retirar a permissão quando quiser, na escolha do modelo.</Text>}
      <Pressable style={s.link} onPress={() => void Linking.openURL(provider.politica).catch(() => undefined)} accessibilityRole="link">
        <Text style={s.linkLabel}>{provider.so_site ? `Site da empresa: ${provider.nome}` : `Política de privacidade: ${provider.nome}`}</Text>
      </Pressable>
      {error && (
        <Text style={[s.note, s.noteErr, { marginHorizontal: 0 }]} accessibilityRole="alert">
          {error}
        </Text>
      )}
    </Sheet>
  );
}

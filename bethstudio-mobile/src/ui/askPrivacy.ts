import { Alert } from "react-native";

const PRIVACY = "O áudio vai para o PC, que o transcreve com o provedor de voz configurado lá. Nada entra no terminal antes de você revisar e tocar em Enviar.";

const PRIVACY_IA = "O áudio vai para o PC, que o transcreve com o provedor de voz configurado lá. O texto entra no campo para você revisar; nada vai para o modelo antes de você tocar em Enviar.";

/** O aviso de antes da primeira gravação (o mesmo da página). */
export function askPrivacy(ia = false): Promise<boolean> {
  return new Promise((resolve) => {
    Alert.alert("Gravar voz", ia ? PRIVACY_IA : PRIVACY, [
      { text: "Agora não", style: "cancel", onPress: () => resolve(false) },
      { text: "Entendi, gravar", onPress: () => resolve(true) },
    ]);
  });
}

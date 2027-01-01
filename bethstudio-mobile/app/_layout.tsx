import { setAudioModeAsync } from "expo-audio";
import { DarkTheme, Stack, ThemeProvider } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { Platform } from "react-native";
import { SafeAreaProvider } from "react-native-safe-area-context";
import { C } from "@/ui/theme";
import { IDLE_MODE } from "@/voice/audioMode";

const theme = {
  ...DarkTheme,
  colors: { ...DarkTheme.colors, background: C.bgBody, card: C.bgPanel, text: C.text1, border: C.border, primary: C.accentText },
};

// Aberto direto por bethstudio://pair, a tela inicial fica por baixo para "Cancelar" voltar a ela.
export const unstable_settings = { initialRouteName: "index" };

// Abrir o app não pode parar a música ou o vídeo de outro app. O iOS começa em "soloAmbient", que não
// se mistura; e o expo-audio, quando outro app termina de interromper o áudio, religa a sessão com o modo
// que estiver valendo (AudioModule.swift, handleInterruptionEnded). Aqui só se escolhe o modo que se
// mistura, sem ligar o áudio; a gravação e o "Ouvir" escolhem o deles e voltam para este ao parar.
if (Platform.OS === "ios") void setAudioModeAsync(IDLE_MODE).catch(() => undefined);

export default function RootLayout() {
  return (
    <SafeAreaProvider>
      <ThemeProvider value={theme}>
        <StatusBar style="light" />
        <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: C.bgBody } }} />
      </ThemeProvider>
    </SafeAreaProvider>
  );
}

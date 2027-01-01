// Os modos de áudio do app fora da gravação.

import type { AudioMode } from "expo-audio";

/** Parado: mistura com a música e o vídeo de outros apps, sem ligar o áudio. */
export const IDLE_MODE: Partial<AudioMode> = { playsInSilentMode: false, interruptionMode: "mixWithOthers" };

/** "Ouvir": toca mesmo com o aparelho no silencioso e pausa o áudio dos outros apps. */
export const READING_MODE: Partial<AudioMode> = { playsInSilentMode: true, interruptionMode: "doNotMix" };

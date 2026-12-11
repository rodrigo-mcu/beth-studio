// Idioma das telas novas (demonstração e assinatura): português para quem usa
// o aparelho em português, inglês para o resto. O restante do app é pt-BR.
import { Platform, Settings } from "react-native";

export type Lang = "pt" | "en";

export function langFrom(locale: string | null | undefined): Lang {
  return /^pt\b/i.test(locale ?? "") ? "pt" : "en";
}

/** Primeiro idioma da lista do usuário no iOS (AppleLanguages), ou null. */
export function firstAppleLanguage(value: unknown): string | null {
  return Array.isArray(value) && typeof value[0] === "string" ? value[0] : null;
}

/**
 * Idioma do aparelho. No iOS vale a lista de idiomas do usuário: o Intl do
 * Hermes segue o idioma do pacote do app, que só declara inglês, e respondia
 * "en" num iPhone em português.
 */
export function deviceLang(): Lang {
  try {
    if (Platform.OS === "ios") {
      const first = firstAppleLanguage(Settings.get("AppleLanguages"));
      if (first) return langFrom(first);
    }
    return langFrom(Intl.DateTimeFormat().resolvedOptions().locale);
  } catch {
    return "pt";
  }
}

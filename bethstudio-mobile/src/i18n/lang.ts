// Idioma das telas novas (demonstração e assinatura): português para quem usa
// o aparelho em português, inglês para o resto. O restante do app é pt-BR.

export type Lang = "pt" | "en";

export function langFrom(locale: string | null | undefined): Lang {
  return /^pt\b/i.test(locale ?? "") ? "pt" : "en";
}

/** Idioma do aparelho (Intl do Hermes). */
export function deviceLang(): Lang {
  try {
    return langFrom(Intl.DateTimeFormat().resolvedOptions().locale);
  } catch {
    return "pt";
  }
}

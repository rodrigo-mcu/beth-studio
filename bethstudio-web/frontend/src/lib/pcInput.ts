// A caixa de entrada do Claude Code no PC na página do celular: a parte pura é comum com o app
// (shared/pcInput.ts); aqui fica a escolha de esconder a linha, guardada no celular.

export * from "../shared/pcInput.ts";

const PREF_KEY = "bethphone.pcInput";

/** Ligado por padrão; a pessoa pode esconder no menu Texto e tema. */
export function loadPcInputPref(store?: Pick<Storage, "getItem"> | null): boolean {
  try {
    return (store ?? localStorage).getItem(PREF_KEY) !== "off";
  } catch {
    return true;
  }
}

export function savePcInputPref(on: boolean, store?: Pick<Storage, "setItem"> | null): void {
  try {
    (store ?? localStorage).setItem(PREF_KEY, on ? "on" : "off");
  } catch {
    /* sem armazenamento */
  }
}

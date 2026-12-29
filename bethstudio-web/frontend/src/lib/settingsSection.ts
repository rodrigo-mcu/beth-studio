// As páginas da tela de Configurações. Testado em tests/settingsSection.test.ts.

export type SettingsSection =
  | "aparencia"
  | "atalhos"
  | "terminais"
  | "wsl"
  | "celular"
  | "ouvir"
  | "ditado"
  | "provedores"
  | "claude-studio"
  | "ponte"
  | "ponte-rede"
  | "retomar"
  | "chat"
  | "temp"
  | "antivirus"
  | "banco"
  | "uso"
  | "barra"
  | "copias"
  | "sobre";

/** "voz": a página única de antes de "Ouvir respostas" e "Ditado"; quem ainda a chama cai no Ditado. */
export type SettingsTarget = SettingsSection | "voz";

export const settingsPage = (id: SettingsTarget | undefined): SettingsSection => (id === "voz" ? "ditado" : (id ?? "aparencia"));

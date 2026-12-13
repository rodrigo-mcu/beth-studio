// Cores das telas nativas do celular: as MESMAS da página do celular
// (bethstudio-web/frontend/src/phone/phone.css para Escuro e Claro, e
// src/shared/phoneThemes.ts para os extras). Não é um tema novo: a lista
// nativa tem de ficar igual à da página.

import { findTheme, type PhoneColors } from "@/shared/phoneThemes";

/** :root do phone.css (Escuro, o padrão). */
export const DARK: PhoneColors = {
  bg: "#14203a",
  surface: "#1c2b4b",
  surface2: "#243659",
  line: "#2c3f66",
  ink: "#e8eef9",
  muted: "#93a3c2",
  faint: "#6c7c9c",
  brand: "#2f8cf0",
  brandInk: "#ffffff",
  brandPress: "#1f74d1",
  wait: "#f2b544",
  rec: "#ff5a5f",
  ok: "#4cc38a",
  termBg: "#0f1930",
  termInk: "#dbe4f5",
  focus: "#8cc2ff",
  dark: true,
};

/** [data-theme="light"] do phone.css. */
export const LIGHT: PhoneColors = {
  bg: "#eef2f9",
  surface: "#ffffff",
  surface2: "#e3e9f4",
  line: "#d3dbea",
  ink: "#13203a",
  muted: "#56657f",
  faint: "#8290a8",
  brand: "#1668cf",
  brandInk: "#ffffff",
  brandPress: "#0f56ad",
  wait: "#a86a00",
  rec: "#d93a40",
  ok: "#1f8a57",
  termBg: "#f8fafd",
  termInk: "#1a2640",
  focus: "#1668cf",
  dark: false,
};

export interface Palette extends PhoneColors {
  /** fundo do agente esperando (--wait-soft) */
  waitSoft: string;
  /** fundo do aviso ruim (--rec-soft) */
  recSoft: string;
}

function soft(hex: string, a: number): string {
  const n = parseInt(hex.slice(1), 16);
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${a})`;
}

/** Cores do tema escolhido; "auto" segue o sistema (claro/escuro), como a página. */
export function paletteFor(theme: string, scheme: string | null | undefined): Palette {
  const extra = findTheme(theme);
  const c = extra ? extra.colors : theme === "light" ? LIGHT : theme === "dark" ? DARK : scheme === "light" ? LIGHT : DARK;
  // os soft do phone.css: escuro 0.14/0.16; claro 0.2 sobre o amarelo base e 0.12
  const waitSoft = extra ? soft(c.wait, c.dark ? 0.14 : 0.2) : c.dark ? "rgba(242, 181, 68, 0.14)" : "rgba(242, 181, 68, 0.2)";
  const recSoft = extra ? soft(c.rec, c.dark ? 0.16 : 0.12) : soft(c.rec, c.dark ? 0.16 : 0.12);
  return { ...c, waitSoft, recSoft };
}

export const THEME_OPTIONS: { id: string; label: string }[] = [
  { id: "auto", label: "Automático" },
  { id: "light", label: "Claro" },
  { id: "dark", label: "Escuro" },
];

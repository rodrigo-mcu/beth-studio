// Partes puras do modo demonstração (testadas em __tests__/demo.test.ts).
import type { Lang } from "@/i18n/lang";
import { appBootScript } from "@/web/inject";

export type DemoShot = "list" | "terminal" | "chat" | "voice";

/** Base da página embutida: localhost faz a página entrar no modo "local" (sem Sair, sem aviso de PC desligado). */
export const BASE_URL = "http://localhost/";

export function demoBootScript(lang: Lang, shot: DemoShot | null): string {
  return `${appBootScript()}
window.__bethDemoLang = ${JSON.stringify(lang)};
window.__bethDemoShot = ${JSON.stringify(shot === "terminal" || shot === "chat" ? shot : shot === "voice" ? "chat" : "")};
true;`;
}

/** A demonstração só navega dentro dela mesma; links https abrem fora. */
export function demoNavigation(url: string): "stay" | "external" | "block" {
  if (url === "about:blank" || url.startsWith(BASE_URL)) return "stay";
  if (/^https:\/\//i.test(url)) return "external";
  return "block";
}


import { router, useLocalSearchParams } from "expo-router";
import { deviceLang, type Lang } from "@/i18n/lang";
import type { DemoShot } from "@/demo/page";
import { DemoShell } from "@/ui/DemoShell";

// Modo demonstração (sempre grátis, sem rede). Aberto por "Ver demonstração"
// ou por bethstudio://demo (?lang=pt|en e ?shot=list|terminal|chat|voice, usados
// para gerar as capturas de tela da loja).

function one(v: string | string[] | undefined): string {
  return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}

function home() {
  if (router.canDismiss()) router.dismissTo("/");
  else router.replace("/");
}

export default function Demo() {
  const params = useLocalSearchParams<{ lang?: string; shot?: string }>();
  const l = one(params.lang);
  const lang: Lang = l === "pt" || l === "en" ? l : deviceLang();
  const sh = one(params.shot);
  const shot: DemoShot | null = sh === "list" || sh === "terminal" || sh === "chat" || sh === "voice" ? sh : null;
  return <DemoShell lang={lang} shot={shot} onExit={home} onConnect={home} />;
}

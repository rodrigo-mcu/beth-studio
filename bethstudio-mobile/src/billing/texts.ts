// Textos da tela de assinatura (paywall) e da demonstração, em pt-BR e inglês.
// O preço vem sempre da loja (displayPrice, já na moeda da pessoa).

import type { Lang } from "@/i18n/lang";

export const TERMS_URL = "https://www.apple.com/legal/internet-services/itunes/dev/stdeula/";
export const PRIVACY_URL: Record<Lang, string> = {
  pt: "https://bethstudio.dev/pt/privacidade.html",
  en: "https://bethstudio.dev/privacy.html",
};

/** Dias do teste grátis pela oferta da loja (unidade e quantidade). null = sem teste. */
export function trialDays(unit: string | null | undefined, value: number, periods = 1): number | null {
  const n = Math.max(1, Math.floor(value || 0)) * Math.max(1, Math.floor(periods || 1));
  switch ((unit ?? "").toLowerCase()) {
    case "day":
      return n;
    case "week":
      return n * 7;
    case "month":
      return n * 30;
    default:
      return null;
  }
}

/**
 * Dias do teste grátis do produto, pela oferta introdutória (período e quantidade).
 * Sem a oferta detalhada, null: a tela não promete um número de dias que não leu.
 */
export function freeTrialDays(p: Record<string, unknown>): number | null {
  const offers = Array.isArray(p.subscriptionOffers) ? (p.subscriptionOffers as Record<string, unknown>[]) : [];
  const o = offers.find((x) => x.paymentMode === "free-trial");
  const period = o?.period as { unit?: string; value?: number } | undefined;
  if (!o || !period) return null;
  return trialDays(period.unit, Number(period.value) || 1, Number(o.periodCount) || 1);
}

export interface PaywallText {
  title: string;
  subtitle: string;
  bullets: string[];
  /** "US$ 9,99 a cada 6 meses" (exemplo: o valor vem da loja) */
  price: (displayPrice: string) => string;
  /** "14 dias grátis, depois US$ 9,99 a cada 6 meses" */
  trial: (days: number, displayPrice: string) => string;
  renew: string;
  cancel: string;
  subscribe: string;
  subscribeTrial: (days: number) => string;
  restore: string;
  manage: string;
  demo: string;
  back: string;
  terms: string;
  privacy: string;
  loading: string;
  unavailable: string;
  restored: string;
  nothing: string;
  expired: string;
  activeUntil: (date: string) => string;
  trialUntil: (date: string) => string;
}

export const PAYWALL: Record<Lang, PaywallText> = {
  pt: {
    title: "Beth Studio Pro",
    subtitle: "Conecte este celular ao Beth Studio do seu PC.",
    bullets: [
      "Seus terminais e agentes (Claude, Codex, WSL, PowerShell) no celular",
      "Conversa em balões, sugestões e respostas com um toque",
      "Ditado por voz com fila: nada se perde se a rede cair",
      "O Beth Studio para Windows continua gratuito",
    ],
    price: (p) => `${p} a cada 6 meses`,
    trial: (d, p) => `${d} dias grátis, depois ${p} a cada 6 meses`,
    renew:
      "Assinatura semestral com renovação automática. A cobrança é feita na sua conta Apple ao confirmar (ou no fim do teste grátis) e se repete a cada 6 meses, a menos que seja cancelada até 24 horas antes do fim do período.",
    cancel: "Para cancelar: Ajustes do iPhone → seu nome → Assinaturas → Beth Studio.",
    subscribe: "Assinar",
    subscribeTrial: (d) => `Começar ${d} dias grátis`,
    restore: "Restaurar compras",
    manage: "Gerenciar assinatura",
    demo: "Ver demonstração",
    back: "Voltar",
    terms: "Termos de Uso (EULA)",
    privacy: "Política de Privacidade",
    loading: "Consultando a App Store…",
    unavailable: "Não deu para falar com a App Store agora. Confira a internet e tente de novo.",
    restored: "Assinatura restaurada.",
    nothing: "Nenhuma assinatura encontrada nesta conta Apple.",
    expired: "A assinatura desta conta Apple venceu.",
    activeUntil: (d) => `Assinatura ativa até ${d}.`,
    trialUntil: (d) => `Teste grátis até ${d}.`,
  },
  en: {
    title: "Beth Studio Pro",
    subtitle: "Connect this phone to Beth Studio on your PC.",
    bullets: [
      "Your terminals and agents (Claude, Codex, WSL, PowerShell) on your phone",
      "Chat bubbles, suggestions and one-tap replies",
      "Voice dictation with a queue: nothing is lost if the network drops",
      "Beth Studio for Windows stays free",
    ],
    price: (p) => `${p} every 6 months`,
    trial: (d, p) => `${d} days free, then ${p} every 6 months`,
    renew:
      "Auto-renewable 6-month subscription. Payment is charged to your Apple Account at confirmation (or when the free trial ends) and renews every 6 months unless cancelled at least 24 hours before the end of the period.",
    cancel: "To cancel: iPhone Settings → your name → Subscriptions → Beth Studio.",
    subscribe: "Subscribe",
    subscribeTrial: (d) => `Start ${d}-day free trial`,
    restore: "Restore purchases",
    manage: "Manage subscription",
    demo: "See demo",
    back: "Back",
    terms: "Terms of Use (EULA)",
    privacy: "Privacy Policy",
    loading: "Checking the App Store…",
    unavailable: "Couldn't reach the App Store right now. Check your connection and try again.",
    restored: "Subscription restored.",
    nothing: "No subscription found for this Apple Account.",
    expired: "This Apple Account's subscription has expired.",
    activeUntil: (d) => `Subscription active until ${d}.`,
    trialUntil: (d) => `Free trial until ${d}.`,
  },
};

/** Versão de teste (TestFlight/Xcode): aviso discreto e o caminho para a tela de assinatura. */
export const TEST_BUILD: Record<Lang, { notice: string; subscription: string }> = {
  pt: { notice: "Versão de teste: acesso liberado", subscription: "Assinatura Beth Studio Pro" },
  en: { notice: "Test version: full access unlocked", subscription: "Beth Studio Pro subscription" },
};

export interface DemoText {
  banner: string;
  exit: string;
  connect: string;
  recorded: (seconds: number) => string;
  menuTakes: string;
  privacy: string;
  privacyOk: string;
  privacyNo: string;
  micBlocked: string;
}

export const DEMO: Record<Lang, DemoText> = {
  pt: {
    banner: "Demonstração — conecte ao seu PC para usar de verdade",
    exit: "Sair",
    connect: "Conectar ao meu PC",
    recorded: (s) =>
      `Áudio de ${s} s gravado. Conectado ao seu PC, ele entraria na fila de envio e seria transcrito lá. Na demonstração nada sai do aparelho: o texto de exemplo foi para o campo.`,
    menuTakes: "Na versão conectada, aqui ficam os áudios e textos que esperam o PC. Na demonstração a lista fica vazia.",
    privacy: "Na demonstração o áudio fica só no aparelho e é apagado logo depois. Conectado, ele vai para o seu PC, que o transcreve.",
    privacyOk: "Entendi, gravar",
    privacyNo: "Agora não",
    micBlocked: "O microfone está bloqueado para o Beth Studio. Libere em Ajustes → Beth Studio → Microfone.",
  },
  en: {
    banner: "Demo — connect to your PC to use it for real",
    exit: "Exit",
    connect: "Connect to my PC",
    recorded: (s) =>
      `${s}-second recording captured. Connected to your PC, it would join the send queue and be transcribed there. In the demo nothing leaves the phone: sample text was put in the field.`,
    menuTakes: "When connected, recordings and texts waiting for the PC are listed here. In the demo the list is empty.",
    privacy: "In the demo the audio stays on the phone and is deleted right away. When connected, it goes to your PC, which transcribes it.",
    privacyOk: "Got it, record",
    privacyNo: "Not now",
    micBlocked: "Microphone access is blocked for Beth Studio. Allow it in Settings → Beth Studio → Microphone.",
  },
};

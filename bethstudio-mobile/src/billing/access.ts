// Quem pode conectar o app ao PC (assinatura Beth Studio Pro, semestral, com 14
// dias grátis). Só lógica pura: billing/store.ts lê a loja (StoreKit 2, pelo
// expo-iap) e passa para cá o que achou. Testado em __tests__/access.test.ts.
//
// Regras (decisão do Rodrigo, 2026-12-11):
//  - a demonstração é sempre livre, com ou sem assinatura;
//  - conectar ao PC exige assinatura ativa, inclusive no período grátis;
//  - sem servidor próprio: vale o que a loja devolve no aparelho (transações
//    verificadas pelo StoreKit 2). Sem rede, vale a última leitura até o fim do
//    período pago que ela mostrava;
//  - só no iOS. No Android (APK interno, sem loja) a conexão segue livre.
//  - compilação própria (2027-01-01): livre, com a opção SELF_BUILD abaixo;
//  - versão de teste (decisão do Rodrigo, 2026-12-13): quem instalou pelo
//    TestFlight (ou roda pelo Xcode) usa tudo sem pagar. A prova é o ambiente
//    da AppTransaction do StoreKit 2, assinada pela Apple e conferida no
//    aparelho (só a verificada conta); nada que o app ou a página possam
//    escrever. A tela de assinatura continua acessível pelo menu, para o
//    revisor da Apple (que também roda em sandbox) ver e testar a compra.

/**
 * Quem compila o próprio app não paga: EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD=1 na
 * compilação tira a assinatura e o contato com a loja (README.md). O Expo troca
 * isto pelo valor ao gerar o pacote. Sem a variável, vale a regra da loja.
 */
export const SELF_BUILD = process.env.EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD === "1";

export const PRO_PRODUCT_ID = "br.com.mcu.bethstudio.pro.anual";
export const PRO_GROUP_NAME = "Beth Studio";

export type AccessState = "active" | "trial" | "expired" | "none" | "unknown";

/** O que a loja diz de uma assinatura (forma mínima do ActiveSubscription/Purchase do expo-iap). */
export interface StoreSub {
  productId: string;
  isActive?: boolean;
  /** ms desde 1970; null/undefined = sem data (a loja não informou) */
  expirationDateIOS?: number | null;
  /** oferta da transação: free-trial = dentro dos 14 dias grátis */
  offerPaymentMode?: string | null;
  willAutoRenew?: boolean | null;
}

export interface Access {
  state: AccessState;
  /** fim do período atual (ms) quando conhecido */
  expiresAt: number | null;
  willRenew: boolean | null;
}

export const NO_ACCESS: Access = { state: "none", expiresAt: null, willRenew: null };
export const UNKNOWN_ACCESS: Access = { state: "unknown", expiresAt: null, willRenew: null };

/** Junta o que a loja devolveu. `everSubscribed`: houve compra antes (para dizer "venceu" em vez de "nunca assinou"). */
export function accessFrom(subs: StoreSub[], now: number, everSubscribed = false): Access {
  let best: Access | null = null;
  for (const s of subs) {
    if (s.productId !== PRO_PRODUCT_ID) continue;
    const exp = typeof s.expirationDateIOS === "number" && s.expirationDateIOS > 0 ? s.expirationDateIOS : null;
    const live = exp != null ? exp > now : s.isActive === true;
    if (!live) continue;
    const trial = isFreeTrial(s.offerPaymentMode);
    const a: Access = { state: trial ? "trial" : "active", expiresAt: exp, willRenew: s.willAutoRenew ?? null };
    if (!best || (a.expiresAt ?? Infinity) > (best.expiresAt ?? Infinity)) best = a;
  }
  if (best) return best;
  return { state: everSubscribed ? "expired" : "none", expiresAt: null, willRenew: null };
}

/** "FREE_TRIAL", "free-trial", "FreeTrial"...: a loja e a lib não escrevem igual. */
export function isFreeTrial(mode: string | null | undefined): boolean {
  return (mode ?? "").toLowerCase().replace(/[^a-z]/g, "") === "freetrial";
}

export function canConnect(a: Access): boolean {
  return a.state === "active" || a.state === "trial";
}

/**
 * Ambiente da AppTransaction verificada (StoreKit 2: "Production", "Sandbox",
 * "Xcode"). Sandbox = TestFlight (e revisão da Apple); Xcode = build local.
 * Sem transação verificada (null) não é versão de teste.
 */
export function isTestEnvironment(environment: string | null | undefined): boolean {
  const e = (environment ?? "").trim().toLowerCase();
  return e === "sandbox" || e === "xcode";
}

/** Pode conectar ao PC: fora do iOS, na versão de teste ou com assinatura (ou teste grátis). */
export function connectAllowed(required: boolean, testBuild: boolean, a: Access): boolean {
  return !required || testBuild || canConnect(a);
}

/** A demonstração não depende de nada. */
export function canOpenDemo(): boolean {
  return true;
}

/**
 * A loja não respondeu (sem rede, StoreKit fora): usa a última leitura guardada
 * se o período dela ainda não acabou. Leitura sem data não vale offline.
 */
export function accessOffline(cached: Access | null, now: number): Access {
  if (!cached) return UNKNOWN_ACCESS;
  if (canConnect(cached) && cached.expiresAt != null && cached.expiresAt > now) return cached;
  if (canConnect(cached)) return UNKNOWN_ACCESS;
  return cached;
}

/** Onde a assinatura vale: no iOS, menos no app que a própria pessoa compilou. */
export function billingApplies(os: string, selfBuild = SELF_BUILD): boolean {
  return os === "ios" && !selfBuild;
}

export type RestoreOutcome = "restored" | "nothing" | "expired";

/** Resultado de "Restaurar compras" para a mensagem da tela. */
export function restoreOutcome(after: Access): RestoreOutcome {
  if (canConnect(after)) return "restored";
  return after.state === "expired" ? "expired" : "nothing";
}

/** Serializa para o AsyncStorage (só estado e datas; nada de recibo ou id de transação). */
export function encodeAccess(a: Access): string {
  return JSON.stringify({ s: a.state, e: a.expiresAt, r: a.willRenew });
}

export function decodeAccess(raw: string | null | undefined): Access | null {
  if (!raw) return null;
  try {
    const v = JSON.parse(raw) as { s?: unknown; e?: unknown; r?: unknown };
    const states: AccessState[] = ["active", "trial", "expired", "none", "unknown"];
    if (typeof v.s !== "string" || !states.includes(v.s as AccessState)) return null;
    return {
      state: v.s as AccessState,
      expiresAt: typeof v.e === "number" && Number.isFinite(v.e) ? v.e : null,
      willRenew: typeof v.r === "boolean" ? v.r : null,
    };
  } catch {
    return null;
  }
}

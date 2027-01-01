import {
  accessFrom,
  accessOffline,
  billingApplies,
  canConnect,
  canOpenDemo,
  connectAllowed,
  decodeAccess,
  encodeAccess,
  isFreeTrial,
  isTestEnvironment,
  NO_ACCESS,
  PRO_PRODUCT_ID,
  restoreOutcome,
  SELF_BUILD,
  type Access,
} from "../access";
import { freeTrialDays, PAYWALL, TEST_BUILD, trialDays } from "../texts";
import { firstAppleLanguage, langFrom } from "@/i18n/lang";

const NOW = Date.UTC(2026, 11, 11);
const DAY = 86_400_000;
const sub = (over: Partial<Parameters<typeof accessFrom>[0][number]> = {}) => ({ productId: PRO_PRODUCT_ID, isActive: true, expirationDateIOS: NOW + 300 * DAY, ...over });

describe("acesso: demonstração", () => {
  it("a demonstração é sempre livre, com ou sem assinatura", () => {
    expect(canOpenDemo()).toBe(true);
    expect(canConnect(NO_ACCESS)).toBe(false);
  });
});

describe("acesso: assinatura ativa e teste grátis", () => {
  it("sem compra nenhuma: none, não conecta", () => {
    const a = accessFrom([], NOW);
    expect(a.state).toBe("none");
    expect(canConnect(a)).toBe(false);
  });

  it("assinatura semestral ativa: conecta até a data de fim", () => {
    const a = accessFrom([sub({ willAutoRenew: true })], NOW);
    expect(a).toEqual({ state: "active", expiresAt: NOW + 300 * DAY, willRenew: true });
    expect(canConnect(a)).toBe(true);
  });

  it("dentro dos 14 dias grátis: trial, também conecta", () => {
    for (const mode of ["free-trial", "FREE_TRIAL", "FreeTrial"]) {
      const a = accessFrom([sub({ expirationDateIOS: NOW + 14 * DAY, offerPaymentMode: mode })], NOW);
      expect(a.state).toBe("trial");
      expect(canConnect(a)).toBe(true);
    }
    expect(isFreeTrial("pay-as-you-go")).toBe(false);
  });

  it("outro produto não libera", () => {
    expect(accessFrom([sub({ productId: "outro.produto" })], NOW).state).toBe("none");
  });

  it("vale a assinatura que termina por último", () => {
    const a = accessFrom([sub({ expirationDateIOS: NOW + DAY, offerPaymentMode: "free-trial" }), sub({ expirationDateIOS: NOW + 100 * DAY })], NOW);
    expect(a.state).toBe("active");
    expect(a.expiresAt).toBe(NOW + 100 * DAY);
  });
});

describe("acesso: vencida", () => {
  it("data de fim no passado: não conecta; quem já assinou vê 'expired'", () => {
    const old = sub({ expirationDateIOS: NOW - DAY });
    expect(accessFrom([old], NOW).state).toBe("none");
    expect(accessFrom([old], NOW, true).state).toBe("expired");
    expect(canConnect(accessFrom([old], NOW, true))).toBe(false);
  });

  it("sem rede: a última leitura vale até o fim do período, não depois", () => {
    const cached: Access = { state: "active", expiresAt: NOW + DAY, willRenew: true };
    expect(accessOffline(cached, NOW)).toEqual(cached);
    expect(accessOffline(cached, NOW + 2 * DAY).state).toBe("unknown");
    expect(canConnect(accessOffline(cached, NOW + 2 * DAY))).toBe(false);
    expect(accessOffline({ state: "active", expiresAt: null, willRenew: null }, NOW).state).toBe("unknown");
    expect(accessOffline(null, NOW).state).toBe("unknown");
  });
});

describe("acesso: restaurar compras", () => {
  it("restaurou, nada achado ou vencida", () => {
    expect(restoreOutcome(accessFrom([sub()], NOW))).toBe("restored");
    expect(restoreOutcome(accessFrom([sub({ offerPaymentMode: "free-trial" })], NOW))).toBe("restored");
    expect(restoreOutcome(accessFrom([], NOW))).toBe("nothing");
    expect(restoreOutcome(accessFrom([], NOW, true))).toBe("expired");
  });
});

describe("acesso: plataforma e armazenamento", () => {
  it("só o iOS cobra; o Android (APK interno) conecta livre", () => {
    expect(billingApplies("ios")).toBe(true);
    expect(billingApplies("android")).toBe(false);
  });

  it("compilação própria: só com a opção ligada, e a loja fica como está", () => {
    expect(SELF_BUILD).toBe(false);
    expect(billingApplies("ios", true)).toBe(false);
    expect(connectAllowed(billingApplies("ios", true), false, NO_ACCESS)).toBe(true);
    expect(connectAllowed(billingApplies("ios", false), false, NO_ACCESS)).toBe(false);
  });

  it("guarda só estado e datas, e recusa lixo", () => {
    const a: Access = { state: "trial", expiresAt: NOW, willRenew: false };
    expect(decodeAccess(encodeAccess(a))).toEqual(a);
    expect(encodeAccess(a)).not.toMatch(/transaction|receipt|token/i);
    expect(decodeAccess("{")).toBeNull();
    expect(decodeAccess(JSON.stringify({ s: "vip" }))).toBeNull();
    expect(decodeAccess(null)).toBeNull();
  });
});

describe("paywall: textos e teste grátis", () => {
  it("dias do teste pela oferta da loja", () => {
    expect(trialDays("week", 2)).toBe(14);
    expect(trialDays("day", 14)).toBe(14);
    expect(trialDays("year", 1)).toBeNull();
    expect(freeTrialDays({ subscriptionOffers: [{ paymentMode: "free-trial", period: { unit: "week", value: 2 }, periodCount: 1 }] })).toBe(14);
    expect(freeTrialDays({ subscriptionOffers: [] , introductoryPricePaymentModeIOS: "free-trial" })).toBeNull();
  });

  it("preço vem da loja, em pt e en, com renovação e cancelamento", () => {
    expect(PAYWALL.pt.price("US$ 9,99")).toBe("US$ 9,99 a cada 6 meses");
    expect(PAYWALL.en.trial(14, "$9.99")).toBe("14 days free, then $9.99 every 6 months");
    expect(PAYWALL.pt.renew).toMatch(/renovação automática/);
    expect(PAYWALL.en.cancel).toMatch(/Subscriptions/);
    expect(langFrom("pt-BR")).toBe("pt");
    expect(langFrom("en-US")).toBe("en");
    expect(langFrom(undefined)).toBe("en");
    expect(firstAppleLanguage(["pt-BR", "en-US"])).toBe("pt-BR");
    expect(firstAppleLanguage(undefined)).toBeNull();
    expect(firstAppleLanguage([42])).toBeNull();
  });
});

describe("versão de teste (TestFlight/Xcode)", () => {
  it("só Sandbox e Xcode da AppTransaction verificada liberam", () => {
    expect(isTestEnvironment("Sandbox")).toBe(true);
    expect(isTestEnvironment("Xcode")).toBe(true);
    expect(isTestEnvironment(" sandbox ")).toBe(true);
    expect(isTestEnvironment("Production")).toBe(false);
    expect(isTestEnvironment("")).toBe(false);
    expect(isTestEnvironment(null)).toBe(false);
    expect(isTestEnvironment(undefined)).toBe(false);
  });

  it("conectar: fora do iOS, versão de teste ou assinatura", () => {
    expect(connectAllowed(false, false, NO_ACCESS)).toBe(true);
    expect(connectAllowed(true, true, NO_ACCESS)).toBe(true);
    expect(connectAllowed(true, false, NO_ACCESS)).toBe(false);
    expect(connectAllowed(true, false, { state: "expired", expiresAt: null, willRenew: null })).toBe(false);
    expect(connectAllowed(true, false, { state: "trial", expiresAt: NOW + DAY, willRenew: true })).toBe(true);
    expect(connectAllowed(true, false, { state: "active", expiresAt: NOW + DAY, willRenew: true })).toBe(true);
  });

  it("aviso em pt e en", () => {
    expect(TEST_BUILD.pt.notice).toBe("Versão de teste: acesso liberado");
    expect(TEST_BUILD.en.notice).toBe("Test version: full access unlocked");
  });
});

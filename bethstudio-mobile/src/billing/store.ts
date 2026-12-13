import AsyncStorage from "@react-native-async-storage/async-storage";
import {
  deepLinkToSubscriptions,
  fetchProducts,
  finishTransaction,
  getAppTransactionIOS,
  getAvailablePurchases,
  initConnection,
  isEligibleForIntroOfferIOS,
  isUserCancelledError,
  purchaseErrorListener,
  purchaseUpdatedListener,
  requestPurchase,
  restorePurchases,
  verifyPurchase,
  type Purchase,
} from "expo-iap";
import { Platform } from "react-native";
import {
  accessFrom,
  accessOffline,
  billingApplies,
  canConnect,
  connectAllowed,
  decodeAccess,
  encodeAccess,
  isTestEnvironment,
  PRO_PRODUCT_ID,
  restoreOutcome,
  UNKNOWN_ACCESS,
  type Access,
  type RestoreOutcome,
  type StoreSub,
} from "./access";
import { freeTrialDays } from "./texts";

// A assinatura Beth Studio Pro na App Store, pelo expo-iap (StoreKit 2 no
// iOS). Sem servidor próprio: o acesso vem das transações que a loja devolve
// no aparelho, conferidas com verifyPurchase (verificação local do StoreKit 2).
// Fica guardado só o estado e a data de fim (AsyncStorage), para abrir sem
// rede; nenhum recibo, token ou id de transação é gravado ou mandado a lugar
// nenhum. A regra de quem pode conectar está em access.ts.

const CACHE_KEY = "bethstudio_access";

export interface ProductInfo {
  displayPrice: string;
  /** dias do teste grátis da oferta (null = sem teste) */
  trialDays: number | null;
  /** a conta Apple ainda pode usar o teste grátis */
  trialEligible: boolean;
}

export interface BillingSnapshot {
  /** a assinatura vale nesta plataforma (iOS) */
  required: boolean;
  checked: boolean;
  access: Access;
  product: ProductInfo | null;
  busy: "buy" | "restore" | null;
  error: string | null;
  /** última restauração (para a mensagem) */
  restored: RestoreOutcome | null;
  /** TestFlight ou Xcode, pela AppTransaction verificada da Apple: acesso liberado sem assinatura */
  testBuild: boolean;
}

type Listener = () => void;

function toSub(p: Purchase): StoreSub {
  const ios = p as Purchase & { expirationDateIOS?: number | null; offerIOS?: { paymentMode?: string } | null };
  return {
    productId: p.productId,
    isActive: true,
    expirationDateIOS: ios.expirationDateIOS ?? null,
    offerPaymentMode: ios.offerIOS?.paymentMode ?? null,
    willAutoRenew: p.isAutoRenewing ?? null,
  };
}

export class BillingService {
  private snap: BillingSnapshot = {
    required: billingApplies(Platform.OS),
    checked: !billingApplies(Platform.OS),
    access: UNKNOWN_ACCESS,
    product: null,
    busy: null,
    error: null,
    restored: null,
    testBuild: false,
  };
  private listeners = new Set<Listener>();
  private started: Promise<void> | null = null;
  private subs: { remove(): void }[] = [];

  subscribe = (fn: Listener) => {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  };
  getSnapshot = () => this.snap;
  private set(p: Partial<BillingSnapshot>) {
    this.snap = { ...this.snap, ...p };
    this.listeners.forEach((fn) => fn());
  }

  /** Pode conectar ao PC agora? (fora do iOS e na versão de teste, sempre) */
  allowed(): boolean {
    return connectAllowed(this.snap.required, this.snap.testBuild, this.snap.access);
  }

  /** Liga a loja uma vez (idempotente) e lê produto e assinatura. */
  start(): Promise<void> {
    if (!this.snap.required) return Promise.resolve();
    if (!this.started) {
      this.started = (async () => {
        const cached = decodeAccess(await AsyncStorage.getItem(CACHE_KEY).catch(() => null));
        if (cached) this.set({ access: accessOffline(cached, Date.now()) });
        try {
          await initConnection();
        } catch {
          this.set({ checked: true });
          return;
        }
        this.subs.push(
          purchaseUpdatedListener((p) => {
            if (p.productId !== PRO_PRODUCT_ID) return;
            void finishTransaction({ purchase: p, isConsumable: false })
              .catch(() => undefined)
              .then(() => this.refresh())
              .finally(() => this.set({ busy: null }));
          }),
          purchaseErrorListener((e) => {
            this.set({ busy: null, error: isUserCancelledError(e) ? null : e.message || "Erro na compra." });
          }),
        );
        // o ambiente vem antes de "checked": uma versão de teste não pisca a tela de assinatura
        await this.loadEnvironment();
        await Promise.all([this.loadProduct(), this.refresh()]);
      })();
    }
    return this.started;
  }

  /**
   * Versão de teste? Pela AppTransaction do StoreKit 2: o expo-iap (OpenIAP
   * 4.4.1) só a devolve se a assinatura JWS da Apple for verificada no
   * aparelho; não verificada vira null e conta como loja (paga).
   */
  private async loadEnvironment() {
    try {
      const t = await getAppTransactionIOS();
      this.set({ testBuild: isTestEnvironment(t?.environment) });
    } catch {
      /* sem a transação (iOS < 16, sem rede na primeira vez): segue a regra da assinatura */
    }
  }

  private async loadProduct() {
    try {
      const list = (await fetchProducts({ skus: [PRO_PRODUCT_ID], type: "subs" })) ?? [];
      const p = (list as unknown as Record<string, unknown>[]).find((x) => x.id === PRO_PRODUCT_ID);
      if (!p) return;
      const days = freeTrialDays(p);
      let eligible = days != null;
      const group = typeof p.subscriptionGroupIdIOS === "string" ? p.subscriptionGroupIdIOS : "";
      if (days != null && group) eligible = await isEligibleForIntroOfferIOS(group).catch(() => true);
      this.set({ product: { displayPrice: String(p.displayPrice ?? ""), trialDays: days, trialEligible: eligible } });
    } catch {
      /* sem loja agora: a tela mostra "não deu para falar com a App Store" */
    }
  }

  /** Relê as assinaturas ativas da conta Apple deste aparelho. */
  async refresh(): Promise<Access> {
    if (!this.snap.required) return this.snap.access;
    const prev = this.snap.access;
    let next: Access;
    try {
      const purchases = await getAvailablePurchases({ onlyIncludeActiveItemsIOS: true });
      const ever = prev.state === "active" || prev.state === "trial" || prev.state === "expired";
      next = accessFrom((purchases ?? []).map(toSub), Date.now(), ever);
      if (canConnect(next)) {
        // Verificação local do StoreKit 2 (assinatura JWS da Apple). Só um "não" explícito derruba.
        const v = (await verifyPurchase({ apple: { sku: PRO_PRODUCT_ID } }).catch(() => null)) as { isValid?: boolean } | null;
        if (v && v.isValid === false) next = { state: ever ? "expired" : "none", expiresAt: null, willRenew: null };
      }
      await AsyncStorage.setItem(CACHE_KEY, encodeAccess(next)).catch(() => undefined);
    } catch {
      next = accessOffline(prev, Date.now());
    }
    this.set({ access: next, checked: true });
    return next;
  }

  async buy(): Promise<void> {
    if (!this.snap.required || this.snap.busy) return;
    this.set({ busy: "buy", error: null, restored: null });
    try {
      await this.start();
      await requestPurchase({ request: { apple: { sku: PRO_PRODUCT_ID } }, type: "subs" });
      // o resultado chega por purchaseUpdatedListener / purchaseErrorListener
    } catch (e) {
      this.set({ busy: null, error: isUserCancelledError(e as never) ? null : e instanceof Error ? e.message : String(e) });
    }
  }

  async restore(): Promise<RestoreOutcome> {
    this.set({ busy: "restore", error: null, restored: null });
    try {
      await this.start();
      await restorePurchases().catch(() => undefined);
      const a = await this.refresh();
      const r = restoreOutcome(a);
      this.set({ restored: r });
      return r;
    } finally {
      this.set({ busy: null });
    }
  }

  async manage(): Promise<void> {
    await deepLinkToSubscriptions().catch(() => undefined);
  }

  clearMessage() {
    this.set({ error: null, restored: null });
  }
}

export const billing = new BillingService();

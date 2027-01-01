import { BillingService } from "../store";

// O serviço inteiro com e sem a opção de compilação própria. A loja é falsa: se
// o app falar com ela, initConnection conta.
const mockInit = jest.fn(async () => true);
let mockSelfBuild = false;
jest.mock("expo-iap", () => ({
  initConnection: () => mockInit(),
  purchaseUpdatedListener: () => ({ remove() {} }),
  purchaseErrorListener: () => ({ remove() {} }),
  getAppTransactionIOS: async () => ({ environment: "Production" }),
  fetchProducts: async () => [],
  getAvailablePurchases: async () => [],
}));
jest.mock("@react-native-async-storage/async-storage", () => ({ getItem: async () => null, setItem: async () => undefined }));
jest.mock("../access", () => {
  const real = jest.requireActual<typeof import("../access")>("../access");
  return { ...real, billingApplies: (os: string) => real.billingApplies(os, mockSelfBuild) };
});

beforeEach(() => mockInit.mockClear());

it("com a opção, conecta livre e nunca fala com a loja", async () => {
  mockSelfBuild = true;
  const b = new BillingService();
  await b.start();
  expect(b.allowed()).toBe(true);
  expect(b.getSnapshot()).toMatchObject({ required: false, checked: true });
  expect(mockInit).not.toHaveBeenCalled();
});

it("sem a opção, a versão da loja segue pedindo a assinatura", async () => {
  mockSelfBuild = false;
  const b = new BillingService();
  await b.start();
  expect(b.getSnapshot().required).toBe(true);
  expect(b.allowed()).toBe(false);
  expect(mockInit).toHaveBeenCalledTimes(1);
});

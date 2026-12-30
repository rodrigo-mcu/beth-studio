// O grupo "Claude Studio" do card "Contas de IA": junta o que /api/claude-studio e o Router já
// devolvem. Só dados e textos; testado em tests/aiAccounts.test.ts.
import { restShort, restText, type RouterView } from "./claudeRouter.ts";
import { balanceText, defaultSide, keyStatus, providerOrder, type CstProvider, type CstView, type KeyTone } from "./claudeStudio.ts";

/** O saldo é lido depois do cadastro: lendo, lido ou a leitura falhou. */
export type BalanceState = "reading" | "done" | "failed";

export interface StudioCard {
  p: CstProvider;
  key: { tone: KeyTone; text: string };
  /** os lados (Windows, distro) que usam este provedor direto, sem o Router */
  usedIn: string[];
  /** Router: os modelos que ele atende na próxima conversa */
  serving: string[];
  /** Router: por que ele está descansando e até quando */
  resting: string[];
  /** o mesmo motivo em duas palavras, como na fila de provedores: "sem crédito" */
  stopped: string;
}

/** Os cartões do grupo: quem está em uso ou atendendo vem primeiro. Sem provedor, lista vazia. */
export function studioCards(view: CstView | null, router: RouterView | null, now: number): StudioCard[] {
  if (!view || !Array.isArray(view.providers)) return [];
  const sides = view.sides ?? [];
  const main = defaultSide(sides);
  const on = router?.on ? router : null;
  const cards = providerOrder(view.providers, sides.find((s) => s.id === main)?.provider).map((p): StudioCard => {
    const used = sides.filter((s) => s.provider === p.id);
    const side = used.find((s) => s.id === main)?.id ?? used[0]?.id ?? main;
    const serving = on?.running
      ? on.models
          .filter((m) => !m.hidden && m.now === p.id)
          .map((m) => (m.now_model ? `${m.name} (com ${on.models.find((x) => x.id === m.now_model)?.name ?? m.now_model})` : m.name))
      : [];
    const rests = (on?.rests ?? []).filter((r) => r.provider === p.id);
    const resting = rests.map((r) => `${r.model ? `${r.model}: ` : ""}${restText(r, now)}`);
    return { p, key: keyStatus(p, side), usedIn: used.map((s) => s.label), serving, resting, stopped: rests.length ? restShort(rests[0].why).toLowerCase() : "" };
  });
  const active = (c: StudioCard) => c.usedIn.length > 0 || c.serving.length > 0;
  return [...cards.filter(active), ...cards.filter((c) => !active(c))];
}

/** O saldo como a API devolve, ou por que não há um. */
export function studioBalance(p: CstProvider, state: BalanceState): { text: string; has: boolean } {
  if (p.balance) return { text: balanceText(p.balance), has: true };
  if (p.balance_note) return { text: p.balance_note, has: false };
  if (!p.has_key && !p.helper_sides.length) return { text: "sem chave, não dá para ler", has: false };
  if (state === "reading") return { text: "lendo…", has: false };
  return { text: state === "failed" ? "não consegui ler agora" : "o provedor não informa", has: false };
}

/** Copia só o saldo lido para o cadastro que já está na tela. */
export function mergeBalance(cur: CstView, read: CstView): CstView {
  return {
    ...cur,
    providers: cur.providers.map((p) => {
      const n = read.providers.find((x) => x.id === p.id);
      return n ? { ...p, balance: n.balance, balance_note: n.balance_note } : p;
    }),
  };
}

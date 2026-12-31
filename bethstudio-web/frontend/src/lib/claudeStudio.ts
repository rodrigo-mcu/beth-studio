// Claude Studio (claude_studio_api.go): provedores de API do Claude Code de pasta própria.
// Só dados e textos; testado em tests/claudeStudio.test.ts. Nenhuma chave chega aqui.

export interface CstModels {
  main: string;
  opus?: string;
  sonnet?: string;
  haiku?: string;
  fable?: string;
  small?: string;
  context?: number;
  output?: number;
  /** com quantos tokens o Claude resume a conversa sozinho; vazio = o padrão dele */
  compact?: number;
}

/** O campo "Compactar ao chegar em", igual no provedor e no modelo do Router. */
export const COMPACT_LABEL = "Compactar ao chegar em (tokens)";
export const COMPACT_TIP = "O Claude resume a conversa sozinho um pouco antes deste tamanho. Vazio usa o padrão dele. Mínimo de 100.000, máximo o contexto. Vale nas sessões abertas depois da mudança. O que você escolher com /autocompact no Claude vale mais.";

/** O exemplo no campo vazio: o número que já vale pelos provedores, se houver. */
export const compactHint = (auto?: number) => (auto ? `${auto.toLocaleString("pt-BR")}, pelo provedor` : "o Claude decide");

export interface CstTest {
  ok: boolean;
  code: string;
  msg: string;
  at: number;
}

export interface CstOptions {
  no_mouse: boolean;
  mode: string;
}

const PERMISSION_MODES: [string, string][] = [
  ["default", "Perguntar antes"],
  ["acceptEdits", "Aceitar edições"],
  ["auto", "Automático"],
  ["bypassPermissions", "Não perguntar (bypass)"],
];

/** As opções da lista; um modo de fora dela (escrito à mão) aparece com o próprio nome. */
export function permissionModes(current: string): [string, string][] {
  return PERMISSION_MODES.some(([id]) => id === current) ? PERMISSION_MODES : [...PERMISSION_MODES, [current, current]];
}

export interface CstSide {
  id: string;
  label: string;
  running: boolean;
  exists: boolean;
  profile: string;
  error?: string;
  provider?: string;
  model?: string;
  context?: number;
  /** o cadastro mudou depois da troca */
  stale?: boolean;
  /** `model` do settings.json: lido só quando o Claude abre */
  pinned?: string;
  terminals: number[];
  can_undo?: boolean;
  command: "" | "ours" | "other";
  /** o mouse e o modo de permissão do perfil (claude_studio_options.go) */
  options?: CstOptions;
}

/** O formato que o endereço fala; ausente ou "" = Claude (Anthropic). */
export type CstApi = "" | "openai" | "openai-chat";

export interface CstApiFields {
  api?: CstApi;
  /** o modelo raciocina; só na OpenAI, ausente ou "" = automático */
  reasons?: "" | "yes" | "no";
}

export const API_OPTIONS: { value: CstApi; label: string; url: string }[] = [
  { value: "", label: "Claude (Anthropic)", url: "formato do Claude" },
  { value: "openai", label: "OpenAI (Responses)", url: "Responses da OpenAI" },
  { value: "openai-chat", label: "OpenAI (só Chat Completions)", url: "Chat Completions da OpenAI" },
];

/** API da OpenAI: só funciona pelo Beth Studio Router, nunca direto no perfil. */
export const isOpenAI = (p: { api?: string }) => p.api === "openai" || p.api === "openai-chat";

/** A troca de formato no cadastro; voltar ao Claude tira o que só vale na OpenAI. */
export function setApi<T extends CstApiFields>(f: T, api: CstApi): T {
  return api ? { ...f, api } : { ...f, api: undefined, reasons: undefined };
}

export interface CstProvider extends CstModels, CstApiFields {
  id: string;
  name: string;
  catalog?: string;
  base_url: string;
  has_key: boolean;
  helper_sides: string[];
  test?: CstTest;
  balance?: string;
  /** por que não há saldo para mostrar */
  balance_note?: string;
  /** publica o uso da conta: o nome abre o painel (ProviderSpend.tsx) */
  panel?: boolean;
}

export interface CstCatalogItem extends CstModels {
  /** o único formato deste servidor; ausente = Claude (Anthropic) */
  api?: CstApi;
  id: string;
  name: string;
  base_url: string;
  suggestions?: string[];
  key_hint?: string;
  note?: string;
  privacy?: string;
}

export interface CstView {
  sides: CstSide[];
  providers: CstProvider[];
  catalog: CstCatalogItem[];
  id?: string;
  test?: CstTest;
  error?: string;
}

/** claude_studio_usage.go: contado nas conversas gravadas no perfil, não no provedor. */
export interface CstTokens {
  requests: number;
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
}

export interface CstPeak {
  requests: number;
  /** início da hora ou do minuto, em segundos */
  at: number;
}

export interface CstUsage {
  today: CstTokens;
  total: CstTokens;
  last_hour: number;
  last_minute: number;
  peak_hour: CstPeak;
  peak_minute: CstPeak;
}

export interface CstUsageView {
  days: number;
  providers: Record<string, CstUsage>;
  other: CstUsage;
  missing: string[];
}

export interface CstPane {
  side: string;
  provider: string;
  name: string;
  context?: number;
  /** o perfil usa o Beth Studio Router: o provedor se escolhe lá */
  router?: boolean;
}

export interface CstPaneProvider {
  id: string;
  name: string;
  model: string;
  sides?: string[];
  no_key?: boolean;
  api?: CstApi;
}

export interface CstPanesView {
  panes: Record<string, CstPane>;
  providers: CstPaneProvider[];
}

export type KeyTone = "ok" | "none" | "bad" | "idle";

/** O selo da chave. "helperSides": o comando que o perfil já tinha vale só naqueles lados. */
export function keyStatus(p: Pick<CstProvider, "has_key" | "helper_sides" | "test">, side: string): { tone: KeyTone; text: string } {
  if (!p.has_key && !p.helper_sides.includes(side)) return { tone: "none", text: "sem chave" };
  const t = p.test;
  if (!t || t.code === "nao_verificado" || t.code === "sem_chave") return { tone: "idle", text: "não testada" };
  if (t.ok) return { tone: "ok", text: "chave ok" };
  if (t.code === "recusada") return { tone: "bad", text: "chave recusada" };
  if (t.code === "sem_credito") return { tone: "bad", text: "sem crédito" };
  if (t.code === "modelo") return { tone: "bad", text: "modelo não existe" };
  return { tone: "bad", text: "teste falhou" };
}

/** 950 · 12,3 mil · 63,9 mi · 3,1 bi */
export function shortCount(n: number): string {
  for (const [size, unit] of [[1e9, "bi"], [1e6, "mi"], [1e3, "mil"]] as const)
    // 999.960 arredondaria para "1000 mil"
    if (n >= size * 0.99995) return `${(n / size).toLocaleString("pt-BR", { maximumFractionDigits: 1 })} ${unit}`;
  return String(n);
}

export function requestsText(u: CstUsage): string {
  const n = u.total.requests;
  if (!n) return "nenhuma";
  return `${n.toLocaleString("pt-BR")}${u.today.requests ? ` (hoje ${u.today.requests.toLocaleString("pt-BR")})` : ""}`;
}

export function paceText(u: Pick<CstUsage, "last_hour" | "last_minute">): string {
  return `${u.last_hour.toLocaleString("pt-BR")} na última hora · ${u.last_minute.toLocaleString("pt-BR")} no último minuto`;
}

/** "436 numa hora (17/12 20h) · 30 num minuto (28/12 22:48)" */
export function peakText(u: Pick<CstUsage, "peak_hour" | "peak_minute">): string {
  const two = (n: number) => String(n).padStart(2, "0");
  const when = (at: number, minute: boolean) => {
    const d = new Date(at * 1000);
    return `${two(d.getDate())}/${two(d.getMonth() + 1)} ${two(d.getHours())}${minute ? `:${two(d.getMinutes())}` : "h"}`;
  };
  const n = (p: CstPeak) => p.requests.toLocaleString("pt-BR");
  return `${n(u.peak_hour)} numa hora (${when(u.peak_hour.at, false)}) · ${n(u.peak_minute)} num minuto (${when(u.peak_minute.at, true)})`;
}

export function tokensText(t: CstTokens): string {
  return `entrada ${shortCount(t.input)} · saída ${shortCount(t.output)} · cache lido ${shortCount(t.cache_read)} · cache gravado ${shortCount(t.cache_write)}`;
}

/** Quem é afetado pela troca, antes de confirmar. */
export function affectedText(n: number): string {
  if (n === 0) return "Nenhum terminal aberto usa este perfil agora.";
  return n === 1 ? "1 terminal aberto muda na próxima pergunta, com a conversa mantida." : `${n} terminais abertos mudam na próxima pergunta, com a conversa mantida.`;
}

/** Os terminais abertos no perfil, no cartão do provedor em uso. */
export function openText(n: number): string {
  if (n === 0) return "nenhum aberto";
  return n === 1 ? "1 aberto" : `${n} abertos`;
}

/** Os cartões: o provedor em uso primeiro, o resto na ordem do cadastro. */
export function providerOrder<T extends { id: string }>(list: T[], inUse?: string): T[] {
  return [...list.filter((p) => p.id === inUse), ...list.filter((p) => p.id !== inUse)];
}

/** "https://api.x.com/anthropic" -> "api.x.com"; endereço inválido volta como está. */
export function providerHost(url: string): string {
  try {
    return new URL(url).host || url;
  } catch {
    return url;
  }
}

/** O erro que vem do Go começa em minúscula e sem ponto: aqui ele é uma frase inteira. */
export const sentence = (s: string) => (s ? s[0].toUpperCase() + s.slice(1) + (/[.!?…]$/.test(s) ? "" : ".") : s);

/** O saldo ao lado do rótulo "Saldo", sem repetir a palavra. */
export const balanceText = (balance: string) => balance.replace(/^saldo /, "");

/** O painel de cada provedor do catálogo (saldo, recarga e chaves), conferido em 2026-12-29. */
export const PROVIDER_SITES: Record<string, string> = {
  silk: "https://platform.silkcompute.com/login",
  malibu: "https://malibu.tech/console/keys/",
  opencheap: "https://app.opencheap.si/",
  "nano-gpt": "https://nano-gpt.com/api",
  "compute-cheap": "https://compute.cheap/app/credits",
  "opencode-go": "https://opencode.ai/console/go",
  "opencode-zen": "https://opencode.ai/console",
  deepseek: "https://platform.deepseek.com/",
  openrouter: "https://openrouter.ai/settings/credits",
  zai: "https://z.ai/manage-apikey/apikey-list",
  kimi: "https://platform.kimi.ai/console/api-keys",
  subq: "https://console.subq.ai/",
  jatevo: "https://jatevo.ai/app/keys",
  coralbricks: "https://www.coralbricks.ai/api-keys",
};

/**
 * A página do provedor, ou nada. Só quando ele é mesmo o do catálogo (mesmo endereço de API, como
 * cstCatalogOf no Go): nunca se adivinha um site pelo endereço da API.
 */
export function providerSite(p: { catalog?: string; base_url: string }, catalog: { id: string; base_url: string }[]): string | undefined {
  const c = catalog.find((x) => x.id === p.catalog);
  return c && providerHost(c.base_url) === providerHost(p.base_url) ? PROVIDER_SITES[c.id] : undefined;
}

/** O lado que a página mostra primeiro: com terminais abertos, depois com perfil, depois ligado. */
export function defaultSide(sides: CstSide[]): string {
  const score = (s: CstSide) => (s.running && !s.error ? 4 : 0) + (s.terminals.length ? 2 : 0) + (s.exists ? 1 : 0);
  let best: CstSide | undefined;
  for (const s of sides) if (!best || score(s) > score(best)) best = s;
  return best?.id ?? "";
}

export interface CstForm extends CstModels, CstApiFields {
  id: string;
  catalog: string;
  name: string;
  base_url: string;
}

export function formFromCatalog(c: CstCatalogItem | undefined): CstForm {
  if (!c) return { id: "", catalog: "", name: "", base_url: "", main: "" };
  const { api, main, opus, sonnet, haiku, fable, small, context, output, compact } = c;
  return { id: "", catalog: c.id, name: c.name, base_url: c.base_url, ...(api && { api }), main, opus, sonnet, haiku, fable, small, context, output, compact };
}

export function formFromProvider(p: CstProvider): CstForm {
  const { id, name, base_url, api, reasons, main, opus, sonnet, haiku, fable, small, context, output, compact } = p;
  return { id, catalog: p.catalog ?? "", name, base_url, api, reasons, main, opus, sonnet, haiku, fable, small, context, output, compact };
}

/** "1.000.000" ou "1000000" -> número; vazio ou inválido -> undefined. */
export function parseTokens(v: string): number | undefined {
  const d = v.replace(/[^\d]/g, "");
  return d ? Number(d) : undefined;
}

/** As opções do seletor do terminal: as que têm chave naquele lado podem ser escolhidas. */
export function paneOptions(view: CstPanesView | null, pane: number): { cur: CstPane; count: number; options: (CstPaneProvider & { usable: boolean; current: boolean })[] } | null {
  const cur = view?.panes[String(pane)];
  if (!view || !cur) return null;
  const count = Object.values(view.panes).filter((p) => p.side === cur.side).length;
  const options = view.providers.map((p) => ({ ...p, usable: !p.no_key && !isOpenAI(p) && (!p.sides?.length || p.sides.includes(cur.side)), current: p.id === cur.provider }));
  return { cur, count, options };
}

export const MODEL_TIP = "Se um terminal continuar pedindo o modelo antigo, ele foi fixado pelo /model: escolha de novo com /model, ou feche e use Retomar.";

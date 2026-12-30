// Beth Studio Router, aba Modelos: a fila de provedores de cada modelo e a lista de tudo o que os
// provedores publicam. Só dados e textos; testado em tests/claudeModels.test.ts.
import { AUTO_OPTIONS, restShort, restText, restsOf, type RouterAuto, type RouterList, type RouterModel, type RouterView } from "./claudeRouter.ts";

type Names = { id: string; name: string }[];

/** O nome sem o "[1m]" que o Claude usa para o contexto longo (rtrBare no Go). */
const bare = (name: string) => name.replace(/\[1m\]$/i, "");
/** Nomes iguais = o mesmo texto, sem diferença de maiúsculas. Parecidos nunca se juntam. */
export const sameKey = (name: string) => bare(name).toLowerCase();

/** Modelo sem censura, pelo nome. Inclui os que o Go reconhece (rtrFreeRe). */
export const isFree = (name: string) => /uncensor|unrestrict|abliterat|obliterat|unfilter|decensor|(^|[^a-z])heretic([^a-z]|$)/i.test(name);

const NOT_CHAT =
  /^(embed.*|bge|gte|e5|voyage|rerank.*|whisper.*|tts|stt|asr|speech|audio|voice|realtime|transcri.*|image|images|imagen|imagine|dall|flux|sdxl|diffusion|seedream|seedance|recraft|ideogram|midjourney|video|videos|sora|veo|kling|hailuo|cogvideo.*|t2v|i2v|t2i|i2i|music|lyria|moderation|guard|llamaguard)$/;

/** Conversa? Voz, imagem, vídeo, embedding e moderação não servem no Claude Code. */
export const isChat = (name: string) => !name.toLowerCase().split(/[^a-z0-9]+/).some((w) => NOT_CHAT.test(w));

export interface Offer {
  provider: string;
  /** o nome exato que este provedor publica */
  name: string;
  /** por que ele não atende este modelo; vazio = atende */
  why?: string;
}

export interface ModelGroup {
  key: string;
  name: string;
  /** o maior contexto informado */
  context: number;
  offers: Offer[];
  /** quantos provedores podem atender */
  usable: number;
  /** os modelos do Router que usam este nome, inclusive os fora do /model */
  models: RouterModel[];
  /** está no /model */
  on: boolean;
  free: boolean;
  chat: boolean;
  /** onde a busca procura */
  text: string;
}

const lookup = (map: Record<string, string> | undefined, name: string) => {
  if (!map) return undefined;
  if (map[name]) return map[name];
  const key = Object.keys(map).find((k) => sameKey(k) === sameKey(name));
  return key && map[key];
};

/** Por que este nome não funciona neste provedor (vem do Go). */
export const unfitOf = (l: RouterList | undefined, name: string) => lookup(l?.unfit, name);

/** Todos os modelos publicados, um por nome. */
export function groupModels(v: Pick<RouterView, "lists" | "models">, providers: Names): ModelGroup[] {
  const all = new Map<string, ModelGroup>();
  for (const p of providers) {
    const l = v.lists[p.id];
    const unfit = new Map(Object.entries(l?.unfit ?? {}).map(([k, why]) => [sameKey(k), why]));
    for (const m of l?.models ?? []) {
      const key = sameKey(m.id);
      let g = all.get(key);
      if (!g) all.set(key, (g = { key, name: bare(m.id), context: 0, offers: [], usable: 0, models: [], on: false, free: isFree(key), chat: isChat(key), text: "" }));
      g.context = Math.max(g.context, m.context ?? 0);
      if (m.name) g.text += ` ${m.name.toLowerCase()}`;
      if (g.offers.some((o) => o.provider === p.id)) continue;
      const why = unfit.get(key) ?? (l?.no_key ? "sem chave" : undefined);
      g.offers.push({ provider: p.id, name: bare(m.id), why });
      if (!why && g.usable++ === 0) g.name = bare(m.id);
    }
  }
  for (const m of v.models)
    for (const key of new Set(m.routes.map((r) => sameKey(r.model)))) {
      const g = all.get(key);
      if (!g) continue;
      g.models.push(m);
      if (!m.hidden) g.on = true;
    }
  for (const g of all.values()) g.text = `${g.key} ${g.key.replace(/[^a-z0-9]+/g, "")}${g.text}`;
  return [...all.values()];
}

export interface ModelFilter {
  q: string;
  /** o id de um provedor; "" = todos */
  provider: string;
  free: boolean;
  /** mostrar também voz, imagem, embedding… */
  all: boolean;
}

/** Busca por pedaços, em qualquer ordem. O que está no /model nunca some por não conversar. */
export function filterModels(list: ModelGroup[], f: ModelFilter): ModelGroup[] {
  const words = f.q.toLowerCase().split(/\s+/).filter(Boolean);
  return list.filter(
    (g) =>
      (f.all || g.chat || g.on) &&
      (!f.free || g.free) &&
      (!f.provider || g.offers.some((o) => o.provider === f.provider)) &&
      words.every((w) => g.text.includes(w)),
  );
}

/** Os marcados primeiro, depois os que mais provedores têm. top = os marcados quando a lista abriu:
 * assim a linha não pula de lugar no clique. */
export function sortModels(list: ModelGroup[], top: ReadonlySet<string>): ModelGroup[] {
  return [...list].sort((a, b) => Number(top.has(b.key)) - Number(top.has(a.key)) || b.usable - a.usable || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
}

/** O que desmarcar perde além do nome; "" = nada, pode tirar sem perguntar. */
export function dropLoses(g: ModelGroup): string {
  const on = g.models.filter((m) => !m.hidden);
  const joined = on.filter((m) => m.routes.some((r) => sameKey(r.model) !== g.key));
  if (on.length > 1 || joined.length) return `Isto tira do /model: ${on.map((m) => m.name).join(", ")}, com todos os provedores.`;
  return on.some((m) => m.auto || m.compact) ? `Isto apaga também as opções próprias de ${on[0].name}.` : "";
}

/** As mudanças marcadas na tela viram um pedido só. O modelo que existe e está fora do /model volta
 * com as opções que tinha, em vez de ser criado de novo. */
export function pickRequest(list: ModelGroup[], want: ReadonlyMap<string, boolean>): { add: string[]; remove: string[]; show: RouterModel[] } {
  const add: string[] = [];
  const remove = new Set<string>();
  const show = new Map<string, RouterModel>();
  for (const g of list) {
    const on = want.get(g.key);
    if (on === undefined || on === g.on) continue;
    if (!on) for (const m of g.models) !m.hidden && remove.add(m.id);
    else if (g.models.length) show.set(g.models[0].id, { ...g.models[0], hidden: undefined });
    else add.push(g.name);
  }
  return { add, remove: [...remove], show: [...show.values()] };
}

export type ListState = "sem_chave" | "erro" | "lida" | "lendo" | "nao_lida";

/** O provedor recusou a chave ao dar a lista (errRtrKey no Go): só outra chave resolve. */
export const keyRefused = (l: RouterList | undefined) => !!l?.error?.includes("recusou a chave");

/** Em que pé está a leitura da lista. waiting = o provedor acabou de ser conectado. */
export function listState(l: RouterList | undefined, waiting: boolean): ListState {
  if (l?.no_key) return "sem_chave";
  if (l?.error) return "erro";
  if (l?.at) return "lida";
  return waiting ? "lendo" : "nao_lida";
}

export type SeatTone = "on" | "idle" | "warn" | "off";
export interface Seat {
  tone: SeatTone;
  text: string;
  /** a explicação inteira */
  more?: string;
  /** clicar não adianta: falta a chave ou ele não fala com este modelo */
  blocked?: boolean;
}

/** O estado de um provedor na fila de um modelo. */
export function seatOf(v: Pick<RouterView, "lists" | "rests">, m: RouterModel, provider: string, now: number): Seat {
  const r = m.routes.find((x) => x.provider === provider);
  const l = v.lists[provider];
  if (l?.no_key) return { tone: "warn", text: "sem chave", more: "Falta a chave: digite em Editar, no cartão do provedor.", blocked: true };
  const unfit = r && unfitOf(l, r.model);
  if (unfit) return { tone: "warn", text: "não funciona", more: unfit, blocked: true };
  if (r?.off) return { tone: "off", text: "desligado" };
  const rest = restsOf(v, m.id).find((x) => x.provider === provider);
  if (rest) return { tone: "warn", text: restShort(rest.why).toLowerCase(), more: restText(rest, now) };
  if (keyRefused(l)) return { tone: "warn", text: "chave recusada", more: "O provedor recusou a chave: troque em Editar, no cartão do provedor." };
  return m.now === provider && !m.now_model ? { tone: "on", text: "atendendo" } : { tone: "idle", text: "reserva" };
}

/** As regras gerais menos a do crédito, numa linha: "No limite ou com erro: trocar e avisar. …" */
export function rulesText(auto: RouterAuto, nameOf: (model: string) => string): string {
  const label = (key: "limit" | "nobody" | "back") => {
    const o = AUTO_OPTIONS.find((x) => x.key === key)!;
    return (o.choices.find((c) => c.value === auto[key]) ?? o.choices[0]).label.toLowerCase();
  };
  const nobody = auto.nobody === "outro" && auto.other ? `usar ${nameOf(auto.other)}` : label("nobody");
  return `No limite ou com erro: ${label("limit")}. Ninguém pode atender: ${nobody}. O preferido voltou: ${label("back")}.`;
}

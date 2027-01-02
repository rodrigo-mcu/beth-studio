// O PC de mentira da conversa com IA: guarda a conversa, conta os envios aceitos e solta a resposta aos poucos.
import { Clock, HOST, memKv } from "@/chat/__tests__/fakes";
import { ChatApi, SharedSession } from "@/chat/api";
import type { HttpClient, HttpResult } from "@/voice/api";
import { IaApi } from "../api";
import { IaConversation } from "../conversation";
import { openLocal } from "../local";
import type { Catalog, Conversation, Events, Message, SendRequest } from "../types";

export const CONV = "conversa-0001";

export const catalog = (over: Partial<Catalog> = {}): Catalog => ({
  versao: 1,
  ligado: true,
  consentimento_versao: 1,
  precos_em: "2027-01-01",
  provedores: [
    { id: "anthropic", nome: "Anthropic", empresa: "Anthropic, PBC", politica: "https://a.example/p", gasto_em: "a.example", consentimento: true, modelos: [{ id: "m1", nome: "Modelo Um", entrada: 2, saida: 10 }, { id: "m2", nome: "Modelo Dois" }] },
    { id: "openai", nome: "OpenAI", empresa: "OpenAI", politica: "https://o.example/p", gasto_em: "o.example", consentimento: false, modelos: [{ id: "o1", nome: "Modelo O", entrada: 1, saida: 5 }] },
  ],
  indisponiveis: [],
  gasto: { mes: "2027-01", limite_usd: 5, gasto_usd: 0.25, reservado_usd: 0 },
  ...over,
});

type Hook = (path: string, body: Record<string, unknown>) => HttpResult | Error | undefined;

export async function fakePc() {
  const clock = new Clock();
  const kv = memKv();
  const state = {
    off: false,
    conv: null as Conversation | null,
    deleted: false,
    catalog: catalog(),
    /** eventos já soltos da resposta */
    events: [] as Events["eventos"],
    end: false,
    /** envios aceitos, sem as repetições */
    accepted: [] as SendRequest[],
    posts: [] as SendRequest[],
    stops: 0,
    /** respostas a pedidos de permissão */
    answers: [] as { pedido: string; permitir: boolean; sessao?: boolean }[],
    hook: undefined as Hook | undefined,
  };
  let waiting: (() => void)[] = [];
  const bump = () => {
    const w = waiting;
    waiting = [];
    w.forEach((fn) => fn());
  };
  const json = (status: number, body: unknown): HttpResult => ({ status, body: JSON.stringify(body), headers: {} });
  const refusal = (status: number, codigo: string, extra = {}) => json(status, { error: `recusa ${codigo}`, codigo, ...extra });
  const reply = () => state.conv!.mensagens[state.conv!.mensagens.length - 1]!;

  const http: HttpClient = {
    async request(req) {
      const u = new URL(req.url);
      const path = u.pathname.replace("/api/phone/ia/", "");
      const body = (req.body ? JSON.parse(req.body) : {}) as Record<string, unknown>;
      if (req.signal?.aborted) throw new Error("cancelado");
      const h = state.hook?.(`${req.method} ${path}`, body);
      if (h instanceof Error) throw h;
      if (h) return h;
      if (state.off) return json(503, {});
      if (path === "catalogo") return json(200, state.catalog);
      if (path === "consentimento") return json(200, { ok: true });
      if (path === "conversas") return json(200, { conversas: state.conv ? [{ ...state.conv, mensagens: undefined, trecho: "trecho", respondendo: false }] : [], mais: false, apagadas: state.deleted ? [CONV] : [] });
      if (state.deleted && path.includes(CONV)) return refusal(410, "apagada");
      if (path.endsWith("/mensagens")) {
        const q = body as unknown as SendRequest;
        state.posts.push(q);
        const known = state.accepted.find((a) => a.id === q.id);
        if (!known) {
          if ((state.conv?.revisao ?? 0) !== q.revisao) return refusal(409, "revisao");
          state.accepted.push(q);
          server.accept(q);
        }
        return json(200, { resposta_id: state.conv!.mensagens.find((m) => m.envio === q.id)!.id, revisao: state.conv!.revisao, titulo: state.conv!.titulo });
      }
      if (path.endsWith("/eventos")) {
        const after = Number(u.searchParams.get("depois"));
        if (after >= state.events.length && !state.end)
          await new Promise<void>((resolve, reject) => {
            const t = clock.set(resolve, 20_000);
            waiting.push(() => {
              clock.clear(t);
              resolve();
            });
            req.signal?.addEventListener("abort", () => reject(new Error("cancelado")));
          });
        if (state.off) return json(503, {});
        if (after > state.events.length) return json(200, { eventos: [], ultimo: state.events.length, fim: state.end, estado: reply().estado, reinicio: true, resposta: reply() });
        return json(200, { eventos: state.events.slice(after), ultimo: state.events.length, fim: state.end, estado: reply().estado });
      }
      if (path.endsWith("/permissao")) {
        const a = body as { pedido: string; permitir: boolean };
        state.answers.push(a);
        if (!state.events.some((e) => e.pedido?.id === a.pedido)) return refusal(404, "pedido_vencido");
        server.emit({ tipo: "respondido", pedido: { id: a.pedido, ferramenta: "" } });
        return json(200, { ok: true });
      }
      if (path.endsWith("/parar")) {
        state.stops++;
        server.finish({ estado: "parada", pode_ter_cobrado: true });
        return json(200, { ok: true });
      }
      if (req.method === "DELETE") {
        state.deleted = true;
        state.conv = null;
        return json(200, { ok: true });
      }
      if (!state.conv) return refusal(404, "nao_encontrada");
      if (req.method === "PATCH") state.conv = { ...state.conv, titulo: String(body.titulo) };
      const marca = `r${state.conv.revisao}-${reply().estado}-${reply().texto.length}-${state.conv.titulo}`;
      if (u.searchParams.get("tenho") === marca) return json(200, { igual: true, marca });
      return json(200, { ...state.conv, marca });
    },
    uploadFile: async () => {
      throw new Error("não usado");
    },
  };

  const server = {
    accept(q: SendRequest) {
      const c = state.conv ?? { id: CONV, titulo: q.texto, criada: clock.t, atualizada: clock.t, revisao: 0, provedor: "", modelo: "", mensagens: [] };
      let mensagens: Message[] = c.mensagens.map((m) => (m.id === q.refazer ? { ...m, substituida: true } : m));
      if (!q.refazer) mensagens = [...mensagens, { id: q.id, papel: "pessoa", texto: q.texto, em: clock.t }];
      mensagens.push({ id: `${CONV}.${state.accepted.length}`, papel: "modelo", texto: "", em: clock.t, estado: "recebendo", envio: q.id, provedor: q.provedor, modelo: q.modelo });
      state.conv = { ...c, revisao: c.revisao + 1, mensagens, provedor: q.provedor, modelo: q.modelo };
      state.events = [];
      state.end = false;
    },
    say(text: string) {
      const m = reply();
      state.conv!.mensagens[state.conv!.mensagens.length - 1] = { ...m, texto: m.texto + text };
      state.events = [...state.events, { n: state.events.length + 1, tipo: "texto", texto: text }];
      bump();
    },
    emit(ev: Omit<Events["eventos"][number], "n">) {
      state.events = [...state.events, { n: state.events.length + 1, ...ev }];
      bump();
    },
    finish(over: Partial<Message> = {}) {
      const m: Message = { ...reply(), estado: "pronta", custo_usd: 0.01, ...over };
      state.conv!.mensagens[state.conv!.mensagens.length - 1] = m;
      state.events = [...state.events, { n: state.events.length + 1, tipo: "fim", resposta: m }];
      state.end = true;
      bump();
    },
    /** o Studio reiniciou: esquece os eventos e fecha a resposta com o que tinha no disco */
    restart() {
      const m: Message = { ...reply(), estado: "interrompida", pode_ter_cobrado: true, erro: "O PC fechou." };
      state.conv!.mensagens[state.conv!.mensagens.length - 1] = m;
      state.events = [];
      state.end = true;
      bump();
    },
    drop() {
      state.off = true;
      bump();
    },
  };

  const session = new SharedSession({ headers: (h) => ({ ...h }), check: async () => ({ state: "in" }) });
  const api = new IaApi(new ChatApi({ host: HOST, http, session }));
  const local = await openLocal(HOST, kv);
  let n = 0;
  const settled = jest.fn();
  const phone = async (store = local) => new IaConversation({ id: CONV, api, local: store, timers: clock, now: () => clock.t, newId: () => `envio-000${++n}`, onSettled: settled });
  return { clock, kv, http, session, api, local, state, server, phone, settled, reopen: () => openLocal(HOST, kv) };
}

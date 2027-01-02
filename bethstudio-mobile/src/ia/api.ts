// As rotas /api/phone/ia/* do PC. Os erros sobem como HttpError; `codeOf` lê o código da recusa.

import { HttpError, type ChatApi } from "@/chat/api";
import type { Catalog, Conversation, Events, SendReply, SendRequest, Summary } from "./types";

const BASE = "/api/phone/ia/";
/** O PC segura a busca por até 20 s. */
const POLL_TIMEOUT_MS = 35_000;

export interface ListPage {
  conversas: Summary[];
  mais: boolean;
  apagadas: string[];
}

export class IaApi {
  constructor(private readonly chat: Pick<ChatApi, "text">) {}

  private async call<T>(path: string, body?: unknown, o: Parameters<ChatApi["text"]>[2] = {}): Promise<T> {
    const raw = await this.chat.text(BASE + path, body, o);
    try {
      return JSON.parse(raw) as T;
    } catch {
      throw new TypeError("resposta inesperada do PC"); // página do proxy no lugar da resposta
    }
  }

  /** `all`: também os modelos que só cabem numa lista com busca (um provedor pode ter centenas). */
  catalog(all = false, signal?: AbortSignal) {
    return this.call<Catalog>(`catalogo${all ? "?todos=1" : ""}`, undefined, { signal });
  }
  consent(provedor: string, aceito: boolean, versao = 1) {
    return this.call<{ ok: boolean }>("consentimento", { provedor, aceito, versao });
  }
  list(before = 0, signal?: AbortSignal) {
    return this.call<ListPage>(`conversas${before ? `?antes=${before}` : ""}`, undefined, { signal });
  }
  get(id: string, mark?: string, signal?: AbortSignal) {
    return this.call<Conversation & { igual?: boolean }>(`conversas/${id}${mark ? `?tenho=${mark}` : ""}`, undefined, { signal });
  }
  rename(id: string, titulo: string) {
    return this.call<Conversation>(`conversas/${id}`, { titulo }, { method: "PATCH" });
  }
  remove(id: string) {
    return this.call<{ ok: boolean }>(`conversas/${id}`, undefined, { method: "DELETE" });
  }
  send(conv: string, req: SendRequest) {
    return this.call<SendReply>(`conversas/${conv}/mensagens`, req);
  }
  events(reply: string, after: number, signal?: AbortSignal) {
    return this.call<Events>(`respostas/${reply}/eventos?depois=${after}`, undefined, { signal, timeoutMs: POLL_TIMEOUT_MS });
  }
  permit(reply: string, pedido: string, permitir: boolean, sessao = false) {
    return this.call<{ ok: boolean }>(`respostas/${reply}/permissao`, { pedido, permitir, ...(sessao ? { sessao } : {}) });
  }
  stop(reply: string) {
    return this.call<{ ok: boolean }>(`respostas/${reply}/parar`, {});
  }
}

/** Código da recusa do PC; null = não foi o PC que respondeu (rede, proxy) ou é um Studio antigo. */
export function codeOf(e: unknown): string | null {
  const c = e instanceof HttpError ? (e.data as { codigo?: unknown } | null)?.codigo : null;
  return typeof c === "string" ? c : null;
}

/** O PC não está ao alcance: sem rede, ou desligado do servidor (502 a 504 do proxy). */
export function unreachable(e: unknown): boolean {
  return !(e instanceof HttpError) || (codeOf(e) === null && e.status >= 502 && e.status <= 504);
}

export const OLD_PC = "Atualize o Beth Studio no PC para usar a conversa com IA.";

/** O erro em palavras para a tela. */
export function messageOf(e: unknown): string {
  if (unreachable(e)) return "Sem conexão com o PC. Tente de novo.";
  if (e instanceof HttpError && e.status === 404 && codeOf(e) === null) return OLD_PC;
  return e instanceof Error ? e.message : String(e);
}

// Pedidos HTTP do chat nativo ao PC, com a sessão do celular (src/phone/session.ts). Os erros sobem como na
// página (lib/connection.ts): com `status` e `data` quando o PC respondeu, sem `status` quando não respondeu.
// A entrega das mensagens (src/shared/outbox.ts) decide por aí se repete.

import { urlFor } from "@/config/domain";
import type { SessionLike } from "@/phone/listClient";
import type { SessionCheck } from "@/phone/session";
import type { HttpClient, HttpResult } from "@/voice/api";

export class HttpError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly data: unknown = {},
  ) {
    super(message);
    this.name = "HttpError";
  }
}

/** A mesma sessão para o WebSocket e os pedidos: conferências ao mesmo tempo viram uma só (um login só). */
export class SharedSession implements SessionLike {
  private running: Promise<SessionCheck> | null = null;
  private ok = false;

  constructor(private readonly inner: SessionLike) {}

  headers(extra?: Record<string, string>): Record<string, string> {
    return this.inner.headers(extra);
  }

  check(): Promise<SessionCheck> {
    this.running ??= this.inner
      .check()
      .then((r) => {
        this.ok = r.state === "in";
        return r;
      })
      .finally(() => {
        this.running = null;
      });
    return this.running;
  }

  /** Confere só se ainda não se sabe que a sessão vale. */
  async ensure(): Promise<SessionCheck> {
    return this.ok && !this.running ? { state: "in" } : this.check();
  }
}

function abortError(): Error {
  const e = new Error("cancelado");
  e.name = "AbortError";
  return e;
}

/** Para de esperar quando `signal` cancela, mesmo que a rede não devolva nada. */
function abortable<T>(p: Promise<T>, signal?: AbortSignal): Promise<T> {
  if (!signal) return p;
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => reject(abortError());
    if (signal.aborted) onAbort();
    else signal.addEventListener("abort", onAbort);
    p.then(resolve, reject).finally(() => signal.removeEventListener("abort", onAbort));
  });
}

function parse(body: string): unknown {
  try {
    return JSON.parse(body) as unknown;
  } catch {
    return {};
  }
}

export interface ChatApiOptions {
  host: string;
  http: HttpClient;
  session: SharedSession;
  /** a sessão foi recusada e não deu para entrar de novo: só a pessoa resolve */
  onAuth?: (message: string) => void;
}

export interface RequestOptions {
  signal?: AbortSignal;
  timeoutMs?: number;
  /** sem isto: POST com corpo, GET sem corpo */
  method?: "GET" | "POST" | "PATCH" | "DELETE";
}

export class ChatApi {
  constructor(private readonly o: ChatApiOptions) {}

  async api<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
    return parse(await this.text(path, body, { signal })) as T;
  }

  /** O corpo como veio (a correção do ditado responde em NDJSON). */
  text(path: string, body?: unknown, o: RequestOptions = {}): Promise<string> {
    return abortable(
      this.run(() => this.send(path, body, o), o).then((r) => r.body),
      o.signal,
    );
  }

  /** Envia um arquivo do aparelho como corpo (a imagem colada). */
  async upload<T>(path: string, fileUri: string, mime: string): Promise<T> {
    const r = await this.run(() => this.o.http.uploadFile({ url: urlFor(this.o.host, path), headers: this.o.session.headers({ "Content-Type": mime }), fileUri }), {});
    return parse(r.body) as T;
  }

  /** Pedido cuja resposta é um arquivo: devolve onde ele ficou no aparelho. */
  download(path: string, body: unknown, o: RequestOptions = {}): Promise<string> {
    const get = async () => {
      if (!this.o.http.download) throw new Error("Este aparelho não recebe arquivos.");
      return this.o.http.download({ url: urlFor(this.o.host, path), headers: this.o.session.headers({ "Content-Type": "application/json" }), body: JSON.stringify(body), signal: o.signal, timeoutMs: o.timeoutMs });
    };
    return abortable(
      this.run(get, o).then((r) => {
        if (!r.uri) throw new Error("O PC não mandou o arquivo.");
        return r.uri;
      }),
      o.signal,
    );
  }

  private async run<R extends HttpResult>(send: () => Promise<R>, o: RequestOptions): Promise<R> {
    this.need(await this.o.session.ensure());
    let r = await send();
    if (r.status === 401) {
      // recusado antes de o PC fazer qualquer coisa: repetir uma vez, com a sessão nova, é seguro
      this.need(await this.o.session.check());
      if (o.signal?.aborted) throw abortError();
      r = await send();
      if (r.status === 401) this.need({ state: "auth", message: "O PC recusou a sessão deste celular." });
    }
    if (r.status < 200 || r.status > 299) {
      const data = parse(r.body);
      const error = (data as { error?: unknown } | null)?.error;
      throw new HttpError(typeof error === "string" && error ? error : `HTTP ${r.status}`, r.status, data ?? {});
    }
    return r;
  }

  private send(path: string, body: unknown, o: RequestOptions): Promise<HttpResult> {
    return this.o.http.request({
      url: urlFor(this.o.host, path),
      method: o.method ?? (body === undefined ? "GET" : "POST"),
      headers: this.o.session.headers(body === undefined ? {} : { "Content-Type": "application/json" }),
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: o.signal,
      timeoutMs: o.timeoutMs,
    });
  }

  private need(s: SessionCheck) {
    if (s.state === "in") return;
    if (s.state === "auth") {
      this.o.onAuth?.(s.message);
      throw new HttpError(s.message, 401);
    }
    if (s.state === "offline") throw new HttpError("O PC está desconectado do servidor.", 503);
    throw new TypeError("sem rede");
  }
}

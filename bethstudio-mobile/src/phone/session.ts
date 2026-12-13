// Sessão da lista nativa com o PC: o mesmo cookie bethstudio_phone que a
// página usa (bethstudio-web/phone_gate.go). Quem entrou pelo QR code já tem a
// sessão no cofre; quem entrou com senha faz login uma vez e o cookie fica
// guardado no cofre (para não criar um aparelho novo no PC a cada abertura).
// A rede entra por `http` (injetado): testado sem aparelho.

import { originOf, urlFor } from "@/config/domain";
import { COOKIE_NAME, parseSessionCookie, UNPAIRED_MESSAGE, type HttpClient, type HttpResult } from "@/voice/api";

export type SessionCheck =
  | { state: "in" }
  /** o PC não está ligado ao servidor (503); lastSeen = quando o proxy o viu (ISO) */
  | { state: "offline"; lastSeen: string | null }
  /** sem rede ou o servidor não respondeu */
  | { state: "network" }
  /** senha recusada ou aparelho desconectado no PC: só a pessoa resolve */
  | { state: "auth"; message: string };

export interface SessionOptions {
  host: string;
  http: HttpClient;
  getPassword: () => Promise<string | null>;
  /** sessão do pareamento por QR code */
  getSession: () => Promise<string | null>;
  /** cookie do último login com senha, guardado no cofre */
  getCached: () => Promise<string | null>;
  setCached: (cookie: string | null) => Promise<void>;
  userAgent?: string;
}

export class PhoneSession {
  private cookie: string | null = null;

  constructor(private readonly o: SessionOptions) {}

  /** Cookie atual (para o cabeçalho do WebSocket). null = ainda não entrou. */
  value(): string | null {
    return this.cookie;
  }

  /** Cabeçalhos de um pedido com a sessão (Origin é exigido pelo PC no /ws e nos POSTs). */
  headers(extra: Record<string, string> = {}): Record<string, string> {
    const h: Record<string, string> = { Origin: originOf(this.o.host), ...extra };
    if (this.cookie) h.Cookie = `${COOKIE_NAME}=${this.cookie}`;
    if (this.o.userAgent) h["User-Agent"] = this.o.userAgent;
    return h;
  }

  private async start(): Promise<string | null> {
    if (this.cookie) return this.cookie;
    this.cookie = (await this.o.getSession()) || (await this.o.getCached()) || null;
    return this.cookie;
  }

  /** Login com a senha guardada. Devolve o erro para a tela, ou null se entrou. */
  private async login(): Promise<SessionCheck | null> {
    const password = await this.o.getPassword();
    if (!password) return { state: "auth", message: UNPAIRED_MESSAGE };
    let r: HttpResult;
    try {
      r = await this.o.http.request({
        url: urlFor(this.o.host, "/api/phone/login"),
        method: "POST",
        headers: { ...this.headers(), "Content-Type": "application/json" },
        body: JSON.stringify({ password }),
      });
    } catch {
      return { state: "network" };
    }
    if (r.status === 503) return offline(r);
    if (r.status === 429) return { state: "auth", message: "Muitas tentativas de entrar. Espere um minuto." };
    if (r.status !== 200) return { state: "auth", message: serverError(r) ?? "A senha do celular não foi aceita. Toque em Trocar servidor ou senha." };
    const cookie = parseSessionCookie(r.headers["set-cookie"]);
    if (!cookie) return { state: "auth", message: "O servidor não devolveu a sessão." };
    this.cookie = cookie;
    await this.o.setCached(cookie).catch(() => undefined);
    return null;
  }

  /**
   * Garante uma sessão que vale e diz como está o PC. No 401, quem tem senha
   * entra de novo uma vez; quem entrou pelo QR code precisa de um QR novo.
   */
  async check(): Promise<SessionCheck> {
    if (!(await this.start())) {
      const err = await this.login();
      if (err) return err;
    }
    let r = await this.me();
    if (r === null) return { state: "network" };
    if (r.status === 401) {
      this.cookie = null;
      await this.o.setCached(null).catch(() => undefined);
      const err = await this.login();
      if (err) return err;
      r = await this.me();
      if (r === null) return { state: "network" };
      if (r.status === 401) return { state: "auth", message: UNPAIRED_MESSAGE };
    }
    if (r.status === 200) return { state: "in" };
    return offline(r);
  }

  private async me(): Promise<HttpResult | null> {
    try {
      return await this.o.http.request({ url: urlFor(this.o.host, "/api/phone/me"), method: "GET", headers: this.headers() });
    } catch {
      return null;
    }
  }
}

function serverError(r: HttpResult): string | null {
  try {
    const j = JSON.parse(r.body) as { error?: unknown };
    return typeof j.error === "string" && j.error ? j.error : null;
  } catch {
    return null;
  }
}

function offline(r: HttpResult): SessionCheck {
  let lastSeen: string | null = null;
  try {
    const j = JSON.parse(r.body) as { last_seen?: unknown };
    if (typeof j.last_seen === "string" && !Number.isNaN(new Date(j.last_seen).getTime())) lastSeen = j.last_seen;
  } catch {
    /* corpo não é JSON (página do proxy) */
  }
  return { state: "offline", lastSeen };
}

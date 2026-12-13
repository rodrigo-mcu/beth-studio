import type { HttpClient, HttpResult } from "@/voice/api";
import { PhoneSession } from "../session";

type Req = { url: string; method: string; headers: Record<string, string>; body?: string };

function fakeHttp(answer: (r: Req) => HttpResult | Error) {
  const calls: Req[] = [];
  const http: HttpClient = {
    async request(r) {
      calls.push(r);
      const a = answer(r);
      if (a instanceof Error) throw a;
      return a;
    },
    async uploadFile() {
      throw new Error("não usado");
    },
  };
  return { http, calls };
}

const ok = (headers: Record<string, string> = {}, body = "{}"): HttpResult => ({ status: 200, body, headers });

function session(http: HttpClient, o: { password?: string; qr?: string; cached?: string } = {}) {
  const saved: (string | null)[] = [];
  const s = new PhoneSession({
    host: "beth.exemplo.com.br",
    http,
    getPassword: async () => o.password ?? null,
    getSession: async () => o.qr ?? null,
    getCached: async () => o.cached ?? null,
    setCached: async (c) => {
      saved.push(c);
    },
    userAgent: "BethStudioApp/1 (iPhone)",
  });
  return { s, saved };
}

describe("sessão da lista nativa", () => {
  it("QR code: usa a sessão do cofre, sem login", async () => {
    const { http, calls } = fakeHttp(() => ok());
    const { s } = session(http, { qr: "sess1" });
    expect(await s.check()).toEqual({ state: "in" });
    expect(calls.map((c) => c.url)).toEqual(["https://beth.exemplo.com.br/api/phone/me"]);
    expect(calls[0]?.headers.Cookie).toBe("bethstudio_phone=sess1");
    expect(s.headers().Origin).toBe("https://beth.exemplo.com.br");
  });

  it("senha: entra uma vez e guarda o cookie (próxima abertura não cria aparelho novo)", async () => {
    const { http, calls } = fakeHttp((r) => (r.url.endsWith("/login") ? ok({ "set-cookie": "bethstudio_phone=novo; Path=/; HttpOnly" }) : ok()));
    const { s, saved } = session(http, { password: "segredo" });
    expect(await s.check()).toEqual({ state: "in" });
    expect(calls[0]?.url).toMatch(/\/api\/phone\/login$/);
    expect(calls[0]?.headers.Origin).toBe("https://beth.exemplo.com.br");
    expect(JSON.parse(calls[0]?.body ?? "{}")).toEqual({ password: "segredo" });
    expect(saved).toEqual(["novo"]);
    expect(s.value()).toBe("novo");
  });

  it("cookie guardado venceu (401): entra de novo com a senha", async () => {
    let first = true;
    const { http } = fakeHttp((r) => {
      if (r.url.endsWith("/me")) {
        if (first) {
          first = false;
          return { status: 401, body: "login", headers: {} };
        }
        return ok();
      }
      return ok({ "set-cookie": "bethstudio_phone=renovado" });
    });
    const { s, saved } = session(http, { password: "segredo", cached: "velho" });
    expect(await s.check()).toEqual({ state: "in" });
    expect(saved).toEqual([null, "renovado"]);
  });

  it("QR code revogado no PC: pede um QR code novo", async () => {
    const { http } = fakeHttp(() => ({ status: 401, body: "login", headers: {} }));
    const { s } = session(http, { qr: "revogada" });
    const r = await s.check();
    expect(r.state).toBe("auth");
    expect(r.state === "auth" && r.message).toMatch(/QR code/);
  });

  it("senha errada: mostra o erro do PC", async () => {
    const { http } = fakeHttp(() => ({ status: 401, body: JSON.stringify({ error: "senha incorreta" }), headers: {} }));
    const { s } = session(http, { password: "x" });
    expect(await s.check()).toEqual({ state: "auth", message: "senha incorreta" });
  });

  it("PC desligado (503) com a hora em que foi visto; sem rede", async () => {
    const off = fakeHttp(() => ({ status: 503, body: JSON.stringify({ last_seen: "2026-12-13T10:00:00Z" }), headers: {} }));
    expect(await session(off.http, { qr: "s" }).s.check()).toEqual({ state: "offline", lastSeen: "2026-12-13T10:00:00Z" });
    const proxy = fakeHttp(() => ({ status: 502, body: "<html>", headers: {} }));
    expect(await session(proxy.http, { qr: "s" }).s.check()).toEqual({ state: "offline", lastSeen: null });
    const net = fakeHttp(() => new TypeError("Network request failed"));
    expect(await session(net.http, { qr: "s" }).s.check()).toEqual({ state: "network" });
  });
});

// QR code de pareamento gerado pelo Beth Studio (Configurações → Celular).
// Duas formas, as duas com o token de uso único (5 minutos) e nunca a senha:
//
//   bethstudio://pair?domain=<domínio>&token=<token>   botão "Conectar app iOS/Android por QR code"
//   https://<domínio>/#pair=<token>                      botão "Conectar um celular" (navegador)
//
// O app aceita as duas. Qualquer outra coisa é recusada: o domínio passa pela
// mesma validação da tela manual (só HTTPS, sem IP) e o token tem o formato
// do Studio (base64url, como o web app do celular confere em src/phone/pair.ts).

import { normalizeDomain } from "./domain";

export type PairLink = { ok: true; host: string; token: string } | { ok: false; error: string };

const TOKEN_RE = /^[A-Za-z0-9_-]{20,200}$/;
const NOT_OURS = "Este QR code não é do Beth Studio. No PC, abra Configurações → Celular → Conectar app iOS/Android por QR code.";
const BAD = "QR code do Beth Studio incompleto ou estragado. Gere outro no PC.";

function param(query: string, name: string): string | null {
  for (const part of query.split("&")) {
    const eq = part.indexOf("=");
    const k = eq < 0 ? part : part.slice(0, eq);
    if (k !== name) continue;
    try {
      return decodeURIComponent((eq < 0 ? "" : part.slice(eq + 1)).replace(/\+/g, " "));
    } catch {
      return null;
    }
  }
  return null;
}

function finish(domain: string | null, token: string | null): PairLink {
  if (!domain || !token) return { ok: false, error: BAD };
  // o domínio vem sem esquema; "http://..." ou "x://" é recusado aqui
  if (/^[a-z][a-z0-9+.-]*:/i.test(domain) && !/^[a-z0-9.-]+:\d+$/i.test(domain)) return { ok: false, error: BAD };
  if (/[/?#\s@]/.test(domain)) return { ok: false, error: BAD };
  const d = normalizeDomain(domain);
  if (!d.ok) return { ok: false, error: d.error };
  if (!TOKEN_RE.test(token)) return { ok: false, error: BAD };
  return { ok: true, host: d.host, token };
}

/** Lê o texto de um QR code (ou de um link aberto no app) e devolve domínio e token. */
export function parsePairLink(raw: string): PairLink {
  const s = raw.trim();
  if (!s || s.length > 1000) return { ok: false, error: NOT_OURS };

  // bethstudio://pair?domain=...&token=...  (também bethstudio:pair? e bethstudio:///pair?)
  const app = /^bethstudio:(?:\/\/\/?)?pair\/?\?([^#]*)$/i.exec(s);
  if (app) {
    const q = app[1] ?? "";
    return finish(param(q, "domain"), param(q, "token"));
  }
  if (/^bethstudio:/i.test(s)) return { ok: false, error: NOT_OURS };

  // https://<domínio>/#pair=<token> (link do navegador)
  const web = /^https:\/\/([^/?#]+)\/?#(.*)$/i.exec(s);
  if (web) {
    const token = param(web[2] ?? "", "pair");
    if (token === null) return { ok: false, error: NOT_OURS };
    return finish(web[1] ?? null, token);
  }
  if (/^http:\/\//i.test(s)) return { ok: false, error: "O app só fala HTTPS. Este QR code aponta para um endereço sem HTTPS." };
  return { ok: false, error: NOT_OURS };
}

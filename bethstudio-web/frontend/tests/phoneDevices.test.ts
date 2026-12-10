import { test } from "node:test";
import assert from "node:assert/strict";
import {
  accessStatusLine,
  agoLabel,
  connectMode,
  countdownLabel,
  deviceTitle,
  isAppPairing,
  isUniversalPairLink,
  pairingState,
  shouldAutoPair,
  type Pairing,
} from "../src/lib/phoneDevices.ts";

const T0 = Date.parse("2026-10-18T12:00:00Z");

test("agoLabel: agora, minutos, horas, dias", () => {
  const at = (s: number) => new Date(T0 - s * 1000).toISOString();
  assert.equal(agoLabel(at(5), T0), "agora");
  assert.equal(agoLabel(at(5 * 60), T0), "há 5 min");
  assert.equal(agoLabel(at(3 * 3600), T0), "há 3 h");
  assert.equal(agoLabel(at(86400), T0), "há 1 dia");
  assert.equal(agoLabel(at(10 * 86400), T0), "há 10 dias");
  assert.equal(agoLabel("lixo", T0), "—");
  assert.equal(agoLabel(new Date(T0 + 5000).toISOString(), T0), "agora"); // relógio adiantado
});

test("countdownLabel: m:ss e null ao vencer", () => {
  const exp = new Date(T0 + 4 * 60000 + 32000).toISOString();
  assert.equal(countdownLabel(exp, T0), "4:32");
  assert.equal(countdownLabel(exp, T0 + 4 * 60000 + 27000), "0:05");
  assert.equal(countdownLabel(exp, T0 + 5 * 60000), null);
  assert.equal(countdownLabel("x", T0), null);
});

test("pairingState: idle, waiting, used, expired", () => {
  const p: Pairing = { link: "https://x/#pair=a", qr: "data:", expires_at: new Date(T0 + 300000).toISOString() };
  assert.equal(pairingState(null, 0, T0), "idle");
  assert.equal(pairingState(p, 1, T0 + 1000), "waiting");
  assert.equal(pairingState(p, 0, T0 + 60000), "used"); // alguém usou o link
  assert.equal(pairingState(p, 1, T0 + 301000), "expired");
  assert.equal(pairingState(p, 0, T0 + 301000), "expired");
});

test("deviceTitle: nunca vazio", () => {
  assert.equal(deviceTitle({ name: "  iPhone — Safari " }), "iPhone — Safari");
  assert.equal(deviceTitle({ name: "   " }), "Celular");
});

test("isAppPairing: só o link do app com a marca do Studio", () => {
  assert.equal(isAppPairing(null), false);
  assert.equal(isAppPairing({ link: "https://x/#pair=a" }), false);
  assert.equal(isAppPairing({ link: "https://x/#pair=a", app: true }), false); // Studio antigo
  assert.equal(isAppPairing({ link: "bethstudio://pair?domain=x&token=a", app: true }), true);
});

test("isUniversalPairLink: o QR único é o link https com #pair=", () => {
  assert.equal(isUniversalPairLink("https://phone.bethstudio.dev/#pair=AbC_d-12345678901234567"), true);
  assert.equal(isUniversalPairLink("https://phone.bethstudio.dev#pair=AbC_d-12345678901234567"), true);
  assert.equal(isUniversalPairLink("bethstudio://pair?domain=phone.bethstudio.dev&token=abc"), false);
  assert.equal(isUniversalPairLink("http://phone.bethstudio.dev/#pair=abc"), false);
  assert.equal(isUniversalPairLink("https://phone.bethstudio.dev/?pair=abc"), false);
  assert.equal(isUniversalPairLink("https://x/#pair="), false);
});

test("connectMode: esperando, passo a passo sem acesso, QR com acesso", () => {
  assert.equal(connectMode(null), "loading");
  assert.equal(connectMode({ configured: false }), "steps");
  assert.equal(connectMode({ configured: true }), "qr");
});

test("accessStatusLine: Cloudflare, servidor próprio, conectando, caído", () => {
  assert.equal(accessStatusLine(null), "");
  assert.equal(accessStatusLine({ domain: "", configured: false, link: "off" }), "Acesso do celular ainda não configurado.");
  assert.equal(
    accessStatusLine({ domain: "phone.bethstudio.dev", configured: true, link: "up", mode: "cloudflare" }),
    "Conectado pela Cloudflare · phone.bethstudio.dev",
  );
  assert.equal(
    accessStatusLine({ domain: "beth.exemplo.com", configured: true, link: "up", mode: "proxy" }),
    "Conectado pelo servidor próprio · beth.exemplo.com",
  );
  assert.equal(accessStatusLine({ domain: "beth.exemplo.com", configured: true, link: "up" }), "Conectado pelo servidor próprio · beth.exemplo.com");
  assert.match(accessStatusLine({ domain: "x.com", configured: true, link: "connecting", mode: "cloudflare" }), /^Conectando pela Cloudflare/);
  assert.match(accessStatusLine({ domain: "x.com", configured: true, link: "down", mode: "proxy" }), /^Desconectado pelo servidor próprio · x\.com/);
});

test("shouldAutoPair: uma vez por abertura, só com o acesso pronto", () => {
  const base = { configured: true, hasPairing: false, autoDone: false, busy: false };
  assert.equal(shouldAutoPair(base), true);
  assert.equal(shouldAutoPair({ ...base, configured: false }), false); // sem acesso: passo a passo
  assert.equal(shouldAutoPair({ ...base, hasPairing: true }), false); // já tem QR (mesmo vencido: "Gerar outro")
  assert.equal(shouldAutoPair({ ...base, autoDone: true }), false); // nada de laço depois de vencer ou cancelar
  assert.equal(shouldAutoPair({ ...base, busy: true }), false);
});

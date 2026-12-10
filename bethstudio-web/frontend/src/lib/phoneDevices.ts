// Configurações → Celular → Aparelhos: lógica pura (relógio, estados do QR).

export type PhoneDevice = {
  id: string;
  name: string;
  created: string;
  last_used: string;
  last_ip: string;
};

export type DevicesView = {
  devices: PhoneDevice[];
  pending: number;
  configured: boolean;
  domain: string;
};

export type Pairing = {
  link: string;
  qr: string;
  expires_at: string;
  /** QR para o app nativo (bethstudio://pair?domain=&token=); Studio antigo não manda. */
  app?: boolean;
};

/** O QR é para o app iOS/Android (e não para abrir no navegador)? */
export function isAppPairing(p: Pick<Pairing, "link" | "app"> | null): boolean {
  if (!p) return false;
  return p.app === true && p.link.startsWith("bethstudio://pair?");
}

/** "agora", "há 5 min", "há 3 h", "há 2 dias". */
export function agoLabel(iso: string, now: number): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "—";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return "agora";
  const m = Math.floor(s / 60);
  if (m < 60) return `há ${m} min`;
  const h = Math.floor(m / 60);
  if (h < 24) return `há ${h} h`;
  const d = Math.floor(h / 24);
  return d === 1 ? "há 1 dia" : `há ${d} dias`;
}

/** Tempo que falta para o link vencer, "4:32"; null quando já venceu. */
export function countdownLabel(expiresAt: string, now: number): string | null {
  const t = Date.parse(expiresAt);
  if (Number.isNaN(t)) return null;
  const s = Math.ceil((t - now) / 1000);
  if (s <= 0) return null;
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/**
 * Estado do quadro "Conectar celular".
 * idle: sem QR; waiting: QR valendo e ninguém usou; used: o link foi usado
 * (pendentes zerou antes de vencer); expired: venceu sem uso.
 */
export type PairingState = "idle" | "waiting" | "used" | "expired";

export function pairingState(p: Pairing | null, pending: number, now: number): PairingState {
  if (!p) return "idle";
  const expired = countdownLabel(p.expires_at, now) === null;
  if (pending > 0) return expired ? "expired" : "waiting";
  return expired ? "expired" : "used";
}

/** Nome do aparelho para a lista: nunca vazio. */
export function deviceTitle(d: Pick<PhoneDevice, "name">): string {
  return d.name.trim() || "Celular";
}

/** GET /api/phone/setup: o que o topo da página Celular precisa. */
export type PhoneAccess = {
  domain: string;
  configured: boolean;
  link: "off" | "connecting" | "up" | "down";
  mode?: "proxy" | "cloudflare";
};

/**
 * O QR único da página: https://<domínio>/#pair=<token>. Serve aos dois: o app
 * (botão "Escanear QR code", parsePairLink aceita este formato desde a 0.2.6) e
 * a câmera do iPhone, que abre o link no Safari e entra pela página do celular.
 */
export function isUniversalPairLink(link: string): boolean {
  return /^https:\/\/[^/?#\s]+\/?#pair=[A-Za-z0-9_-]+$/.test(link);
}

/** Linha curta abaixo do QR: por onde o celular chega e em que endereço. */
export function accessStatusLine(a: PhoneAccess | null): string {
  if (!a) return "";
  if (!a.configured) return "Acesso do celular ainda não configurado.";
  const via = a.mode === "cloudflare" ? "pela Cloudflare" : "pelo servidor próprio";
  const at = a.domain ? ` · ${a.domain}` : "";
  if (a.link === "up") return `Conectado ${via}${at}`;
  if (a.link === "connecting") return `Conectando ${via}${at}…`;
  return `Desconectado ${via}${at}. O PC tenta de novo sozinho.`;
}

/** O que o quadro "Conectar celular" mostra: esperando a API, o passo a passo ou o QR. */
export function connectMode(view: Pick<DevicesView, "configured"> | null): "loading" | "steps" | "qr" {
  if (!view) return "loading";
  return view.configured ? "qr" : "steps";
}

/**
 * Gera o QR sozinho? Só uma vez por abertura da página, com o acesso pronto e
 * sem QR na tela. Quando o QR vence, a pessoa toca em "Gerar outro" (nada de
 * gerar em laço).
 */
export function shouldAutoPair(s: { configured: boolean; hasPairing: boolean; autoDone: boolean; busy: boolean }): boolean {
  return s.configured && !s.hasPairing && !s.autoDone && !s.busy;
}

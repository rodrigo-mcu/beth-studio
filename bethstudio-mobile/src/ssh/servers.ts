// Servidores SSH: os que vêm do PC (bethstudio-web/docs/phone-ssh-api.md) e os criados neste celular. Puro.

export const FORMAT = 1;

export interface Fingerprint {
  tipo: string;
  sha256: string;
}

export interface SshServer {
  nome: string;
  endereco: string;
  porta: number;
  /** "" = perguntar ao conectar */
  usuario: string;
  grupo?: string;
  cor?: string;
}

export interface PcServer extends SshServer {
  /** Chaves do servidor que a pessoa já aceitou no PC. Servem para comparar na tela, nunca para aceitar sozinho. */
  impressoes?: Fingerprint[];
  /** O servidor depende de algo que o app ainda não faz (um salto, por exemplo). */
  nao_suportado?: boolean;
}

export interface OwnServer extends SshServer {
  id: string;
}

export interface ListedServer extends PcServer {
  id: string;
  origem: "celular" | "pc";
  /** só nos do celular: o PC tem o mesmo servidor, que não aparece de novo */
  tambemNoPc?: boolean;
}

const text = (v: unknown, max: number): string => (typeof v === "string" && v.length <= max ? v.trim() : "");

function parseServer(v: unknown): PcServer | null {
  if (!v || typeof v !== "object") return null;
  const o = v as Record<string, unknown>;
  const endereco = text(o.endereco, 253);
  const porta = o.porta;
  if (!/^[A-Za-z0-9_.:-]+$/.test(endereco) || typeof porta !== "number" || !Number.isInteger(porta) || porta < 1 || porta > 65535) return null;
  const s: PcServer = { nome: text(o.nome, 500) || endereco, endereco, porta, usuario: text(o.usuario, 128) };
  const grupo = text(o.grupo, 500);
  if (grupo) s.grupo = grupo;
  if (typeof o.cor === "string" && /^#[0-9a-f]{6}$/i.test(o.cor)) s.cor = o.cor;
  const keys = (Array.isArray(o.impressoes) ? o.impressoes : []).flatMap((k: Partial<Fingerprint> | null) => {
    const sha256 = text(k?.sha256, 60);
    return /^SHA256:[A-Za-z0-9+/]{43}$/.test(sha256) ? [{ tipo: text(k?.tipo, 60), sha256 }] : [];
  });
  if (keys.length) s.impressoes = keys;
  if (o.nao_suportado === true) s.nao_suportado = true;
  return s;
}

/** A resposta do PC, campo a campo: o que não está no contrato não é guardado. "newer" = formato que este app não conhece. */
export function parsePcList(raw: unknown): PcServer[] | "newer" | null {
  const o = raw as { versao?: unknown; servidores?: unknown } | null;
  if (!o || typeof o !== "object" || typeof o.versao !== "number") return null;
  if (o.versao !== FORMAT) return "newer";
  if (!Array.isArray(o.servidores)) return null;
  return o.servidores.map(parseServer).filter((s) => s !== null);
}

const address = (s: SshServer) => `${s.endereco.trim().toLowerCase().replace(/^\[|\]$|\.$/g, "")} ${s.porta}`;

/** O mesmo servidor? Maiúsculas contam no usuário; sem usuário, vale o endereço. */
export function sameServer(a: SshServer, b: SshServer): boolean {
  return address(a) === address(b) && (a.usuario === b.usuario || !a.usuario || !b.usuario);
}

/**
 * A lista da tela: primeiro os deste celular, que nunca mudam nem somem por causa do PC, depois os que só o PC tem.
 * A parte do PC é sempre a última resposta inteira: o que saiu de lá sai daqui.
 */
export function mergeServers(own: readonly OwnServer[], pc: readonly PcServer[]): ListedServer[] {
  const mine = own.map((s): ListedServer => {
    const twin = pc.find((p) => sameServer(s, p));
    return { ...s, origem: "celular", ...(twin && { tambemNoPc: true, ...(twin.impressoes && { impressoes: twin.impressoes }) }) };
  });
  const rest: ListedServer[] = [];
  for (const p of pc) {
    const id = `pc:${p.usuario}@${address(p)}`;
    if (own.some((s) => sameServer(s, p)) || rest.some((r) => r.id === id)) continue;
    rest.push({ ...p, id, origem: "pc" });
  }
  return [...mine, ...rest];
}

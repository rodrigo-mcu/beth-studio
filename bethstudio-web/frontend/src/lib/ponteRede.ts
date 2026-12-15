// Ponte entre PCs na rede local (ponte_rede.go): tipos da tela e as contas
// que não dependem do React (testadas em tests/ponteRede.test.ts).

export type RedeAllow = { panes?: number[]; names?: string[]; ids?: string[]; state?: boolean };

export type RedeAgent = { key: string; name: string; tool?: string; folder?: string; online: boolean; seen?: number };

export type RedePeer = {
  id: string;
  name: string;
  prefix: string;
  /** pareado | digitar (falta você digitar o código dele) | esperando (falta ele digitar o seu) | desfeito */
  state: string;
  addr: string;
  seen?: number;
  paired_at?: number;
  err?: string;
  /** o código deste PC para o outro digitar (estado "esperando") */
  code?: string;
  code_exp?: number;
  allow: RedeAllow;
  agents: RedeAgent[];
  fp: string;
};

/** Um terminal ou agente daqui, para liberar. */
export type RedeLocalRow = { id?: string; name: string; tool?: string; online: boolean; pane?: number; term?: string; folder?: string };

export type RedeView = {
  on: boolean;
  name: string;
  port: number;
  id?: string;
  fp?: string;
  listening: boolean;
  err?: string;
  addrs: string[];
  platform: string;
  offer?: string;
  offer_exp?: number;
  peers: RedePeer[];
  local: RedeLocalRow[];
};

export type RedeFound = { id: string; name: string; addr: string; paired: boolean };

export const REDE_OFF: RedeView = { on: false, name: "", port: 47931, listening: false, addrs: [], platform: "", peers: [], local: [] };

/** O mesmo normKey do Go: só letras e números, minúsculas, sem acento. */
export function redeKey(s: string): string {
  return s
    .toLowerCase()
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/[^a-z0-9]/g, "");
}

/** O que a pessoa digitou vira o código ("abcd efgh" -> "ABCD-EFGH"). */
export function redeCode(s: string): string {
  const c = s.toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
  return c.length > 4 ? `${c.slice(0, 4)}-${c.slice(4)}` : c;
}

export function redeCodeOK(s: string): boolean {
  return s.toUpperCase().replace(/[^A-Z0-9]/g, "").length === 8;
}

/** Como a linha está liberada para o PC: por terminal, nome ou id (vazio = não está). */
export function redeAllowedBy(row: RedeLocalRow, al: RedeAllow): ("pane" | "name" | "id")[] {
  const out: ("pane" | "name" | "id")[] = [];
  if (row.pane && (al.panes ?? []).includes(row.pane)) out.push("pane");
  const names = (al.names ?? []).map(redeKey).filter(Boolean);
  if (names.includes(redeKey(row.name)) || (row.term && names.includes(redeKey(row.term)))) out.push("name");
  if (row.id && (al.ids ?? []).includes(row.id)) out.push("id");
  return out;
}

/** O nome que "liberar pelo nome" guarda: o do terminal, senão o do agente. */
export function redeNameOf(row: RedeLocalRow): string {
  return (row.term || row.name).trim();
}

export type RedeAllowReq = { peer: string; kind: "pane" | "name" | "id" | "state"; value: string; on: boolean };

/**
 * Os pedidos para ligar ou desligar uma linha. Ligar: pelo nome (byName), senão
 * pelo terminal, senão pelo id do agente. Desligar: tira todas as formas.
 */
export function redeToggleReqs(peer: string, row: RedeLocalRow, al: RedeAllow, on: boolean, byName: boolean): RedeAllowReq[] {
  if (!on) {
    return redeAllowedBy(row, al).map((kind) => ({
      peer,
      kind,
      value: kind === "pane" ? String(row.pane) : kind === "id" ? row.id! : (al.names ?? []).find((n) => redeKey(n) === redeKey(row.name) || (row.term ? redeKey(n) === redeKey(row.term) : false)) ?? redeNameOf(row),
      on: false,
    }));
  }
  if (byName) return [{ peer, kind: "name", value: redeNameOf(row), on: true }];
  if (row.pane) return [{ peer, kind: "pane", value: String(row.pane), on: true }];
  if (row.id) return [{ peer, kind: "id", value: row.id, on: true }];
  return [{ peer, kind: "name", value: redeNameOf(row), on: true }];
}

/** O estado de um PC, para a pessoa. */
export function redeStateText(p: Pick<RedePeer, "state" | "err" | "name">): string {
  switch (p.state) {
    case "pareado":
      return p.err ? "pareado · fora do ar agora (as mensagens ficam guardadas)" : "pareado · no ar";
    case "digitar":
      return `falta você digitar o código que aparece no PC de ${p.name}`;
    case "esperando":
      return `falta ${p.name} digitar o código deste PC`;
    case "desfeito":
      return `${p.name} desfez o pareamento`;
  }
  return p.state;
}

/** "vale até 14:32" */
export function redeUntil(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  return `vale até ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

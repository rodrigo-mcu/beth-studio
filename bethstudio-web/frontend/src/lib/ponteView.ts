// Contas da tela Configurações › Ponte de agentes e › Ponte entre PCs que não
// dependem do React (testadas em tests/ponteView.test.ts).

import type { RedeAllow, RedePeer } from "./ponteRede";

/** Lado de um agente na ponte: windows | wsl | mac (ponte_mac.go) | rede (outro PC). */
export type PonteSide = "windows" | "wsl" | "mac" | "rede";

/** Os lados deste computador que se registram no Claude pela tela. */
export function ponteLocalSides(platform: string, distros: string[]): ("windows" | "wsl" | "mac")[] {
  if (platform === "darwin") return ["mac"];
  if (platform === "linux") return [];
  return distros.length > 0 ? ["windows", "wsl"] : ["windows"];
}

export const PONTE_SIDE_LABEL: Record<PonteSide, string> = { windows: "Windows", wsl: "WSL", mac: "Mac", rede: "de outro PC" };

/** "3 Windows · 2 WSL · 1 de outro PC" (só os lados com alguém). */
export function ponteCountsText(agents: { side: string; online?: boolean }[]): string {
  const n: Record<string, number> = {};
  for (const a of agents) {
    if (a.online === false) continue;
    n[a.side] = (n[a.side] ?? 0) + 1;
  }
  return (["windows", "wsl", "mac", "rede"] as PonteSide[])
    .filter((s) => n[s])
    .map((s) => `${n[s]} ${PONTE_SIDE_LABEL[s]}`)
    .join(" · ");
}

/** "Ponte ligada — 5 agentes na ponte" */
export function ponteHeadline(enabled: boolean, online: number): string {
  if (!enabled) return "Ponte desligada";
  if (online === 0) return "Ponte ligada — nenhum agente na ponte agora";
  return `Ponte ligada — ${online} agente${online > 1 ? "s" : ""} na ponte`;
}

/**
 * Falta registrar em algum lado? Só conta o que já foi conferido: "off"
 * (não registrado), "broken" ou "error". Verificando ou WSL parado não conta.
 */
export function ponteNeedsSetup(states: Record<string, string | null | undefined>, sides: string[]): boolean {
  return sides.some((s) => {
    const st = states["reg:" + s];
    return st === "off" || st === "broken" || st === "error";
  });
}

/** Quantos terminais e agentes daqui estão liberados para um PC pareado. */
export function redeAllowedCount(al: RedeAllow): number {
  return (al.panes?.length ?? 0) + (al.names?.length ?? 0) + (al.ids?.length ?? 0);
}

/** O resumo de um PC pareado no cartão de estado. */
export function redePeerLine(p: Pick<RedePeer, "state" | "err" | "allow" | "agents" | "name">): { online: boolean; text: string } {
  if (p.state !== "pareado") {
    const t: Record<string, string> = { digitar: "falta digitar o código dele", esperando: "falta ele digitar o código deste PC", desfeito: "desfez o pareamento" };
    return { online: false, text: t[p.state] ?? p.state };
  }
  const online = !p.err;
  const lib = redeAllowedCount(p.allow);
  const theirs = p.agents.length;
  const parts = [
    online ? "no ar" : "fora do ar",
    lib === 0 ? "nenhum terminal liberado" : `${lib} liberado${lib > 1 ? "s" : ""} daqui`,
    `${theirs} de lá`,
  ];
  return { online, text: parts.join(" · ") };
}

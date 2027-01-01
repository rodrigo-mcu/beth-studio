// Denúncia de uma resposta. O destino é `expo.extra.iaReportUrl` no app.json (HTTPS). Vazio = ainda não há
// para onde enviar: a tela diz isso e nada sai do aparelho.

import type { HttpClient } from "@/voice/api";

export const REASONS = ["Conteúdo sexual", "Ódio ou assédio", "Violência ou automutilação", "Informação perigosa", "Outro"] as const;
export const MAX_EXCERPT = 2000;

export interface Report {
  motivo: string;
  /** só o que a pessoa viu e deixou no campo */
  trecho: string;
  comentario: string;
  provedor: string;
  modelo: string;
  app: string;
}

export function reportUrl(extra: unknown): string | null {
  const v = (extra as { iaReportUrl?: unknown } | null | undefined)?.iaReportUrl;
  return typeof v === "string" && /^https:\/\/[a-z0-9.-]+\.[a-z]{2,}(\/\S*)?$/i.test(v) ? v : null;
}

/** null = recebida. Só um 2xx do destino conta como enviada. */
export async function sendReport(http: Pick<HttpClient, "request">, url: string, r: Report): Promise<string | null> {
  try {
    const res = await http.request({ url, method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(r) });
    return res.status >= 200 && res.status < 300 ? null : `A denúncia não foi recebida (erro ${res.status}). Tente de novo.`;
  } catch {
    return "Sem conexão. A denúncia não foi enviada.";
  }
}

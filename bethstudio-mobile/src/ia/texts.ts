// Frases e valores da conversa com IA. Puro.

import type { Lang } from "@/i18n/lang";
import type { PermissionView } from "@/shared/permission";
import type { Ask, Catalog, Message, Model, Provider, Spend } from "./types";

/** "US$ 5", "US$ 0,38", "US$ 0,0012". */
export function usd(v: number): string {
  if (!Number.isFinite(v) || v <= 0) return "US$ 0";
  if (v < 0.0001) return "menos de US$ 0,0001";
  const s = v < 0.01 ? v.toFixed(4) : Number.isInteger(v) ? String(v) : v.toFixed(2);
  return `US$ ${s.replace(".", ",")}`;
}

/** Preço de tabela, sem arredondar: "US$ 2", "US$ 0,10", "US$ 0,037". */
function price(v: number): string {
  const s = String(Math.round(v * 10_000) / 10_000);
  const [int, dec = ""] = s.split(".");
  return `US$ ${int}${dec ? `,${dec.padEnd(2, "0")}` : ""}`;
}

/** "Groq, Mistral ou MiniMax": de quem serve a chave. Sem a lista (PC anterior), os dois primeiros. */
export function acceptedText(c: Catalog | null): string {
  const names = c?.aceitos?.length ? c.aceitos : ["Anthropic", "OpenAI"];
  return names.length > 1 ? `${names.slice(0, -1).join(", ")} ou ${names[names.length - 1]}` : names[0]!;
}

/** Com o que esta origem é paga, ao lado do nome no topo. Numa conta logada o nome já diz. */
export const paidBy = (p: Provider) => (p.tipo === "conta" ? "" : p.tipo === "provedor" ? "Claude Studio" : "chave de API");

/** Os modelos que têm todas as palavras procuradas, no nome ou no id. */
export function findModels(ms: Model[], query: string): Model[] {
  const words = query.toLocaleLowerCase().split(/\s+/).filter(Boolean);
  return words.length ? ms.filter((m) => words.every((w) => `${m.nome} ${m.id}`.toLocaleLowerCase().includes(w))) : ms;
}

/** "US$ 2 de entrada e US$ 10 de saída", por 1 milhão de tokens. */
export function priceText(m: Model): string {
  if (m.entrada === undefined || m.saida === undefined) return "preço não informado";
  const base = `${price(m.entrada)} de entrada e ${price(m.saida)} de saída`;
  if (!m.longo_acima) return base;
  return `${base}; acima de ${Math.round(m.longo_acima / 1000)} mil tokens, ${price(m.longo_entrada ?? 0)} e ${price(m.longo_saida ?? 0)}`;
}

export function dateText(iso: string): string {
  const [y, m, d] = iso.split("-");
  return d && m && y ? `${d}/${m}/${y}` : iso;
}

export function spendText(s: Spend): string {
  const open = s.reservado_usd > 0 ? ` (mais ${usd(s.reservado_usd)} reservados)` : "";
  return `Este mês: ${usd(s.gasto_usd)}${open} de ${usd(s.limite_usd)}`;
}

/** Por que a resposta está incompleta; null = completa ou em andamento. */
export function replyNote(m: Message): string | null {
  switch (m.estado) {
    case "parada":
      if (m.cota) return "Você parou.";
      return m.pode_ter_cobrado ? "Você parou. O que já tinha sido gerado pode ser cobrado." : "Você parou antes de começar. Nada foi cobrado.";
    case "falhou":
      return m.erro || "Não deu certo.";
    case "interrompida":
      return `${m.erro || "A resposta foi interrompida."}${m.pode_ter_cobrado ? " Pode ter sido cobrada." : ""}`;
    case "pronta":
      if (m.nota === "tamanho") return "A resposta chegou ao tamanho máximo.";
      if (m.nota === "contexto") return "A conversa encheu o modelo. Comece uma nova.";
      if (m.nota === "recusa") return "O modelo não quis responder a isto.";
  }
  return null;
}

/** O cartão de Permitir/Negar de uma ferramenta: o que ela recebe aparece inteiro. */
export const askView = (a: Ask): PermissionView => ({
  id: a.id,
  question: a.servidor ? `Permitir usar ${a.servidor}?` : "Permitir usar esta ferramenta?",
  tool: a.ferramenta,
  body: a.detalhe || "Sem dados extras.",
  others: [],
  answered: false,
});

/** Vale para a ferramenta do cartão, até a conversa fechar no PC. */
export const sessionLabel = (l: Lang) => (l === "pt" ? "Permitir nesta conversa" : "Allow in this conversation");

/** "Tentar de novo" no lugar de "Gerar de novo". */
export const broken = (m: Message) => m.estado === "falhou" || m.estado === "interrompida";

/**
 * Onde cortar o texto que está chegando: o começo não muda mais e não é desenhado de novo. Corta numa linha
 * em branco fora de bloco de código.
 */
export function splitStable(text: string): [string, string] {
  let cut = 0;
  let fence: string | null = null;
  let pos = 0;
  for (const line of text.split("\n")) {
    const end = pos + line.length + 1;
    const f = /^\s{0,3}(`{3,}|~{3,})/.exec(line)?.[1];
    if (f) fence = fence === null ? f : f[0] === fence[0] && f.length >= fence.length ? null : fence;
    else if (fence === null && !line.trim() && end <= text.length) cut = end;
    pos = end;
  }
  return [text.slice(0, cut), text.slice(cut)];
}

export function whenText(ms: number, now: number): string {
  const d = new Date(ms);
  const z = (n: number) => String(n).padStart(2, "0");
  if (new Date(now).toDateString() === d.toDateString()) return `${z(d.getHours())}:${z(d.getMinutes())}`;
  return `${z(d.getDate())}/${z(d.getMonth() + 1)}${new Date(now).getFullYear() === d.getFullYear() ? "" : `/${d.getFullYear()}`}`;
}

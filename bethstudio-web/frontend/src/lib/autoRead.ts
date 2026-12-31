// "Ler sozinho quando o agente terminar" (phone/Listen.tsx): o que é novo desde a última olhada.
// Só lê o que aconteceu com a página na tela: ler ao voltar para ela pararia a música ou o vídeo
// de outro app só por abrir o Beth Studio.

export interface Seen {
  reply: string;
  menu: string;
}

export interface AutoStep {
  seen: Seen;
  reply: boolean;
  menu: boolean;
}

/** away: a página saiu da tela desde a última olhada. */
export function autoStep(seen: Seen | null, now: Seen, busy: boolean, away: boolean): AutoStep {
  const quiet = (s: Seen): AutoStep => ({ seen: s, reply: false, menu: false });
  if (!seen) return quiet(now);
  // voltou com o agente ainda trabalhando: a resposta será lida quando ele terminar
  if (away) return quiet(busy ? { reply: seen.reply, menu: now.menu } : now);
  if (!busy || (now.menu && now.menu !== seen.menu)) {
    return { seen: now, reply: !!now.reply && now.reply !== seen.reply, menu: !!now.menu && now.menu !== seen.menu };
  }
  return quiet(now.menu ? seen : { ...seen, menu: "" });
}

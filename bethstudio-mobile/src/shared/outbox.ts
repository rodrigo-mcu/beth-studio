// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/outbox.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Envios do celular e do chat do PC: cada mensagem tem um estado que a pessoa vê (Enviando…, Na fila, Entregue ao
// PC, Não enviada) até aparecer na conversa. Sem React; testado em tests/phoneOutbox.test.ts.
//
// O PC confirma pela rota /api/phone/message (phone_message.go), que nunca digita duas vezes o
// mesmo id: por isso repetir é seguro. PC antigo, sem a rota (404): vai pelo WebSocket, como
// antes, e aí "enviada" não é confirmação. O texto nunca vai a log.

import { chatEnterDelayMs, isSlashCommand, type ChatItem, type ChatQueued } from "./chat";
import { runWithRetry } from "./retry";

export const OUTBOX_KEY = "bethphone.outbox";
export const MAX_PER_PANE = 20;
/** Tentativas por toque em Enviar (esperas de 2, 4 e 8 s entre elas, retry.ts). */
export const SEND_ATTEMPTS = 4;
/** Sem resposta neste prazo, a tentativa conta como falha de rede. */
export const SEND_TIMEOUT_MS = 15_000;
/** Confirmada e ausente da conversa e da fila por este tempo: avisa. */
export const LATE_MS = 30_000;
/** Comando "/" confirmado sai da tela depois disto: ele pode não virar mensagem. */
export const SLASH_MS = 8_000;
/** Na linha acima do campo (sem balões), "Entregue ao PC" fica este tempo. */
export const LINE_MS = 6_000;
/** Confirmada há mais que isto não é mais procurada. */
const DELIVERED_KEEP_MS = 60 * 60_000;
/** Não enviada fica guardada até isto, se a pessoa não resolver antes. */
const FAILED_KEEP_MS = 7 * 24 * 60 * 60_000;
const MAX_TOTAL = 100;
/** Folga entre a hora do PC no envio e a hora gravada na conversa. */
const CLOCK_SLACK_MS = 5_000;

export type OutState = "sending" | "delivered" | "failed";

export interface OutMsg {
  id: string;
  pane: number;
  /** links das imagens, um por linha, antes do texto */
  images: string[];
  /** o texto que vai ao terminal (com o prefixo de voz) */
  body: string;
  /** o que estava no campo, para Editar */
  edit: string;
  voice: boolean;
  /** texto enorme: vai num arquivo do PC, com uma instrução curta no lugar */
  long: boolean;
  /** o que foi digitado de fato, quando não é imagens + body */
  wire?: string;
  /** o agente do terminal tem conversa legível: a mensagem deve aparecer na conversa */
  chat: boolean;
  /** pasta do terminal no envio: depois de reiniciar o PC, o número pode ser de outro */
  cwd?: string;
  at: number;
  state: OutState;
  error?: string;
  /** o texto já está na caixa do PC; falta o Enter */
  pasted?: boolean;
  /** confirmação do PC: hora daqui e hora de lá */
  doneAt?: number;
  pcAt?: number;
  /** foi pelo WebSocket (PC antigo): sem confirmação */
  weak?: boolean;
  /** conversa e última mensagem na tela no momento do envio */
  session?: string;
  afterSeq?: number;
  /** última vez vista na fila do Claude */
  queuedAt?: number;
  /** comando do agente ("/compact"): vai como teclas, não como colagem; ausente = não se sabe (celular) */
  command?: boolean;
  /** espera entrar na fila do Studio: quem manda é a fila, não este envio */
  held?: boolean;
}

export type OutDraft = Pick<OutMsg, "pane" | "images" | "body" | "edit" | "voice" | "long" | "chat" | "cwd" | "session" | "afterSeq" | "command">;

/** Comando do agente: pode não virar mensagem. O chat do PC diz qual é; o celular julga pelo texto. */
const isCommand = (m: OutMsg) => m.command ?? isSlashCommand(m.body);

export const wireText = (m: OutMsg) => m.wire ?? [...m.images, ...(m.body ? [m.body] : [])].join("\n");

// ---- casar com a conversa ------------------------------------------------------------------

const IMG_KEY = "\u0001img";

/** Texto para comparar: sem espaços e quebras, sem lembretes injetados e sem as marcas de imagem. */
export function msgKey(text: string, images = 0): string {
  const t = text
    .normalize("NFC")
    .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/gi, "")
    .replace(/Imagem:\s+(?=!\[|\[Image[ :#]|\[imagem\])/g, "") // posto pelo Studio na colagem (paste_bang.go)
    .replace(/!\[[^\]]*\]\([^)]*\)|\[Image[ :#][^\]]*\]|\[imagem\]/gi, () => {
      images++;
      return "";
    })
    .replace(/\s+/g, "");
  return t || (images > 0 ? IMG_KEY : "");
}

export interface ChatSeen {
  session: string;
  items: ChatItem[];
  queued: ChatQueued[];
  hasOlder: boolean;
}

export interface Settled {
  /** já resolvidas (apareceram na conversa); seq = a mensagem que casou */
  gone: { id: string; seq?: number }[];
  queued: Set<string>;
}

/** Posição da mensagem da fila no arquivo (o id é "q<posição>"), comparável ao seq dos itens. */
const queuedSeq = (q: ChatQueued) => Number(q.id.slice(1)) || 0;

/**
 * Pode ser esta mensagem? Se a conversa estava na tela no envio, vale a ordem: tem de ser mais nova
 * que a última de lá. Senão, a hora do PC. Sem nenhuma das duas, não: melhor deixar um balão a mais
 * do que sumir com uma mensagem que não foi.
 */
function isAfter(m: OutMsg, session: string, seq: number, ts: string | undefined, clock: number | null): boolean {
  if (m.afterSeq != null && m.session === session) return seq > m.afterSeq;
  const t = Date.parse(ts ?? "");
  const from = m.pcAt ?? (clock == null ? NaN : m.at + clock);
  return t >= from - CLOCK_SLACK_MS;
}

/**
 * Confere os envios com a conversa. Cada mensagem da conversa resolve um envio só, do mais antigo
 * ao mais novo (duas iguais seguidas precisam de duas). clock: relógio do PC menos o daqui.
 */
export function settle(msgs: OutMsg[], chat: ChatSeen, clock: number | null, now: number): Settled {
  const out: Settled = { gone: [], queued: new Set() };
  if (!msgs.length) return out;
  const users = chat.items.filter((i) => i.kind === "user").map((i) => ({ i, key: msgKey(i.text ?? "", i.images) }));
  const queue = chat.queued.map((q) => ({ q, key: msgKey(q.text) }));
  const used = new Set<string>();
  const oldest = Date.parse(chat.items[0]?.ts ?? "");
  // as confirmadas primeiro: uma igual que falhou não toma a mensagem delas
  for (const m of [...msgs.filter((x) => x.state === "delivered"), ...msgs.filter((x) => x.state !== "delivered")]) {
    const key = msgKey(wireText(m));
    const fits = users.filter((u) => !used.has(u.i.id) && isAfter(m, chat.session, u.i.seq, u.i.ts, clock));
    // o Claude pode juntar várias da fila numa mensagem só: aí ela contém o texto
    const hit = fits.find((u) => u.key === key) ?? (m.state === "delivered" ? fits.find((u) => key.length >= 8 && u.key.includes(key)) : undefined);
    if (hit) {
      if (hit.key === key) used.add(hit.i.id);
      out.gone.push({ id: m.id, seq: hit.i.seq });
      continue;
    }
    const q = queue.find((e) => e.key === key && !used.has(e.q.id) && isAfter(m, chat.session, queuedSeq(e.q), e.q.ts, clock));
    if (q) {
      used.add(q.q.id);
      out.queued.add(m.id);
      continue;
    }
    if (m.state !== "delivered") continue;
    const otherSession = !!m.session && m.session !== chat.session; // /clear depois do envio
    const beforeWindow = chat.hasOlder && m.pcAt != null && oldest > m.pcAt; // rolou para fora do trecho lido
    const slashDone = isCommand(m) && now - (m.doneAt ?? now) >= SLASH_MS;
    if (otherSession || beforeWindow || slashDone) out.gone.push({ id: m.id });
  }
  return out;
}

/** Confirmada, fora da fila e ausente da conversa há tempo demais? polledAt: última leitura boa da conversa. */
export function isLate(m: OutMsg, polledAt: number): boolean {
  return m.state === "delivered" && !isCommand(m) && polledAt - Math.max(m.doneAt ?? polledAt, m.queuedAt ?? 0) >= LATE_MS;
}

export interface OutLabel {
  text: string;
  err?: boolean;
  /** por que falhou */
  detail?: string;
}

/** O que a pessoa lê embaixo do balão ou na linha acima do campo. */
export function outLabel(m: OutMsg, s: { queued?: boolean; late?: boolean; cwd?: string } = {}): OutLabel {
  // já está na fila do PC, mesmo que a confirmação do envio ainda não tenha voltado
  if (s.queued) return { text: "Na fila: o agente lê quando puder" };
  if (m.state === "sending") return { text: "Enviando…" };
  if (m.state === "failed") {
    const moved = !!m.cwd && !!s.cwd && m.cwd !== s.cwd;
    return { text: "Não enviada", err: true, detail: moved ? "A pasta deste terminal mudou: confira se é o mesmo antes de tentar de novo." : m.error };
  }
  const done = m.weak ? "Enviada ao PC" : "Entregue ao PC";
  return { text: s.late ? `${done}, mas ainda não apareceu na conversa` : done };
}

/** O envio que a linha acima do campo mostra: o que falhou primeiro, depois o que está indo, depois o último entregue. */
export function lineMsg(msgs: OutMsg[], now: number): OutMsg | null {
  return (
    msgs.find((m) => m.state === "failed") ??
    msgs.find((m) => m.state === "sending") ??
    [...msgs].reverse().find((m) => m.state === "delivered" && now - (m.doneAt ?? 0) < LINE_MS) ??
    null
  );
}

// ---- entrega -------------------------------------------------------------------------------

/** O que a entrega usa da conexão: a da página (lib/connection.ts) ou a do app nativo (src/chat). */
export interface OutConn {
  /** erro de HTTP sobe com `status` e `data` (o corpo); sem resposta, sobe sem `status` */
  api<T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T>;
  paste(pane: number, data: string): boolean;
  send(pane: number, data: string): boolean;
}
type Conn = OutConn;
type Sleep = (ms: number) => Promise<void>;
const realSleep: Sleep = (ms) => new Promise((r) => setTimeout(r, ms));

class SendError extends Error {
  /** retry.ts: "network" repete, "canceled" não */
  kind: "network" | "canceled";
  status?: number;
  pasted?: boolean;
  constructor(message: string, kind: "network" | "canceled", status?: number, pasted?: boolean) {
    super(message);
    this.kind = kind;
    this.status = status;
    this.pasted = pasted;
  }
}

const NO_ENTER = "O texto está na caixa do PC, mas o Enter não foi.";
const noLink = () => new SendError("Sem conexão com o PC.", "network");

async function post<T>(conn: Conn, path: string, body: unknown): Promise<T> {
  const ac = new AbortController();
  const t = setTimeout(() => ac.abort(), SEND_TIMEOUT_MS);
  try {
    return await conn.api<T>(path, body, ac.signal);
  } catch (e) {
    const { status, message, data } = e as { status?: number; message?: string; data?: { pasted?: boolean } };
    if (status == null) throw noLink();
    if (status === 401) throw new SendError("A senha deste celular venceu: entre de novo.", "canceled", status);
    const again = status >= 500 || status === 429 || status === 408;
    const text = data?.pasted ? NO_ENTER : message && !message.startsWith("HTTP ") ? message : "O PC não respondeu.";
    throw new SendError(text, again ? "network" : "canceled", status, data?.pasted);
  } finally {
    clearTimeout(t);
  }
}

export type QuickKind = "command" | "enter";

interface Attempt {
  id: string;
  pane: number;
  kind: "" | QuickKind;
  text: string;
  pasted?: boolean;
}

/** Uma tentativa. onPasted: o texto já está na caixa do PC (a próxima manda só o Enter). */
async function attempt(conn: Conn, a: Attempt, sleep: Sleep, onPasted: (v: boolean) => void): Promise<{ at?: number; weak?: boolean; again?: boolean }> {
  try {
    const r = await post<{ ok?: boolean; at?: number; again?: boolean }>(conn, "/api/phone/message", {
      id: a.id,
      pane_id: a.pane,
      text: a.text,
      kind: a.kind,
      pasted: a.pasted,
    });
    if (r.ok) return { at: r.at, again: r.again };
  } catch (e) {
    const err = e as SendError;
    if (err.pasted != null) onPasted(err.pasted);
    if (err.status !== 404) throw e;
  }
  // PC antigo: sem a rota, vai pelo WebSocket
  if (!a.pasted && a.kind !== "enter") {
    if (!(a.kind === "command" ? conn.send(a.pane, a.text) : conn.paste(a.pane, a.text))) throw noLink();
    onPasted(true);
    await sleep(a.kind === "command" ? 250 : chatEnterDelayMs(a.text));
  }
  if (!conn.send(a.pane, "\r")) throw new SendError(NO_ENTER, "network");
  return { weak: true };
}

// ---- lista ---------------------------------------------------------------------------------

export interface OutStore {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

export interface OutboxDeps {
  /** onde fica guardado; cada página tem a sua lista */
  key?: string;
  store: OutStore | null;
  now?: () => number;
  sleep?: Sleep;
  /** id novo, único (a rota aceita letras, números, "-" e "_", de 8 a 64) */
  newId: () => string;
  /** por que a que ainda ia não foi confirmada, ao reabrir */
  interrupted?: string;
}

const NONE: OutMsg[] = [];
export const BLOCKED = "A mensagem anterior está na caixa do PC sem o Enter. Resolva ela antes.";

export const INTERRUPTED = "A página fechou antes de o PC confirmar.";

/** O que estava guardado. A que ainda ia ("Enviando…") vira "Não enviada": só sai com um toque da pessoa. */
export function parseOutbox(raw: string | null, now: number, interrupted = INTERRUPTED): OutMsg[] {
  try {
    const v: unknown = JSON.parse(raw ?? "[]");
    if (!Array.isArray(v)) return [];
    return (v as OutMsg[])
      .filter(
        (m) =>
          m && typeof m.id === "string" && Number.isInteger(m.pane) && typeof m.body === "string" && typeof m.edit === "string" && typeof m.at === "number" &&
          Array.isArray(m.images) && ["sending", "delivered", "failed"].includes(m.state),
      )
      .filter((m) => (m.state === "delivered" ? now - (m.doneAt ?? 0) < DELIVERED_KEEP_MS : now - m.at < FAILED_KEEP_MS))
      .slice(-MAX_TOTAL)
      .map((m) => (m.state === "sending" ? { ...m, state: "failed", error: interrupted } : m));
  } catch {
    return [];
  }
}

export class Outbox {
  private msgs: OutMsg[];
  private byPane = new Map<number, OutMsg[]>();
  private subs = new Set<() => void>();
  private lanes = new Map<number, Promise<unknown>>();
  private store: OutStore | null;
  private key: string;
  private now: () => number;
  private sleep: Sleep;
  private newId: () => string;
  /** relógio do PC menos o deste celular (ms); null = ainda não se sabe */
  clock: number | null = null;

  constructor(d: OutboxDeps) {
    this.store = d.store;
    this.newId = d.newId;
    this.key = d.key ?? OUTBOX_KEY;
    this.now = d.now ?? Date.now;
    this.sleep = d.sleep ?? realSleep;
    let raw: string | null = null;
    try {
      raw = this.store?.getItem(this.key) ?? null;
    } catch {
      /* sem armazenamento */
    }
    this.msgs = parseOutbox(raw, this.now(), d.interrupted);
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };

  /** Envios deste terminal, na ordem (a mesma lista enquanto nada muda). */
  list(pane: number): OutMsg[] {
    let l = this.byPane.get(pane);
    if (!l) {
      l = this.msgs.filter((m) => m.pane === pane);
      if (!l.length) l = NONE;
      this.byPane.set(pane, l);
    }
    return l;
  }

  private set(msgs: OutMsg[]) {
    this.msgs = msgs;
    this.byPane.clear();
    try {
      this.store?.setItem(this.key, JSON.stringify(msgs));
    } catch {
      /* sem armazenamento (ou cheio): vale até recarregar a página */
    }
    this.subs.forEach((fn) => fn());
  }

  private patch(id: string, p: Partial<OutMsg>) {
    this.set(this.msgs.map((m) => (m.id === id ? { ...m, ...p } : m)));
  }

  private get(id: string) {
    return this.msgs.find((m) => m.id === id);
  }

  /** Põe na fila de saída e começa a mandar. */
  send(conn: Conn, d: OutDraft): string {
    const id = this.put({ ...d, state: "sending" });
    void this.inLane(d.pane, () => this.run(conn, id));
    return id;
  }

  /** Mostra a mensagem enquanto ela entra na fila do Studio; `enter` recusado vira "Não enviada", com o texto. */
  async hold(d: OutDraft, enter: () => Promise<void>): Promise<void> {
    const id = this.put({ ...d, state: "sending", held: true });
    try {
      await enter();
      this.set(this.msgs.filter((m) => m.id !== id));
    } catch (e) {
      this.patch(id, { state: "failed", error: `Não entrou na fila: ${(e as Error).message}.` });
    }
  }

  /** A fila do Studio acabou de mandar esta: fica como enviada até aparecer na conversa. */
  adopt(d: OutDraft, pcAt?: number): string {
    return this.put({ ...d, state: "delivered", doneAt: this.now(), pcAt });
  }

  private put(d: Omit<OutMsg, "id" | "at">): string {
    const id = this.newId();
    let next: OutMsg[] = [...this.msgs, { ...d, id, at: this.now() }];
    const mine = next.filter((m) => m.pane === d.pane);
    if (mine.length > MAX_PER_PANE) {
      // sai a mais antiga, de preferência uma que já chegou
      const old = mine.find((m) => m.state === "delivered") ?? mine.find((m) => m.state === "failed");
      if (old) next = next.filter((m) => m !== old);
    }
    this.set(next);
    return id;
  }

  /** Toque em "Tentar de novo": o mesmo id. */
  retry(conn: Conn, id: string) {
    const m = this.get(id);
    if (m?.state !== "failed" || m.held) return;
    this.patch(id, { state: "sending", error: undefined });
    void this.inLane(m.pane, () => this.run(conn, id));
  }

  /** Tira da lista (Editar, Dispensar). */
  take(id: string): OutMsg | undefined {
    const m = this.get(id);
    if (m && m.state !== "sending") this.set(this.msgs.filter((x) => x.id !== id));
    return m?.state === "sending" ? undefined : m;
  }

  /** Aplica o que settle encontrou. */
  settled(pane: number, session: string, s: Settled) {
    const now = this.now();
    for (const m of this.msgs) if (s.queued.has(m.id)) m.queuedAt = now; // só para isLate: não redesenha
    if (!s.gone.length) return;
    const gone = new Map(s.gone.map((g) => [g.id, g.seq]));
    const seqs = new Map<string, number>();
    for (const m of this.msgs) {
      const seq = gone.get(m.id);
      if (m.pane === pane && seq != null) seqs.set(msgKey(wireText(m)), Math.max(seq, seqs.get(msgKey(wireText(m))) ?? 0));
    }
    this.set(
      this.msgs
        .filter((m) => !gone.has(m.id))
        .map((m) => {
          // outra igual que ainda não apareceu não pode casar com a mesma mensagem depois
          const seq = m.pane === pane ? seqs.get(msgKey(wireText(m))) : undefined;
          if (seq == null) return m;
          return { ...m, session, afterSeq: m.session === session ? Math.max(seq, m.afterSeq ?? 0) : seq };
        }),
    );
  }


  /** Comando "/" ou só o Enter, depois do que já está saindo para este terminal. Falha vira erro. */
  quick(conn: Conn, pane: number, kind: QuickKind, text = ""): Promise<void> {
    const a: Attempt = { id: this.newId(), pane, kind, text };
    return this.inLane(pane, async () => {
      if (this.blocked(pane)) throw new Error(BLOCKED);
      await runWithRetry(() => attempt(conn, a, this.sleep, (v) => (a.pasted = v)), { maxAttempts: 2, sleep: this.sleep });
    });
  }

  private inLane<T>(pane: number, fn: () => Promise<T>): Promise<T> {
    const p = (this.lanes.get(pane) ?? Promise.resolve()).then(fn);
    this.lanes.set(
      pane,
      p.catch(() => undefined),
    );
    return p;
  }

  /** Outra mensagem ficou na caixa do PC sem o Enter: um texto novo colaria nela. */
  private blocked(pane: number, id?: string) {
    return this.msgs.some((m) => m.pane === pane && m.id !== id && m.state === "failed" && m.pasted);
  }

  private async run(conn: Conn, id: string) {
    const first = this.get(id);
    if (first?.state !== "sending") return; // a anterior falhou e levou esta junto
    if (this.blocked(first.pane, id)) return this.patch(id, { state: "failed", error: BLOCKED });
    try {
      let sentAt = 0;
      const r = await runWithRetry(
        async () => {
          await this.saveLong(conn, id);
          const m = this.get(id);
          if (!m) throw new SendError("cancelada", "canceled");
          sentAt = this.now();
          return attempt(conn, { id, pane: m.pane, kind: m.command ? "command" : "", text: wireText(m), pasted: m.pasted }, this.sleep, (pasted) => this.patch(id, { pasted }));
        },
        { maxAttempts: SEND_ATTEMPTS, sleep: this.sleep },
      );
      if (r.at && !r.again) this.clock = r.at - sentAt;
      this.patch(id, { state: "delivered", doneAt: this.now(), pcAt: r.at, weak: r.weak, pasted: undefined, error: undefined });
    } catch (e) {
      if (!this.get(id)) return; // apareceu na conversa enquanto a confirmação não vinha
      // as que esperavam atrás desta não passam na frente
      this.set(
        this.msgs.map((m) =>
          m.id === id
            ? { ...m, state: "failed", error: (e as Error).message }
            : m.pane === first.pane && m.state === "sending" && !m.held
              ? { ...m, state: "failed", error: "A mensagem anterior não foi enviada." }
              : m,
        ),
      );
    }
  }

  /**
   * Texto enorme: alguns agentes recusam a colagem. O PC grava num arquivo e vai só uma instrução
   * curta apontando para ele (como o Falar no desktop). Se o PC recusar, cola o texto mesmo.
   */
  private async saveLong(conn: Conn, id: string) {
    const m = this.get(id);
    if (!m?.long || m.wire != null) return;
    let text = m.body;
    try {
      text = (await post<{ text: string }>(conn, "/api/phone/text", { pane_id: m.pane, text: m.body, voice: m.voice })).text || text;
    } catch (e) {
      const err = e as SendError;
      if (err.kind === "network" && err.status !== 500) throw e;
    }
    this.patch(id, { wire: [...m.images, text].join("\n") });
  }
}

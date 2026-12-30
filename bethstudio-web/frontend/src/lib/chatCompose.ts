// Campo do chat: decisões puras do compositor (enviar ou enfileirar), anexos e a ponte entre o
// "Falar" (SpeakDialog) e o campo do chat. Testadas em tests/chatCompose.test.ts.
import { planUpload, type UploadPlan } from "./pasteMedia.ts";

/** Enter com texto: manda ao agente ou entra na fila (agente ocupado e fila ligada). */
export function sendDecision(o: { text: string; readOnly: boolean; busy: boolean; queueOn: boolean }): "none" | "send" | "queue" {
  if (o.readOnly || o.text.trim() === "") return "none";
  return o.busy && o.queueOn ? "queue" : "send";
}

/** O botão do canto: Parar (quadrado) com o agente ocupado e o campo vazio; senão Enviar/Enfileirar. */
export function primaryButton(o: { busy: boolean; hasText: boolean; queueOn: boolean }): "stop" | "send" | "queue" {
  if (o.hasText) return o.busy && o.queueOn ? "queue" : "send";
  return o.busy ? "stop" : "send";
}

export const ESC_BYTE = "\x1b";

/** "N na fila" do rodapé. */
export function queueBadge(n: number): string {
  return n > 0 ? `${n} na fila` : "";
}

export type AttachPlan = { kind: "image"; plan: UploadPlan } | { kind: "file"; plan: UploadPlan } | { error: string };

/** Imagem vira miniatura (paste-image); o resto vira chip com o nome (cópia salva + caminho). */
export function attachPlan(file: { type: string; name: string; size: number }): AttachPlan {
  const p = planUpload(file);
  if ("error" in p) return p;
  return { kind: p.endpoint === "/api/paste-image" ? "image" : "file", plan: p };
}

/** Só salva e devolve o caminho (nopaste=1): nada vai ao terminal. */
export function chatUploadURL(plan: UploadPlan, pane: number): string {
  const q = new URLSearchParams({ pane_id: String(pane), nopaste: "1" });
  if (plan.endpoint === "/api/paste-file") q.set("name", plan.name);
  return `${plan.endpoint}?${q.toString()}`;
}

/** Caminho do Windows no terminal WSL: C:\a\b -> /mnt/c/a/b; fora do WSL ou já POSIX, como veio. Com espaço, entre aspas. */
export function attachPathText(path: string, wsl: boolean): string {
  let p = path;
  const m = /^([A-Za-z]):[\\/](.*)$/.exec(path);
  if (wsl && m) p = `/mnt/${m[1].toLowerCase()}/${m[2].replace(/\\/g, "/")}`;
  return /\s/.test(p) ? `"${p}"` : p;
}

export const SPEAK_REQUEST = "bethstudio:chat-speak"; // chat -> App: abrir a janela Falar no histórico e nos ajustes, sem gravar
export const CHAT_DICTATE = "bethstudio:chat-dictate"; // App -> chat: gravar no campo (o "Falar" geral com o foco no chat)
export const CHAT_INSERT = "bethstudio:chat-insert"; // SpeakDialog -> chat: texto ditado para o cursor

export interface ChatInsertDetail {
  pane: number;
  text: string;
  /** o ditado sem o aviso de voz, e o aviso à parte (janela do Responder) */
  body?: string;
  notice?: string;
}

export function parseInsert(d: unknown): ChatInsertDetail | null {
  const x = d as Partial<ChatInsertDetail> | null;
  if (!x || typeof x.pane !== "number" || typeof x.text !== "string" || x.text.trim() === "") return null;
  const str = (v: unknown) => (typeof v === "string" && v.trim() ? v : undefined);
  return { pane: x.pane, text: x.text, ...(str(x.body) && { body: x.body, notice: str(x.notice) }) };
}

export function parseSpeakRequest(d: unknown): number | null {
  const x = d as { pane?: unknown } | null;
  return x && typeof x.pane === "number" ? x.pane : null;
}

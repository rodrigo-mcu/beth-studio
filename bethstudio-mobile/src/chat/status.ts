// A linha embaixo do nome do terminal: conexão, esperando você, trabalhando. Puro.

import { waitedFor } from "@/shared/phoneText";
import type { ChatSnapshot } from "./controller";

export type Tone = "muted" | "wait" | "ok";

export function statusLine(s: Pick<ChatSnapshot, "conn" | "waitingSince" | "permission" | "needsPage" | "model">, now: number): { text: string; tone: Tone } {
  if (s.conn !== "open") return { text: "Sem conexão com o PC", tone: "muted" };
  if (s.waitingSince !== null) return { text: `Esperando você ${waitedFor(s.waitingSince, now)}`, tone: "wait" };
  if (s.permission || s.needsPage) return { text: "Esperando você", tone: "wait" };
  if (s.model.state === "ok" && s.model.phase === "busy") return { text: "Trabalhando…", tone: "ok" };
  return { text: "Ao vivo", tone: "muted" };
}

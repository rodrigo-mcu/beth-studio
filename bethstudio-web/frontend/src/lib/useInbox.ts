import { useEffect, useRef, useState } from "react";
import type { Connection } from "./connection";
import { agentChatPhase, type AgentState } from "./agents";
import type { PaneInfo } from "./types";
import {
  INBOX_KEY,
  emptyInbox,
  inboxStep,
  markAllRead,
  markRead,
  parseInbox,
  screenPreview,
  serializeInbox,
  setPreview,
  textPreview,
  type InboxObs,
  type InboxState,
} from "./inbox";

const SCREEN_TAIL = 2400;
/** Espera a tela/transcrito acompanharem a mudança de fase antes de ler a prévia. */
const PREVIEW_DELAY_MS = 900;

interface LastReply {
  state: string;
  session?: string;
  text?: string;
}

function load(): InboxState {
  try {
    return parseInbox(localStorage.getItem(INBOX_KEY));
  } catch {
    return emptyInbox();
  }
}

/**
 * Caixa de não lidos (opcional, `on`): observa a fase de cada terminal com agente e
 * guarda quem terminou o turno ou espera você fora da tela. Desligada, não observa nada.
 */
export function useAgentInbox(
  conn: Connection,
  panes: PaneInfo[] | null,
  agents: AgentState,
  onScreen: Set<number>,
  on: boolean,
  rev: number,
) {
  const [s, setS] = useState<InboxState>(() => (on ? load() : emptyInbox()));
  const [visible, setVisible] = useState(() => typeof document === "undefined" || document.visibilityState === "visible");
  useEffect(() => {
    const f = () => setVisible(document.visibilityState === "visible");
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);

  const wasOn = useRef(on);
  useEffect(() => {
    if (on && !wasOn.current) setS(load());
    if (!on && wasOn.current) {
      setS(emptyInbox());
      try {
        localStorage.removeItem(INBOX_KEY);
      } catch {
        /* ignora */
      }
    }
    wasOn.current = on;
  }, [on]);

  useEffect(() => {
    if (!on || !panes) return;
    const obs: InboxObs[] = [];
    for (const p of panes) {
      if (!p.agent_name && !p.agent) continue;
      const screen = conn.lastScreenText(p.pane_id);
      const phase = agentChatPhase({
        title: p.title,
        screen: screen && screen.length > SCREEN_TAIL ? screen.slice(-SCREEN_TAIL) : screen,
        agentName: p.agent_name,
        agentFlag: p.agent,
        waiting: !!agents[p.pane_id],
      });
      obs.push({ pane: p.pane_id, phase, onScreen: visible && onScreen.has(p.pane_id), agent: p.agent_name || "agent" });
    }
    setS((prev) => {
      const next = inboxStep(prev, obs);
      // nada mudou: mantém o mesmo objeto (sem redesenho nem gravação)
      return JSON.stringify(next) === JSON.stringify(prev) ? prev : next;
    });
  }, [on, panes, agents, onScreen, visible, rev, conn]);

  // grava (só os itens; limitado em inbox.ts)
  useEffect(() => {
    if (!on || s.phases === null) return;
    const t = window.setTimeout(() => {
      try {
        localStorage.setItem(INBOX_KEY, serializeInbox(s));
      } catch {
        /* ignora */
      }
    }, 300);
    return () => window.clearTimeout(t);
  }, [s, on]);

  // prévia: transcrito do Claude (pronto) ou a tela (aguardando, e quando não há transcrito)
  const asked = useRef(new Map<number, number>());
  useEffect(() => {
    if (!on) return;
    for (const it of Object.values(s.items)) {
      if (it.preview !== undefined || asked.current.get(it.pane) === it.at) continue;
      asked.current.set(it.pane, it.at);
      const { pane, at, kind } = it;
      window.setTimeout(async () => {
        const fromScreen = () => screenPreview(conn.lastScreenText(pane));
        let text = kind === "waiting" ? fromScreen() : "";
        let session: string | undefined;
        if (!text) {
          try {
            const r = await conn.api<LastReply>("/api/chat/last", { pane });
            session = r.session || undefined;
            if (r.text) text = textPreview(r.text);
          } catch {
            /* exe antigo, celular ou sem sessão: fica a tela */
          }
        }
        if (!text) text = fromScreen();
        setS((prev) => (prev.items[pane]?.at === at ? setPreview(prev, pane, text, session) : prev));
      }, PREVIEW_DELAY_MS);
    }
  }, [s, on, conn]);

  return {
    state: s,
    markRead: (pane: number) => setS((prev) => markRead(prev, pane)),
    markAllRead: () => setS((prev) => markAllRead(prev)),
  };
}

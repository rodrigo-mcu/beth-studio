import { useEffect, useRef, useState } from "react";
import type { AgentState } from "./agents";
import { onScreenThrottled } from "./typingPriority";
import { agentLooksWorking, reasonLabel } from "./agents";
import type { PaneInfo } from "./types";
import { paneLabel } from "./panes";
import { agentRunning } from "./quotaResume";
import { detectQuotaStop, quotaStopBody, quotaStopStep, QUOTA_STOP_TITLE, type QuotaObs } from "./quotaStop";

// Avisos opcionais quando um agente passa a aguardar ou fica pronto
// (desligados por padrao; ligados em Aparencia geral / barra lateral).
// Preferencia por navegador (localStorage).

export interface NotifyPrefs {
  os: boolean; // notificacao do sistema (Notification API)
  sound: boolean;
  /** Também avisar quando o chat sai de “rodando” e fica pronto (sem esperar você). */
  ready: boolean;
  /** Avisar quando um agente para porque a cota/limite de uso acabou. */
  limit: boolean;
  /** Caixa de não lidos dos agentes na barra de abas (lib/inbox.ts). */
  inbox: boolean;
}

const KEY = "bethstudio-web.notify";

function readNotifyPrefs(): NotifyPrefs {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    return { os: !!v.os, sound: !!v.sound, ready: !!v.ready, limit: !!v.limit, inbox: !!v.inbox };
  } catch {
    return { os: false, sound: false, ready: false, limit: false, inbox: false };
  }
}

export function useNotifyPrefs(): [NotifyPrefs, (p: NotifyPrefs) => void] {
  const [p, setP] = useState<NotifyPrefs>(readNotifyPrefs);
  // mudou na janela separada de Configurações
  useEffect(() => {
    const f = (e: StorageEvent) => {
      if (e.key === KEY) setP(readNotifyPrefs());
    };
    window.addEventListener("storage", f);
    return () => window.removeEventListener("storage", f);
  }, []);
  const set = (n: NotifyPrefs) => {
    setP(n);
    try {
      localStorage.setItem(KEY, JSON.stringify(n));
    } catch {
      /* ignora */
    }
    if ((n.os || n.ready || n.limit) && typeof Notification !== "undefined" && Notification.permission === "default") {
      void Notification.requestPermission().catch(() => undefined);
    }
  };
  return [p, set];
}

let audio: AudioContext | null = null;
export function beep() {
  try {
    audio ??= new AudioContext();
    const o = audio.createOscillator();
    const g = audio.createGain();
    o.frequency.value = 880;
    g.gain.setValueAtTime(0.0001, audio.currentTime);
    g.gain.exponentialRampToValueAtTime(0.15, audio.currentTime + 0.02);
    g.gain.exponentialRampToValueAtTime(0.0001, audio.currentTime + 0.35);
    o.connect(g).connect(audio.destination);
    o.start();
    o.stop(audio.currentTime + 0.4);
  } catch {
    /* sem audio */
  }
}

export function osNotify(title: string, body: string, tag: string) {
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
  try {
    new Notification(title, { body, tag });
  } catch {
    /* sem notificacao */
  }
}

/** Dispara notificacao/som quando um pane PASSA a aguardar. */
export function useAgentAlerts(agents: AgentState, panes: PaneInfo[] | null, prefs: NotifyPrefs) {
  const prev = useRef<Set<number> | null>(null);
  const running = useRef<Set<number> | null>(null);
  useEffect(() => {
    const now = new Set(Object.keys(agents).map(Number));
    const before = prev.current;
    prev.current = now;
    if (!before) return; // primeira carga: nao avisa o que ja' estava
    const fresh = [...now].filter((p) => !before.has(p));
    if (fresh.length === 0 || (!prefs.os && !prefs.sound)) return;
    if (prefs.sound) beep();
    if (prefs.os) {
      for (const id of fresh.slice(0, 3)) {
        const info = panes?.find((p) => p.pane_id === id);
        osNotify(
          "Agente aguardando resposta",
          `${info ? paneLabel(info) : `Terminal ${id}`} — ${reasonLabel(agents[id])}`,
          `bethstudio-agent-${id}`,
        );
      }
    }
  }, [agents, panes, prefs]);

  // Rodando → pronto: título/tela deixam de indicar trabalho e não está aguardando.
  useEffect(() => {
    const next = new Set<number>();
    const becameReady: number[] = [];
    for (const p of panes ?? []) {
      const isAgent = !!(p.agent_name || p.agent);
      if (!isAgent) continue;
      const waiting = !!agents[p.pane_id];
      // Sem texto de tela aqui (só o título no snap); o título do Cursor com
      // status-indicators e o spinner do Claude bastam para o aviso.
      const working = agentLooksWorking(p.title);
      if (working && !waiting) next.add(p.pane_id);
      else if (running.current?.has(p.pane_id) && !waiting && !working) becameReady.push(p.pane_id);
    }
    const primed = running.current !== null;
    running.current = next;
    if (!primed || becameReady.length === 0 || !prefs.ready) return;
    if (prefs.sound) beep();
    for (const id of becameReady.slice(0, 3)) {
      const info = panes?.find((p) => p.pane_id === id);
      osNotify("Chat pronto", `${info ? paneLabel(info) : `Terminal ${id}`} — o agente terminou o turno`, `bethstudio-ready-${id}`);
    }
  }, [agents, panes, prefs]);
}

/** O que o aviso de cota precisa da conexão (só ouvir a tela dos panes). */
export interface ScreenSource {
  onScreen(paneId: number, fn: (s: { text?: string }) => void): () => void;
}

/**
 * Agente parou porque a cota/limite de uso acabou (opt-in, `prefs.limit`):
 * lê o final da tela dos panes com agente e avisa uma vez por episódio
 * (notificação do sistema + aviso curto no Studio + som, se ligado). Rearma
 * quando o agente volta a trabalhar. Só avisa; não faz mais nada.
 */
export function useQuotaStopAlerts(
  conn: ScreenSource,
  agentPaneIds: number[],
  panes: PaneInfo[] | null,
  prefs: NotifyPrefs,
  onNotice?: (msg: string) => void,
) {
  const panesRef = useRef(panes);
  panesRef.current = panes;
  const prefsRef = useRef(prefs);
  prefsRef.current = prefs;
  const noticeRef = useRef(onNotice);
  noticeRef.current = onNotice;
  const alerted = useRef<Set<number>>(new Set());
  const obs = useRef<Map<number, QuotaObs>>(new Map());
  const on = prefs.limit;
  useEffect(() => {
    if (!on) {
      alerted.current = new Set();
      obs.current = new Map();
      return;
    }
    const ids = new Set(agentPaneIds);
    for (const id of [...obs.current.keys()]) if (!ids.has(id)) obs.current.delete(id);
    const lastKey: Record<number, string> = {};
    const stops = agentPaneIds.map((id) =>
      onScreenThrottled(conn, id, (s) => {
        const text = s.text ?? "";
        const tail = text.length > 6000 ? text.slice(-6000) : text;
        const title = panesRef.current?.find((p) => p.pane_id === id)?.title ?? "";
        const key = title + "\u0000" + tail;
        if (lastKey[id] === key) return;
        lastKey[id] = key;
        // ✳ parado no título do Claude não é trabalho (o mesmo critério da fila de mensagens)
        obs.current.set(id, { pane: id, stop: detectQuotaStop(tail), working: agentRunning(title, tail) });
        const r = quotaStopStep(alerted.current, [...obs.current.values()]);
        alerted.current = r.alerted;
        if (r.alerts.length === 0) return;
        if (prefsRef.current.sound) beep();
        for (const a of r.alerts.slice(0, 3)) {
          const p = panesRef.current?.find((x) => x.pane_id === a.pane);
          const body = quotaStopBody(p ? paneLabel(p) : `Terminal ${a.pane}`, a.stop);
          osNotify(QUOTA_STOP_TITLE, body, `bethstudio-quota-${a.pane}`);
          noticeRef.current?.(body);
        }
      }),
    );
    return () => stops.forEach((stop) => stop());
  }, [conn, agentPaneIds, on]);
}

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Loader2, Pause, Play, Square, Volume2 } from "lucide-react";
import type { AgentMenu } from "@/lib/agentMenu";
import { applyPoll, EMPTY_CHAT, pollDelayMs, stateMessage, type ChatModel, type ChatPoll } from "@/lib/chat";
import type { Connection } from "@/lib/connection";
import { phoneChatRoute } from "@/lib/phoneChat";
import { RATES } from "@/lib/speaker";
import { afterLastAction, lastReply, menuChunks, menuSignature, speechChunks } from "@/lib/speakText";
import { setCloudFetcher } from "./cloudVoice";
import { loadAuto, PROBLEM_TEXT, readAloud, saveAuto, saveRate, speaker, syncReadingVoice, unlockVoice } from "./deviceVoice";

// "Ouvir": a resposta do agente na voz do aparelho. O texto vem da conversa gravada (a mesma do
// chat, phone_chat.go), não da tela do terminal. Nada da conversa vai a log.

export const useSpeaker = () => useSyncExternalStore(speaker.subscribe, speaker.getSnapshot);

/** O botão do topo e a leitura automática de um terminal. */
export function useListen(conn: Connection, pane: number, menu: AgentMenu | null, chatOpen: boolean) {
  const [auto, setAutoState] = useState(loadAuto);
  const [loading, setLoading] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  const model = useRef<ChatModel>(EMPTY_CHAT);
  const menuRef = useRef(menu);
  menuRef.current = menu;
  const chatOpenRef = useRef(chatOpen);
  chatOpenRef.current = chatOpen;
  const paneRef = useRef(pane);
  paneRef.current = pane;

  useEffect(() => {
    setCloudFetcher((text, pick, signal) => conn.postBlob("/api/voice/tts", { ...pick, text }, signal));
    // a voz pode ter sido trocada no PC: confere ao abrir e ao voltar para a página
    const sync = () => {
      if (document.visibilityState === "visible") void syncReadingVoice((path, body) => conn.api(path, body));
    };
    sync();
    document.addEventListener("visibilitychange", sync);
    return () => document.removeEventListener("visibilitychange", sync);
  }, [conn]);

  const poll = useCallback(async () => {
    const m = model.current;
    const next = applyPoll(m, await conn.api<ChatPoll>(phoneChatRoute("poll"), { pane, session: m.session, epoch: m.epoch, since: m.rev }));
    if (paneRef.current === pane) model.current = next;
    return next;
  }, [conn, pane]);

  // trocar de terminal, sair ou apagar a tela: para (o iPhone cala a página fora da tela)
  useEffect(() => {
    model.current = EMPTY_CHAT;
    setNote(null);
    const onHide = () => {
      if (document.visibilityState === "hidden") speaker.pause();
    };
    document.addEventListener("visibilitychange", onHide);
    return () => {
      document.removeEventListener("visibilitychange", onHide);
      speaker.stop();
      if (!chatOpenRef.current) void conn.api(phoneChatRoute("close"), { pane }).catch(() => undefined);
    };
  }, [conn, pane]);

  const listen = async () => {
    unlockVoice();
    setNote(null);
    setLoading(true);
    try {
      const [m] = await Promise.all([poll(), syncReadingVoice((path, body) => conn.api(path, body))]);
      if (paneRef.current !== pane) return;
      const reply = m.state === "ok" ? lastReply(m.items) : null;
      const chunks = [...(reply ? speechChunks(reply.text) : []), ...(menuRef.current ? menuChunks(menuRef.current) : [])];
      if (chunks.length) readAloud("reply", chunks);
      else setNote(m.state === "ok" ? "Ainda não há resposta para ler." : stateMessage(m.state));
    } catch {
      setNote("Sem conexão com o PC. Toque em Ouvir de novo.");
    } finally {
      setLoading(false);
    }
  };

  const setAuto = (on: boolean) => {
    if (on) unlockVoice();
    setAutoState(on);
    saveAuto(on);
  };

  // página recarregada com a leitura automática ligada: o primeiro toque em qualquer lugar libera a voz
  useEffect(() => {
    if (!auto) return;
    window.addEventListener("pointerup", unlockVoice, { once: true });
    return () => window.removeEventListener("pointerup", unlockVoice);
  }, [auto]);

  // o que já foi lido, ou já estava na tela quando a leitura automática começou
  const seen = useRef<{ reply: string; menu: string } | null>(null);
  useEffect(() => {
    if (!auto) return;
    seen.current = null;
    let stop = false;
    let timer = 0;
    const tick = async () => {
      const hidden = document.visibilityState === "hidden";
      if (!hidden) {
        try {
          const m = await poll();
          if (stop) return;
          if (m.state === "ok") {
            const reply = lastReply(m.items);
            const id = reply ? `${m.session}:${reply.id}` : "";
            const ask = menuSignature(menuRef.current);
            const busy = m.phase === "busy";
            if (!seen.current) seen.current = { reply: id, menu: ask };
            else if (!busy || (ask && ask !== seen.current.menu)) {
              const chunks: string[] = [];
              if (reply && id !== seen.current.reply) chunks.push(...speechChunks(reply.text));
              if (menuRef.current && ask !== seen.current.menu) chunks.push(...menuChunks(menuRef.current));
              seen.current = { reply: id, menu: ask };
              readAloud("reply", chunks, true);
            } else if (!ask) seen.current.menu = "";
          }
        } catch {
          /* sem rede agora: o próximo ciclo tenta de novo */
        }
      }
      if (!stop) timer = window.setTimeout(() => void tick(), pollDelayMs(model.current, hidden));
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
    };
  }, [auto, poll]);

  return { auto, setAuto, listen, loading, note, clearNote: () => setNote(null) };
}

/** Botão do topo: ouve a última resposta; lendo, para. */
export function ListenButton({ loading, onListen }: { loading: boolean; onListen: () => void }) {
  const active = useSpeaker().status !== "idle";
  return (
    <button type="button" className="p-icon-btn" aria-label={active ? "Parar de ler" : "Ouvir a resposta"} disabled={loading} onClick={active ? () => speaker.stop() : onListen}>
      {loading ? <Loader2 size={22} className="p-spin" /> : active ? <Square size={18} fill="currentColor" /> : <Volume2 size={22} />}
    </button>
  );
}

/** Ouvir uma resposta do chat, ao lado da hora. */
export function ListenBubble({ id, segments }: { id: string; segments: { kind: string; text?: string }[] }) {
  const s = useSpeaker();
  const active = s.status !== "idle" && s.key === id;
  return (
    <button
      type="button"
      className="pc-copy pc-listen"
      aria-label={active ? "Parar de ler" : "Ouvir resposta"}
      onClick={() => {
        if (active) return speaker.stop();
        unlockVoice();
        readAloud(id, speechChunks(afterLastAction(segments)));
      }}
    >
      {active ? <Square size={12} fill="currentColor" /> : <Volume2 size={15} />}
    </button>
  );
}

const rateLabel = (r: number) => `${String(r).replace(".", ",")}×`;

/** Barra acima do campo enquanto lê: pausar, velocidade, parar. */
export function ListenBar({ note, onClose }: { note: string | null; onClose: () => void }) {
  const s = useSpeaker();
  if (s.status === "idle") {
    return note ? (
      <div className="p-listen" role="status">
        <span className="p-listen__t">{note}</span>
        <button type="button" onClick={onClose}>
          Fechar
        </button>
      </div>
    ) : null;
  }
  const playing = s.status === "playing";
  const nextRate = RATES[(RATES.indexOf(s.rate as (typeof RATES)[number]) + 1) % RATES.length];
  return (
    <div className="p-listen" role="group" aria-label="Leitura da resposta">
      <button type="button" className="p-listen__main" onClick={() => (playing ? speaker.pause() : speaker.resume())}>
        {playing ? <Pause size={18} aria-hidden /> : <Play size={18} aria-hidden />}
        {playing ? "Pausar" : "Continuar"}
      </button>
      <span className="p-listen__t" role={s.problem ? "alert" : undefined}>
        {s.problem ? (s.detail ? `${s.detail.charAt(0).toUpperCase()}${s.detail.slice(1).replace(/\.$/, "")}. Toque em Continuar para tentar de novo.` : PROBLEM_TEXT[s.problem]) : <progress max={s.total} value={s.index + (playing ? 0.5 : 0)} aria-label="Quanto já foi lido" />}
      </span>
      <button type="button" aria-label={`Velocidade ${rateLabel(s.rate)}. Mudar para ${rateLabel(nextRate)}`} onClick={() => saveRate(nextRate)}>
        {rateLabel(s.rate)}
      </button>
      <button type="button" onClick={() => speaker.stop()}>
        Parar
      </button>
    </div>
  );
}

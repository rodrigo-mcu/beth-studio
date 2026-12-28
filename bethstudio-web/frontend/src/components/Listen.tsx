import { createContext, useContext, useEffect, useSyncExternalStore } from "react";
import { Loader2, Pause, Play, Square, Volume2, X } from "lucide-react";
import type { AgentMenu } from "@/lib/agentMenu";
import type { ChatPoll } from "@/lib/chat";
import { setCloudFetcher } from "@/lib/cloudVoice";
import type { Connection } from "@/lib/connection";
import { getReadingVoice, hasPortugueseVoice, readAloud, saveRate, speaker, syncReadingVoice } from "@/lib/deviceVoice";
import { PcListen, VOICE_PLACE } from "@/lib/pcListen";
import { afterLastAction } from "@/lib/speakText";
import { detailText, nextRate, rateLabel, type VoiceProblem } from "@/lib/speaker";
import { cn } from "@/lib/utils";

// "Ouvir a última resposta do agente" no Studio do PC (no celular: phone/Listen.tsx). A regra está em
// lib/pcListen.ts; aqui ficam os botões, o controle da leitura e a ligação com a página.

let conn: Connection | null = null;
let openVoice: (() => void) | null = null;

const api = <T,>(path: string, body?: unknown): Promise<T> => (conn ? conn.api<T>(path, body) : Promise.reject(new Error("Sem conexão")));

// As janelas do Studio (a principal e as dos terminais destacados) leem uma por vez: o aviso passa pelo
// programa do PC, porque elas não compartilham o perfil do navegador.
const me = Math.random().toString(36).slice(2);
// Terminais destacados dividem a mesma voz do Windows: sem esta espera, a parada de um derruba a fala do outro.
const STOP_MS = 200;
const tellOthers = () =>
  api("/api/chat/listening", { from: me }).then(
    () => new Promise<void>((r) => window.setTimeout(r, STOP_MS)),
    () => undefined,
  );

const listen = new PcListen({
  speaker,
  poll: (pane) => api<ChatPoll>("/api/chat/poll", { pane, session: "", epoch: 0, since: 0 }),
  menu: (pane) => api<{ menu: AgentMenu | null }>("/api/chat/menu", { pane }).then((r) => r.menu),
  release: (pane) => void api("/api/chat/close", { pane }).catch(() => undefined),
  syncVoice: () => syncReadingVoice(api),
  voiceReady: () => (getReadingVoice().engine === "device" ? hasPortugueseVoice() : Promise.resolve(true)),
  read: readAloud,
  announce: tellOthers,
});

/** Para a leitura (outro som vai tocar nesta tela). */
export const stopListening = () => listen.stop();

/** O terminal foi fechado nesta tela. */
export function stopListeningTo(pane: number) {
  if (listen.getSnapshot().pane === pane) listen.stop();
}

/** Gravando: a leitura para, aqui e nas outras janelas, e não recomeça até acabar. */
export function useMuteListening(recording: boolean) {
  useEffect(() => {
    if (!recording) return;
    listen.stop();
    void tellOthers();
    speaker.setMuted(true);
    return () => speaker.setMuted(false);
  }, [recording]);
}

function useListening() {
  const s = useSyncExternalStore(listen.subscribe, listen.getSnapshot);
  const sp = useSyncExternalStore(speaker.subscribe, speaker.getSnapshot);
  return { s, sp };
}

/** Botão da barra do terminal: ouve a última resposta; lendo, para. */
export function ListenButton({ pane, chatOpen }: { pane: number; chatOpen: boolean }) {
  const { s } = useListening();
  const active = listen.active(pane);
  const label = active ? "Parar de ler" : "Ouvir a última resposta do agente";
  return (
    <button type="button" title={label} aria-label={label} className={cn(active && "bt-on")} onClick={() => void listen.togglePane(pane, chatOpen)}>
      {active && s.loading ? <Loader2 size={14} className="animate-spin" /> : active ? <Square size={11} fill="currentColor" /> : <Volume2 size={14} />}
    </button>
  );
}

/** Terminal do chat, para o botão de cada resposta. Ausente = sem botão. */
export const ListenPane = createContext<number | null>(null);

/** Ouvir esta resposta do chat. */
export function ListenReply({ id, segments, className }: { id: string; segments: { kind: string; text?: string }[]; className?: string }) {
  const pane = useContext(ListenPane);
  useListening();
  const text = afterLastAction(segments);
  if (pane === null || !text) return null;
  const active = listen.active(pane, id);
  const label = active ? "Parar de ler" : "Ouvir resposta";
  return (
    <button type="button" className={cn("bc-cbtn", className)} title={label} aria-label={label} data-state={active ? "on" : undefined} onClick={() => void listen.toggleText(pane, id, text)}>
      {active ? <Square size={9} fill="currentColor" /> : <Volume2 size={13} />}
    </button>
  );
}

const PROBLEM: Record<VoiceProblem, string> = {
  blocked: "A voz não começou. Clique em Continuar.",
  "no-voice": `Este computador não tem voz em português. Escolha outra voz em ${VOICE_PLACE}.`,
  cloud: "O serviço de voz não respondeu. Clique em Continuar para tentar de novo.",
  failed: `O computador não falou o texto. Clique em Continuar ou escolha outra voz em ${VOICE_PLACE}.`,
};

function Bar({ title, className }: { title?: string; className?: string }) {
  const { s, sp } = useListening();
  const idle = sp.status === "idle";
  if (idle && !s.note) return null;
  const playing = sp.status === "playing";
  const problem = sp.problem ? (sp.detail ? `${detailText(sp.detail)}. Clique em Continuar para tentar de novo.` : PROBLEM[sp.problem]) : null;
  const text = idle ? s.note : problem;
  const next = nextRate(sp.rate);
  return (
    <div
      className={cn("bt-listen", className)}
      role="group"
      aria-label="Leitura da resposta"
      // o foco continua no terminal
      onMouseDown={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
      onContextMenu={(e) => e.stopPropagation()}
    >
      {title && (
        <span className="bt-listen-name" title={title}>
          {title}
        </span>
      )}
      {text ? (
        <span className="bt-listen-text" role={problem ? "alert" : "status"}>
          {text}
        </span>
      ) : (
        <progress max={sp.total} value={sp.index + (playing ? 0.5 : 0)} aria-label="Quanto já foi lido" />
      )}
      {(problem || s.voiceNote) && openVoice && (
        <button type="button" onClick={() => openVoice?.()}>
          Voz da leitura
        </button>
      )}
      {idle ? (
        <button type="button" title="Fechar" aria-label="Fechar" onClick={() => listen.stop()}>
          <X size={13} />
        </button>
      ) : (
        <>
          <button type="button" onClick={() => (playing ? speaker.pause() : speaker.resume())}>
            {playing ? <Pause size={12} aria-hidden /> : <Play size={12} aria-hidden />}
            {playing ? "Pausar" : "Continuar"}
          </button>
          <button type="button" title={`Velocidade ${rateLabel(sp.rate)}. Mudar para ${rateLabel(next)}`} onClick={() => saveRate(next)}>
            {rateLabel(sp.rate)}
          </button>
          <button type="button" onClick={() => listen.stop()}>
            <Square size={9} fill="currentColor" aria-hidden />
            Parar
          </button>
        </>
      )}
    </div>
  );
}

/** Controle por cima do terminal que está sendo lido; não muda o tamanho dele. */
export function ListenOverlay({ pane, chat }: { pane: number; chat: boolean }) {
  const { s } = useListening();
  useEffect(() => listen.show(pane), [pane]);
  return s.pane === pane ? <Bar className={cn("absolute z-[36]", chat ? "right-3 top-12" : "right-3 top-2")} /> : null;
}

/** Uma por janela: liga a leitura à página e mostra o controle quando o terminal lido não está à vista. */
export function ListenDock({ conn: c, panes, label, onOpenVoice }: { conn: Connection; panes: { pane_id: number }[] | null; label: (pane: number) => string; onOpenVoice?: () => void }) {
  const { s } = useListening();
  useEffect(() => {
    conn = c;
    setCloudFetcher((text, pick, signal) => c.postBlob("/api/voice/tts", { ...pick, text }, signal));
    return c.onListening((from) => from !== me && listen.stop());
  }, [c]);
  useEffect(() => {
    openVoice = onOpenVoice ?? null;
  }, [onOpenVoice]);
  useEffect(() => {
    if (panes) listen.keepOnly(new Set(panes.map((p) => p.pane_id)));
  }, [panes]);
  return s.pane !== null && !s.shown.has(s.pane) ? <Bar title={label(s.pane)} className="fixed bottom-4 right-4 z-[55]" /> : null;
}

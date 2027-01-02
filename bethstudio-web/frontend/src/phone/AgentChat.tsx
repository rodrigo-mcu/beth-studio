import { useEffect, useMemo, useRef, useState, type ReactNode, type TouchEvent } from "react";
import { ALargeSmall, ArrowDown, ChevronLeft, MessageSquare, Terminal } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { AgentInfo } from "@/lib/agents";
import type { PaneInfo } from "@/lib/types";
import { nextScrollOffset, plainScreen } from "@/lib/phoneScreen";
import {
  fieldPx,
  loadPhoneView,
  loadViewPrefs,
  otherView,
  savePhoneView,
  saveViewPrefs,
  stepText,
  textLimits,
  type PhoneView,
  type ViewPrefs,
} from "@/lib/phoneChat";
import { loadPcInputPref, savePcInputPref, type PcInput } from "@/lib/pcInput";
import type { AgentMenu } from "@/lib/agentMenu";
import { permissionView } from "@/lib/permission";
import { ChatBubbles } from "./ChatBubbles";
import { Composer } from "./Composer";
import { canSpeak, getReadingVoice, speaker } from "@/lib/deviceVoice";
import { VoicePicker } from "./VoicePicker";
import { voiceLabel } from "@/lib/readingVoice";
import { ListenBar, ListenButton, useListen } from "./Listen";
import { ThemePicker } from "./theme";
import { announceNativeSwitch, nativeHidden, nativeSwitch, NATIVE_SIDE_EVENT } from "@/lib/phoneNative";
import { detectAgent, readsChat, screenLines, waitedFor, type AgentKind } from "./text";
import { cachedScreen, rememberScreen } from "./screenCache";
import { NativeMenuItems, QueueBadge, queueLabel, useNativeMenu } from "./nativeMenu";

// Agente já reconhecido em cada terminal nesta visita ao app.
const seenAgent = new Map<number, AgentKind>();

interface Props {
  conn: Connection;
  info: PaneInfo;
  agent: AgentInfo | undefined;
  /** nome da aba dado no Studio, ou o título do terminal */
  name: string;
  readOnly: boolean;
  banner: ReactNode;
  onBack: () => void;
}

export function AgentChat({ conn, info, agent, name, readOnly, banner, onBack }: Props) {
  const [screen, setScreen] = useState("");
  const [offset, setOffset] = useState(0);
  const [scrollback, setScrollback] = useState(0);
  const [prefs, setPrefs] = useState(() => loadViewPrefs());
  const [menu, setMenu] = useState(false);
  const app = useNativeMenu();
  // no app com o seletor Chat | Terminal, esta é a tela do terminal, e a troca daqui não é guardada
  const [inApp] = useState(() => nativeSwitch());
  const [view, setViewMode] = useState<PhoneView>(() => (inApp ? "terminal" : loadPhoneView(info.pane_id)));
  useEffect(() => announceNativeSwitch(), []);
  const switchView = () => {
    const next = otherView(view);
    setViewMode(next);
    if (inApp) return;
    const panes = conn.getSnapshot().panes;
    savePhoneView(info.pane_id, next, panes ? new Set(panes.map((p) => p.pane_id)) : undefined);
  };
  const screenRef = useRef<HTMLDivElement>(null);
  const offsetRef = useRef(0);
  const scrollbackRef = useRef(0);
  offsetRef.current = offset;
  scrollbackRef.current = scrollback;

  // O banner do agente (Codex etc.) sai da tela com o tempo: guarda o que já foi visto neste terminal.
  const agentKind = useMemo(() => {
    const byProc = info.agent_name; // pelo processo (agent_ident.go): mais certo que a tela
    const k = byProc === "claude" || byProc === "codex" || byProc === "opencode" || byProc === "gemini" ? byProc : byProc ? "other" : detectAgent(info.title, screen, info.agent);
    const seen = seenAgent.get(info.pane_id);
    if (k && k !== "other") seenAgent.set(info.pane_id, k);
    return k === "other" || !k ? (seen ?? k) : k;
  }, [info.pane_id, info.title, info.agent, info.agent_name, screen]);

  // Sugestão / rascunho da caixa do Claude no PC (claude_input.go), acima do campo.
  const [pcPref, setPcPref] = useState(() => loadPcInputPref());
  const [pcInput, setPcInput] = useState<PcInput | null>(null);
  useEffect(() => {
    setPcInput(null);
    return conn.onPcInput(info.pane_id, setPcInput);
  }, [conn, info.pane_id]);

  // Menu de escolha na tela do agente (agent_menu.go): botões acima do campo.
  const [agentMenu, setAgentMenu] = useState<AgentMenu | null>(null);
  useEffect(() => {
    setAgentMenu(null);
    return conn.onAgentMenu(info.pane_id, setAgentMenu);
  }, [conn, info.pane_id]);

  // Ouvir a resposta: só nos agentes cuja conversa o Studio sabe ler (phone_chat.go).
  const speech = useListen(conn, info.pane_id, agentMenu, view === "chat");
  useEffect(() => {
    const onSide = () => {
      if (!nativeHidden()) return;
      speaker.stop();
      // a conversa em balões consulta o PC: escondida, volta à tela do terminal (que está pausada)
      if (inApp) setViewMode("terminal");
    };
    window.addEventListener(NATIVE_SIDE_EVENT, onSide);
    return () => window.removeEventListener(NATIVE_SIDE_EVENT, onSide);
  }, [inApp]);
  const reads = readsChat(agentKind);
  const canListen = reads && canSpeak();
  const [voices, setVoices] = useState(false);

  const setView = (p: ViewPrefs) => {
    setPrefs(p);
    saveViewPrefs(p);
  };

  useEffect(() => {
    // Última tela guardada aparece já; a nova substitui quando chegar.
    const cached = cachedScreen(info.pane_id);
    if (cached && !cached.offset) {
      setScreen(plainScreen(cached.text));
      setScrollback(cached.scrollback ?? 0);
    }
    return conn.onScreen(info.pane_id, (ev) => {
      rememberScreen(ev);
      setScreen(plainScreen(ev.text));
      setOffset(ev.offset ?? 0);
      setScrollback(ev.scrollback ?? 0);
    });
  }, [conn, info.pane_id]);

  // Ao vivo: fica colado no fim, onde o agente escreve — também quando o
  // teclado abre e a área encolhe. Se a pessoa subiu para ler, não puxa.
  const atBottom = useRef(true);
  useEffect(() => {
    if (offset === 0 && atBottom.current && screenRef.current) screenRef.current.scrollTop = screenRef.current.scrollHeight;
  }, [screen, offset, prefs]);
  useEffect(() => {
    atBottom.current = true;
  }, [info.pane_id, offset]);
  useEffect(() => {
    const el = screenRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      if (offsetRef.current === 0 && atBottom.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [info.pane_id]);

  const bump = (deltaLines: number) => {
    const next = nextScrollOffset(offsetRef.current, deltaLines, scrollbackRef.current);
    if (next !== offsetRef.current) conn.scroll(info.pane_id, next);
  };

  // Arrastar além do topo pede o histórico ao PC (a tela só traz o que cabe no terminal).
  const touchY = useRef<number | null>(null);
  const touchAcc = useRef(0);
  const tap = useRef<{ x: number; y: number; t: number; moved: boolean } | null>(null);
  const focusField = useRef<(() => void) | null>(null);
  // Envios (outbox.ts): com a conversa na tela o estado fica no balão; sem ela, acima do campo.
  const editSent = useRef<((id: string) => void) | null>(null);
  const sendReply = useRef<((text: string) => string | null) | null>(null);
  const [seen, setSeen] = useState<{ session: string; seq: number } | null>(null);
  const bubbles = view === "chat" && seen != null;
  const onTouchStart = (e: TouchEvent) => {
    const t0 = e.touches[0];
    touchY.current = t0?.clientY ?? null;
    touchAcc.current = 0;
    tap.current = t0 ? { x: t0.clientX, y: t0.clientY, t: Date.now(), moved: false } : null;
  };
  // Toque curto no texto (sem arrastar, sem segurar para selecionar): abre o teclado no campo.
  const onTouchEnd = () => {
    const t = tap.current;
    tap.current = null;
    if (!t || t.moved || Date.now() - t.t > 350) return;
    if (window.getSelection()?.toString()) return;
    focusField.current?.();
  };
  const onTouchMove = (e: TouchEvent) => {
    const y = e.touches[0]?.clientY;
    const x = e.touches[0]?.clientX;
    if (tap.current && x != null && y != null && Math.hypot(x - tap.current.x, y - tap.current.y) > 8) tap.current.moved = true;
    if (y == null || touchY.current == null) return;
    const el = screenRef.current;
    const atTop = !el || el.scrollTop <= 0;
    const atBottom = !el || el.scrollTop + el.clientHeight >= el.scrollHeight - 2;
    const dy = touchY.current - y;
    touchY.current = y;
    if (dy > 0 && !atBottom) return;
    if (dy < 0 && !atTop) return;
    touchAcc.current += dy;
    const lines = Math.trunc(touchAcc.current / 24);
    if (!lines) return;
    touchAcc.current -= lines * 24;
    bump(-lines * 2);
  };

  useEffect(() => {
    const el = screenRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      const atTop = el.scrollTop <= 0;
      const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 2;
      const step = Math.trunc(e.deltaY / 40) || (e.deltaY > 0 ? 1 : -1);
      if ((e.deltaY < 0 && atTop) || (e.deltaY > 0 && atBottom && offsetRef.current > 0)) {
        e.preventDefault();
        bump(-step);
      }
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [info.pane_id]);

  const lines = useMemo(() => screenLines(screen), [screen]);
  const limits = textLimits(prefs, view);
  const status = offset > 0 ? `Histórico, ${offset} linhas acima` : agent ? `Esperando você ${waitedFor(agent.since, Date.now())}` : "Ao vivo";

  return (
    <>
      <header className="p-top p-top--chat">
        <button type="button" className="p-icon-btn" aria-label="Voltar para a lista" onClick={onBack}>
          <ChevronLeft size={26} />
        </button>
        <div className="p-top__main">
          <div className="p-title">{name}</div>
          <div className={agent && offset === 0 ? "p-sub p-sub--wait" : "p-sub"}>
            {agent && offset === 0 && <span className="p-dot p-dot--wait" />}
            {status}
          </div>
        </div>
        {canListen && <ListenButton loading={speech.loading} onListen={() => void speech.listen()} />}
        {!inApp && (
          <button
            type="button"
            className="p-icon-btn"
            aria-label={view === "chat" ? "Mostrar a tela do terminal" : "Mostrar como chat"}
            aria-pressed={view === "chat"}
            onClick={switchView}
          >
            {view === "chat" ? <Terminal size={22} /> : <MessageSquare size={22} />}
          </button>
        )}
        <button type="button" className="p-icon-btn" aria-label={queueLabel("Texto e tema", app.queue)} aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
          <ALargeSmall size={22} />
          <QueueBadge queue={app.queue} />
        </button>
      </header>
      {menu && (
        <>
          <div className="p-scrim" onClick={() => setMenu(false)} />
          <div className="p-menu" role="dialog" aria-label="Leitura">
            <label>
              Tamanho do texto
              <span className="p-stepper">
                <button type="button" aria-label="Diminuir" disabled={!limits.canShrink} onClick={() => setView(stepText(prefs, view, -1))}>
                  A−
                </button>
                <button type="button" aria-label="Aumentar" disabled={!limits.canGrow} onClick={() => setView(stepText(prefs, view, 1))}>
                  A+
                </button>
              </span>
            </label>
            <label>
              Quebrar linhas longas
              <input type="checkbox" checked={prefs.wrap} onChange={(e) => setView({ ...prefs, wrap: e.target.checked })} />
            </label>
            <div className="p-menu__hint">Sem quebrar, as caixas e tabelas do agente ficam no lugar; arraste para o lado para ler.</div>
            <label>
              Sugestão do Claude acima do campo
              <input
                type="checkbox"
                checked={pcPref}
                onChange={(e) => {
                  setPcPref(e.target.checked);
                  savePcInputPref(e.target.checked);
                }}
              />
            </label>
            {reads && (
              <button
                type="button"
                onClick={() => {
                  setMenu(false);
                  setVoices(true);
                }}
              >
                Voz da leitura
                <span className="p-menu__val">{voiceLabel(getReadingVoice())}</span>
              </button>
            )}
            {canListen && (
              <>
                <label>
                  Ler sozinho quando o agente terminar
                  <input type="checkbox" checked={speech.auto} onChange={(e) => speech.setAuto(e.target.checked)} />
                </label>
                <div className="p-menu__hint">Só lê com esta página aberta na tela.</div>
              </>
            )}
            {inApp && reads && (
              <button
                type="button"
                onClick={() => {
                  setMenu(false);
                  switchView();
                }}
              >
                {view === "chat" ? "Voltar à tela do terminal" : "Arquivos e balões da conversa"}
              </button>
            )}
            <ThemePicker />
            {app.on && <NativeMenuItems queue={app.queue} onDone={() => setMenu(false)} />}
          </div>
        </>
      )}
      {banner}
      {view === "chat" && (
        <div className="p-term-wrap">
          <ChatBubbles conn={conn} pane={info.pane_id} waiting={false} asking={!readOnly && offset === 0 && !!permissionView(agentMenu)} onShowTerminal={switchView} textScale={prefs.chat / 100} cwd={info.cwd} onEdit={(id) => editSent.current?.(id)} onSeen={setSeen} onReply={readOnly ? undefined : (text) => sendReply.current?.(text) ?? null} />
        </div>
      )}
      <div className="p-term-wrap" hidden={view === "chat"}>
        <div
          ref={screenRef}
          className={prefs.wrap ? "p-term p-term--wrap" : "p-term p-term--nowrap"}
          onTouchStart={onTouchStart}
          onTouchMove={onTouchMove}
          onTouchEnd={onTouchEnd}
          onScroll={(e) => {
            const el = e.currentTarget;
            atBottom.current = el.scrollTop + el.clientHeight >= el.scrollHeight - 4;
          }}
        >
          {screen ? (
            <pre style={{ fontSize: `${prefs.size}px` }}>
              {lines.map((l, i) => (l.rule ? <span key={i} className="p-rule" /> : <span key={i} className="p-ln">{l.text || " "}</span>))}
            </pre>
          ) : (
            <p className="p-term__wait">Carregando a tela deste terminal…</p>
          )}
        </div>
        {offset > 0 && (
          <button type="button" className="p-live" onClick={() => conn.scroll(info.pane_id, 0)}>
            <ArrowDown size={16} />
            Ao vivo
          </button>
        )}
      </div>
      {voices && <VoicePicker conn={conn} onClose={() => setVoices(false)} />}
      {canListen && !voices && <ListenBar note={speech.note} onClose={speech.clearNote} />}
      <Composer
        conn={conn}
        paneId={info.pane_id}
        readOnly={readOnly}
        focusRef={focusField}
        editRef={editSent}
        replyRef={sendReply}
        cwd={info.cwd}
        seen={seen}
        bubbles={bubbles}
        fontSize={fieldPx(prefs, view)}
        agentKind={agentKind}
        pcInput={pcPref && agentKind === "claude" ? pcInput : undefined}
        menu={offset === 0 ? agentMenu : null}
        chatView={view === "chat"}
      />
    </>
  );
}

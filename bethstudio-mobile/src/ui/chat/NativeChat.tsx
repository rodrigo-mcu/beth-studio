import Ionicons from "@expo/vector-icons/Ionicons";
import { addNetworkStateListener, getNetworkStateAsync } from "expo-network";
import { useFocusEffect } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, AppState, FlatList, Keyboard, KeyboardAvoidingView, Modal, Platform, Pressable, Text, useColorScheme, View, type NativeScrollEvent, type NativeSyntheticEvent } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { ChatController, type ChatSnapshot } from "@/chat/controller";
import { AT_END, onScroll } from "@/chat/follow";
import { chatItems, pendingOut, type Item } from "@/chat/rows";
import type { Reader } from "@/chat/reader";
import { statusLine } from "@/chat/status";
import { chatStore, type ChatStore } from "@/chat/store";
import { nativeSession } from "@/phone/nativeSession";
import { nativeSocket } from "@/phone/nativeSocket";
import { prefs, SCALE_MAX, SCALE_MIN, SCALE_STEP } from "@/phone/prefs";
import { lastSeenText } from "@/phone/rows";
import { chatTexts } from "@/chat/texts";
import { agentLabel } from "@/shared/agentNames";
import { stateMessage } from "@/shared/chat";
import { nativeHttp } from "@/voice/http";
import { nativeReader } from "@/voice/readerNative";
import { voice } from "@/voice/service";
import { paletteFor } from "../phoneColors";
import { TakesPanel } from "../TakesPanel";
import { ChatRow } from "./ChatRows";
import { Composer } from "./Composer";
import { ReaderContext } from "./Listen";
import { chatStyles } from "./styles";
import { useDictation } from "./useDictation";

// Chat do agente em tela nativa (fase 2, etapa 1: docs/specs/2026-12-13-app-celular-nativo-design.md).
// É o lado "Chat" do seletor (app/terminal/[id].tsx). O que ainda não existe aqui ("/", arquivos da
// conversa, busca) está no lado "Terminal", a um toque.

/** Sem a conversa até aqui, a tela diz o que houve e oferece o Terminal. */
export const OPEN_WAIT_MS = 6000;

interface Props {
  host: string;
  pane: number;
  onBack: () => void;
  /** passa para o lado Terminal */
  onTerminal: () => void;
  /** este terminal não tem conversa: quem monta decide passar para o Terminal */
  onNoChat: () => void;
  /** false: escondida atrás do Terminal, sem socket, leitura nem voz */
  active?: boolean;
  /** altura do que está acima desta tela (relógio e seletor); sem isto, ela é a tela toda */
  under?: number;
  onChangeServer: () => void;
}

export function NativeChat(p: Props) {
  const [store, setStore] = useState<ChatStore | null>(null);
  const scheme = useColorScheme();
  const pref = useSyncExternalStore(prefs.subscribe, prefs.get);
  useEffect(() => {
    let alive = true;
    void chatStore(p.host).then((s) => {
      if (alive) setStore(s);
    });
    return () => {
      alive = false;
    };
  }, [p.host]);
  if (!store) return <View style={{ flex: 1, backgroundColor: paletteFor(pref.theme, scheme).bg }} />;
  return <Chat key={`${p.host}:${p.pane}`} {...p} store={store} />;
}

function newController(host: string, pane: number, store: ChatStore): ChatController {
  return new ChatController({ host, pane, session: nativeSession(host), http: nativeHttp, socket: nativeSocket, outbox: store.outbox, drafts: store.drafts });
}

function Chat({ host, pane, store, onBack, onTerminal, onNoChat, onChangeServer, active = true, under }: Props & { store: ChatStore }) {
  const insets = useSafeAreaInsets();
  const top = under === undefined ? insets.top : 0;
  const scheme = useColorScheme();
  const pref = useSyncExternalStore(prefs.subscribe, prefs.get);
  const c = paletteFor(pref.theme, scheme);
  const k = pref.scale / 100;
  // a paleta é refeita a cada desenho: os estilos só mudam com o tema e o tamanho
  const look = JSON.stringify(c);
  const { s, colors } = useMemo(() => {
    const colors = JSON.parse(look) as typeof c;
    return { s: chatStyles(colors, k), colors };
  }, [look, k]);

  const [chat] = useState(() => newController(host, pane, store));
  const snap = useSyncExternalStore(chat.subscribe, chat.getSnapshot);

  // --- socket, leitura e prazos só com esta tela à vista e o app na frente
  const [onScreen, setOnScreen] = useState(false);
  const activeRef = useRef(active);
  // antes dos efeitos comuns: a limpeza abaixo precisa saber se a tela só foi escondida
  useLayoutEffect(() => {
    activeRef.current = active;
  }, [active]);
  useFocusEffect(
    useCallback(() => {
      setOnScreen(true);
      if (!active) return () => setOnScreen(false);
      const apply = (st: string) => (st === "background" ? chat.pause() : chat.start());
      apply(AppState.currentState);
      const sub = AppState.addEventListener("change", apply);
      return () => {
        sub.remove();
        // escondida atrás do Terminal x saiu da conversa
        if (activeRef.current) chat.leave();
        else chat.hide();
        setOnScreen(false);
      };
    }, [chat, active]),
  );
  const focused = onScreen && active;
  const [online, setOnline] = useState(true);
  useEffect(() => {
    const net = addNetworkStateListener((e) => {
      const on = e.isConnected !== false && e.isInternetReachable !== false;
      setOnline(on);
      if (on) chat.wake();
    });
    void getNetworkStateAsync().then((e) => setOnline(e.isConnected !== false), () => undefined);
    return () => net.remove();
  }, [chat]);

  const noChat = snap.decision === "page";
  useEffect(() => {
    if (noChat) onNoChat();
  }, [noChat, onNoChat]);

  // --- envios que ainda não estão na conversa
  const { outbox, drafts } = store;
  const sent = useSyncExternalStore(outbox.subscribe, () => outbox.list(pane));
  const readable = snap.model.state === "ok";
  const waiting = readable && sent.some((m) => m.state === "delivered");
  const [beat, setBeat] = useState(() => ({ now: Date.now(), read: 0 }));
  useEffect(() => {
    if (!focused) return;
    const t = setInterval(() => setBeat({ now: Date.now(), read: chat.lastRead() }), waiting ? 2000 : 20_000);
    return () => clearInterval(t);
  }, [chat, waiting, focused]);
  const { seen, pending } = useMemo(() => pendingOut(sent, snap.model, outbox.clock, beat.now), [sent, snap.model, outbox, beat]);
  useEffect(() => {
    if (readable) outbox.settled(pane, snap.model.session, seen);
  }, [outbox, pane, readable, snap.model.session, seen]);

  // --- conversa
  const agent = agentLabel(snap.model.agent || snap.pane?.agent_name || "claude")?.label ?? "Agente";
  const typing = snap.model.phase === "busy" && !snap.permission && !snap.needsPage;
  const data = useMemo(
    () => chatItems({ model: snap.model, agent, pending, queued: seen.queued, polledAt: beat.read, typing, now: new Date(beat.now) }).reverse(),
    [snap.model, agent, pending, seen, beat, typing],
  );
  const list = useRef<FlatList<Item>>(null);
  const follow = useRef(AT_END);
  const dragged = useRef(false);
  const [stick, setStick] = useState(true);
  const [away, setAway] = useState(false);
  const onListScroll = (e: NativeSyntheticEvent<NativeScrollEvent>) => {
    follow.current = onScroll(follow.current, e.nativeEvent.contentOffset.y);
    setStick(follow.current.stick);
    setAway(follow.current.away);
  };
  const toEnd = useCallback(() => {
    follow.current = AT_END;
    setStick(true);
    setAway(false);
    list.current?.scrollToOffset({ offset: 0, animated: false });
  }, []);

  const onRetry = useCallback((id: string) => chat.retry(id), [chat]);
  const onEdit = useCallback((id: string) => void chat.edit(id), [chat]);
  const onDismiss = useCallback((id: string) => void outbox.take(id), [outbox]);
  const cwd = snap.pane?.cwd;
  const renderItem = useCallback(
    ({ item }: { item: Item }) => <ChatRow item={item} s={s} c={colors} k={k} cwd={cwd} onRetry={onRetry} onEdit={onEdit} onDismiss={onDismiss} onOpenPage={onTerminal} />,
    [s, colors, k, cwd, onRetry, onEdit, onDismiss, onTerminal],
  );

  // --- ouvir: uma leitura por vez; para ao sair da conversa, pausa com o app em segundo plano
  const [reader, setReader] = useState<Reader | null>(null);
  useEffect(() => {
    let alive = true;
    void nativeReader().then((r) => {
      if (alive) setReader(r);
    });
    return () => {
      alive = false;
    };
  }, []);
  useEffect(() => {
    if (!reader || !focused) return;
    const sub = AppState.addEventListener("change", (st) => st === "background" && reader.pause());
    return () => {
      sub.remove();
      void reader.stop();
    };
  }, [reader, focused]);
  const recording = useSyncExternalStore(voice.subscribe, () => !!voice.getSnapshot().recording);
  useEffect(() => {
    if (!reader || !recording) return;
    void reader.setMuted(true);
    return () => void reader.setMuted(false);
  }, [reader, recording]);
  const listen = useMemo(() => (reader ? { reader, api: chat.api } : null), [reader, chat]);

  // --- teclado
  const [keyboard, setKeyboard] = useState(0);
  useEffect(() => {
    const ios = Platform.OS === "ios";
    const show = Keyboard.addListener(ios ? "keyboardWillShow" : "keyboardDidShow", (e) => setKeyboard(e.endCoordinates.height));
    const hide = Keyboard.addListener(ios ? "keyboardWillHide" : "keyboardDidHide", () => setKeyboard(0));
    return () => {
      show.remove();
      hide.remove();
    };
  }, []);

  // --- ditado e a fila de áudios
  const takes = useSyncExternalStore(voice.subscribe, () => voice.getSnapshot().takes);
  const dictation = useDictation(chat, drafts, pane, takes, focused);
  const listed = takes.filter((t) => t.status !== "recording" || t.parts.length > 0);
  const failed = listed.filter((t) => t.status === "failed").length;
  const [panel, setPanel] = useState(false);
  const [panelNow, setPanelNow] = useState(() => Date.now());
  useEffect(() => {
    if (!panel) return;
    const t = setInterval(() => setPanelNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [panel]);

  // --- a conversa não abriu: diz o que houve e não prende a pessoa
  const [attempt, setAttempt] = useState(0);
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!focused || readable) return;
    const t = setTimeout(() => setSlow(true), OPEN_WAIT_MS);
    return () => {
      clearTimeout(t);
      setSlow(false);
    };
  }, [focused, readable, attempt]);
  const failure = readable ? null : openFailure(snap, slow);
  const tryAgain = () => {
    setSlow(false);
    setAttempt((n) => n + 1);
    chat.retryConnection();
  };

  const [menu, setMenu] = useState(false);
  const status = statusLine(snap, beat.now);
  const tone = { muted: c.faint, wait: c.wait, ok: c.ok }[status.tone];
  const seenAt = lastSeenText(snap.lastSeen);

  return (
    <KeyboardAvoidingView behavior="padding" keyboardVerticalOffset={under ?? 0} style={[s.root, { paddingLeft: insets.left, paddingRight: insets.right }]}>
      {under === undefined && <StatusBar style={c.dark ? "light" : "dark"} />}
      <View style={[s.top, { paddingTop: top + 6 }]}>
        <Pressable style={s.iconBtn} onPress={onBack} accessibilityRole="button" accessibilityLabel="Voltar para a lista">
          <Ionicons name="chevron-back" size={26} color={c.muted} />
        </Pressable>
        <View style={s.topMain}>
          <Text style={s.title} numberOfLines={1}>
            {snap.name}
          </Text>
          <View style={s.sub}>
            {status.tone !== "muted" && <View style={[s.dot, { backgroundColor: tone }]} />}
            <Text style={[s.subText, status.tone === "wait" && { color: c.wait }]} numberOfLines={1}>
              {status.text}
            </Text>
          </View>
        </View>
        <Pressable style={s.iconBtn} onPress={() => setMenu(true)} accessibilityRole="button" accessibilityLabel={listed.length ? `Mais opções, ${listed.length} áudios ou textos na lista` : "Mais opções"}>
          <Ionicons name="ellipsis-vertical" size={20} color={c.muted} />
          {listed.length > 0 && (
            <View style={[s.badge, failed > 0 && { backgroundColor: c.rec }]}>
              <Text style={s.badgeText}>{listed.length > 9 ? "9+" : listed.length}</Text>
            </View>
          )}
        </Pressable>
      </View>

      {snap.conn === "connecting" && (
        <View style={s.banner}>
          <Text style={s.bannerText}>Conectando ao PC…</Text>
        </View>
      )}
      {snap.conn === "offline" && (
        <View style={[s.banner, s.bannerBad]}>
          <Text style={[s.bannerText, { color: c.ink }]}>{`O PC está desconectado do servidor. Tentando de novo…${seenAt ? ` ${seenAt}.` : ""}`}</Text>
        </View>
      )}
      {snap.conn === "auth" && (
        <View style={[s.banner, s.bannerBad]}>
          <Text style={[s.bannerText, { color: c.ink }]}>{snap.message}</Text>
          <View style={s.acts}>
            <Pressable style={s.link} onPress={() => chat.retryConnection()} accessibilityRole="button">
              <Text style={s.linkLabel}>Tentar de novo</Text>
            </Pressable>
            <Pressable style={s.link} onPress={onChangeServer} accessibilityRole="button">
              <Text style={s.linkLabel}>Trocar servidor ou senha</Text>
            </Pressable>
          </View>
        </View>
      )}
      {snap.needsPage && snap.decision !== "gone" && (
        <View style={s.band} accessibilityRole="alert">
          <Ionicons name="terminal-outline" size={16} color={c.ink} />
          <Text style={s.bandText}>O agente espera uma resposta no terminal.</Text>
          <Pressable style={s.bandBtn} onPress={onTerminal} accessibilityRole="button">
            <Text style={[s.btnText, { color: c.brandInk }]}>Abrir</Text>
          </Pressable>
        </View>
      )}

      {snap.decision !== "gone" && !readable && data.length > 0 && (
        <View style={s.banner}>
          <Text style={s.bannerText}>{stateMessage(snap.model.state, snap.model.agent)}</Text>
        </View>
      )}

      <View style={s.fill}>
        {snap.decision === "gone" || data.length === 0 ? (
          <View style={s.empty}>
            {snap.decision === "gone" ? (
              <>
                <Text style={s.emptyText}>Este terminal não está mais aberto no PC.</Text>
                <Pressable style={s.link} onPress={onBack} accessibilityRole="button">
                  <Text style={s.linkLabel}>Voltar para a lista</Text>
                </Pressable>
              </>
            ) : failure ? (
              <>
                <Text style={s.emptyText} accessibilityRole="alert">
                  {failure}
                </Text>
                <Pressable style={[s.bandBtn, { backgroundColor: c.brand }]} onPress={onTerminal} accessibilityRole="button">
                  <Text style={[s.btnText, { color: c.brandInk }]}>Abrir o terminal</Text>
                </Pressable>
                <Pressable style={s.link} onPress={tryAgain} accessibilityRole="button">
                  <Text style={s.linkLabel}>Tentar de novo</Text>
                </Pressable>
              </>
            ) : (
              <>
                {!readable && <ActivityIndicator color={c.muted} />}
                <Text style={s.emptyText}>{readable ? "Nenhuma mensagem ainda." : stateMessage("")}</Text>
              </>
            )}
          </View>
        ) : (
          <ReaderContext.Provider value={listen}>
            <FlatList
              ref={list}
              inverted
              data={data}
              keyExtractor={(i) => i.key}
              renderItem={renderItem}
              contentContainerStyle={s.listContent}
              onScroll={onListScroll}
              onScrollBeginDrag={() => {
                dragged.current = true;
              }}
              scrollEventThrottle={32}
              // lendo mais acima: o que chega embaixo não mexe no que está na tela
              maintainVisibleContentPosition={stick ? undefined : { minIndexForVisible: 0 }}
              onContentSizeChange={() => {
                if (follow.current.stick && follow.current.offset > 0) toEnd();
              }}
              onEndReachedThreshold={0.4}
              onEndReached={() => {
                // só depois de a pessoa rolar: abrir a conversa não busca o histórico inteiro
                if (dragged.current) chat.older();
              }}
              ListFooterComponent={
                snap.model.hasOlder ? (
                  <Pressable style={s.older} disabled={snap.loadingOlder} onPress={() => chat.older()} accessibilityRole="button">
                    {snap.loadingOlder ? <ActivityIndicator color={c.brand} /> : <Text style={s.linkLabel}>Mostrar anteriores</Text>}
                  </Pressable>
                ) : null
              }
              keyboardShouldPersistTaps="handled"
              keyboardDismissMode={Platform.OS === "ios" ? "interactive" : "none"}
              initialNumToRender={16}
              windowSize={11}
            />
          </ReaderContext.Provider>
        )}
        {away && data.length > 0 && snap.decision !== "gone" && (
          <Pressable style={s.live} onPress={toEnd} accessibilityRole="button">
            <Ionicons name="arrow-down" size={16} color={c.brandInk} />
            <Text style={[s.btnText, { color: c.brandInk, fontSize: 14 }]}>Ir ao fim</Text>
          </Pressable>
        )}
      </View>

      {snap.decision !== "gone" && (
        <Composer suggestions={pref.claudeSuggestion} reader={reader} chat={chat} snap={snap} drafts={drafts} pane={pane} online={online} dictation={dictation} s={s} c={colors} keyboard={keyboard} bottom={insets.bottom} onSent={toEnd} />
      )}

      <Modal visible={menu} transparent animationType="fade" onRequestClose={() => setMenu(false)}>
        <Pressable style={s.scrim} onPress={() => setMenu(false)} accessibilityLabel="Fechar o menu" />
        <View style={[s.menu, { top: (under ?? insets.top) + 52 }]} accessibilityViewIsModal>
          <View style={s.menuRow}>
            <Text style={s.menuText}>Tamanho do texto</Text>
            <View style={{ flexDirection: "row", gap: 6 }}>
              <Pressable style={[s.stepBtn, pref.scale <= SCALE_MIN && s.off]} disabled={pref.scale <= SCALE_MIN} onPress={() => prefs.setScale(pref.scale - SCALE_STEP)} accessibilityRole="button" accessibilityLabel="Diminuir">
                <Text style={s.menuText}>A−</Text>
              </Pressable>
              <Pressable style={[s.stepBtn, pref.scale >= SCALE_MAX && s.off]} disabled={pref.scale >= SCALE_MAX} onPress={() => prefs.setScale(pref.scale + SCALE_STEP)} accessibilityRole="button" accessibilityLabel="Aumentar">
                <Text style={s.menuText}>A+</Text>
              </Pressable>
            </View>
          </View>
          <Pressable style={s.menuRow} onPress={() => prefs.setClaudeSuggestion(!pref.claudeSuggestion)} accessibilityRole="switch" accessibilityState={{ checked: pref.claudeSuggestion }}>
            <Text style={[s.menuText, { flexShrink: 1 }]}>{chatTexts().suggestionMenu}</Text>
            <Ionicons name={pref.claudeSuggestion ? "checkbox" : "square-outline"} size={18} color={c.muted} />
          </Pressable>
          <Pressable
            style={s.menuRow}
            onPress={() => {
              setMenu(false);
              setPanelNow(Date.now());
              setPanel(true);
            }}
            accessibilityRole="button"
          >
            <Text style={s.menuText}>{`Áudios e textos${listed.length ? ` (${listed.length}${failed ? `, ${failed} com falha` : ""})` : ""}`}</Text>
            <Ionicons name="pulse" size={18} color={c.muted} />
          </Pressable>
          <Pressable
            style={s.menuRow}
            onPress={() => {
              setMenu(false);
              onTerminal();
            }}
            accessibilityRole="button"
          >
            <Text style={s.menuText}>Comandos “/” e arquivos</Text>
            <Ionicons name="terminal-outline" size={18} color={c.muted} />
          </Pressable>
        </View>
      </Modal>
      <TakesPanel
        visible={panel}
        takes={listed}
        now={panelNow}
        host={host}
        onClose={() => setPanel(false)}
        onPlace={(t) => {
          setPanel(false);
          void dictation.place(t);
        }}
        onChangeServer={onChangeServer}
      />
    </KeyboardAvoidingView>
  );
}

/** Em uma frase, por que a conversa não abriu; null = ainda dá para esperar. */
function openFailure(snap: ChatSnapshot, slow: boolean): string | null {
  if (snap.conn === "auth") return "O PC recusou a sessão deste celular.";
  if (snap.conn === "offline") return "O PC está desconectado do servidor.";
  if (snap.model.state) return stateMessage(snap.model.state, snap.model.agent);
  if (!slow) return null;
  if (snap.conn !== "open") return "Não consegui conectar ao PC.";
  return snap.error ? `O PC não mandou a conversa: ${snap.error}.` : "O PC não respondeu com a conversa.";
}

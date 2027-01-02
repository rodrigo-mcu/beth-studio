import Ionicons from "@expo/vector-icons/Ionicons";
import { addNetworkStateListener, getNetworkStateAsync } from "expo-network";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Alert, AppState, Linking, Pressable, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { WebView, type WebViewMessageEvent } from "react-native-webview";
import type { DraftStore } from "@/chat/drafts";
import { originOf } from "@/config/domain";
import { loadPassword, loadSession } from "@/storage/secrets";
import { clock } from "@/voice/describe";
import { pageVoiceState } from "@/voice/pageState";
import { retryDelayMs } from "@/voice/retry";
import type { Take } from "@/voice/queue";
import { voice } from "@/voice/service";
import {
  appBootScript,
  deliverTextScript,
  draftScript,
  isAllowedNavigation,
  isLightColor,
  levelScript,
  loginScript,
  nativeBar,
  pageTextScript,
  parseAck,
  parsePageMessage,
  queueScript,
  recStateScript,
  resumeScript,
  shouldWake,
  sideScript,
  voiceStateScript,
  wakeScript,
  type Presence,
} from "@/web/inject";
import { askPrivacy } from "./askPrivacy";
import { Banner, Button } from "./components";
import { TakesPanel } from "./TakesPanel";
import { C } from "./theme";

// Casca fina: o web app do celular dentro de um WebView. Uma tarja só: com a
// página nova, o menu do app (lista de áudios e textos, trocar servidor) fica
// no ⋮ da página e a barra nativa de cima some; sobra a faixa do relógio,
// pintada com a cor do topo da página. A barra volta enquanto grava (tempo,
// parar, descartar) se a página não mostra a gravação em tela cheia, na tela
// de erro, nas telas da página sem ⋮ e com página
// antiga (web/inject.ts, nativeBar). O microfone é UM só: o botão da página,
// embaixo, grava pelo app. Só com uma página antiga, que não avisa
// "mic-ready", o microfone fica na barra.

/** Espera da página antiga: sem "caps" até este tempo depois de carregar, a barra aparece. */
const CAPS_WAIT_MS = 2000;

interface ShellProps {
  host: string;
  onChangeServer: () => void;
  onSubscription?: () => void;
  /**
   * Lista nativa (2026-12-13): o que a página abre primeiro ("pane=12",
   * "launch", "grid" ou "painel", vai no # da URL). Sem isso, a página abre na lista
   * dela, como antes.
   */
  start?: string;
  /** Voltar da página num terminal aberto pela lista nativa */
  onList?: () => void;
  /** tema do app, posto na página antes de ela carregar (só com a lista nativa) */
  theme?: string;
  /** a página trocou o tema pelo menu dela */
  onTheme?: (theme: string) => void;
  /** false: a fila de voz é da lista nativa (que fica montada por baixo); o Shell não a liga nem desliga */
  ownsVoice?: boolean;
  /** o lado Terminal do seletor Chat | Terminal (que fica acima desta tela) */
  sw?: {
    pane: number;
    /** false: escondida atrás do Chat */
    active: boolean;
    drafts: DraftStore | null;
    /** a página disse que sabe ficar escondida (ou recarregou) */
    onSleeps: (yes: boolean) => void;
  };
}

export function Shell({ host, onChangeServer, onSubscription, start, onList, theme, onTheme, ownsVoice = true, sw }: ShellProps) {
  const insets = useSafeAreaInsets();
  // com o seletor, o relógio e a área dele são de quem monta
  const top = sw ? 0 : insets.top;
  const active = sw?.active ?? true;
  const web = useRef<WebView>(null);
  const snap = useSyncExternalStore(voice.subscribe, voice.getSnapshot);
  const [now, setNow] = useState(() => Date.now());
  const [panel, setPanel] = useState(false);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  // a página mostra o microfone do app embaixo: a barra de cima não mostra outro
  const [pageMic, setPageMic] = useState(false);
  // a página nova mostra o estado da voz (Transcrevendo…, falhou...) e recebe o texto ela mesma
  const [pageVoice, setPageVoice] = useState(false);
  const pageVoiceRef = useRef(false);
  useEffect(() => {
    pageVoiceRef.current = pageVoice;
  }, [pageVoice]);
  // a página mostra a gravação em tela cheia: a barra vermelha não aparece
  const [pageRec, setPageRec] = useState(false);
  // por que a última gravação parou sem áudio (sem som, microfone ocupado): a página mostra
  const [recError, setRecError] = useState<string | null>(null);
  // o áudio que acabou de ser gravado nesta tela: é dele que a página mostra o estado
  const [watch, setWatch] = useState<string | null>(null);
  const [online, setOnline] = useState(true);
  // o que a página disse do menu (null: ainda nada), cor do topo dela, e se já deu tempo de dizer
  const [pageMenu, setPageMenu] = useState<boolean | null>(null);
  const [pageBg, setPageBg] = useState<string | null>(null);
  const [settled, setSettled] = useState(false);
  const [loadedAt, setLoadedAt] = useState(0);
  useEffect(() => {
    if (!loadedAt) return;
    const t = setTimeout(() => setSettled(true), CAPS_WAIT_MS);
    return () => clearTimeout(t);
  }, [loadedAt]);
  const origin = originOf(host);
  const mainUrl = `${origin}/`;
  const startUrl = start ? `${mainUrl}#${start}` : mainUrl;
  // o tema vai só na primeira carga: depois, quem manda é o menu da página
  const [boot] = useState(() => appBootScript(start ? { list: true, theme, switchPane: sw?.pane } : {}));
  // primeiro tema que a página diz numa carga é o que já estava; mudança depois disso = a pessoa trocou no menu dela
  const pageTheme = useRef<string | null>(null);

  // A senha (ou a sessão do QR code) só é lida do cofre aqui e usada para
  // entrar dentro da página do próprio servidor.
  const passwordRef = useRef("");
  const sessionRef = useRef("");
  useEffect(() => {
    void Promise.all([loadPassword(), loadSession()]).then(([p, sess]) => {
      passwordRef.current = p ?? "";
      sessionRef.current = sess ?? "";
    });
  }, [host]);

  // --- fila de voz
  useEffect(() => {
    if (!ownsVoice) return;
    void voice.init(host, loadPassword, loadSession);
    return () => voice.shutdown();
  }, [host, ownsVoice]);

  useEffect(() => {
    if (!snap.recording && !panel) return;
    const t = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(t);
  }, [snap.recording, panel]);

  // --- reconexão rápida: voltou ao app / voltou a rede
  const reload = useCallback(() => {
    setFailed(false);
    web.current?.reload();
  }, []);
  const failedRef = useRef(failed);
  useEffect(() => {
    failedRef.current = failed;
  }, [failed]);
  const presence = useRef<Presence>({ appState: AppState.currentState, online: true });
  useEffect(() => {
    const apply = (patch: Partial<Presence>) => {
      const prev = presence.current;
      const next = { ...prev, ...patch };
      presence.current = next;
      setOnline(next.online);
      if (!shouldWake(prev, next)) return;
      voice.wake();
      if (failedRef.current) {
        setAttempt(0);
        reload();
      } else {
        web.current?.injectJavaScript(wakeScript());
      }
    };
    const sub = AppState.addEventListener("change", (s) => apply({ appState: s }));
    const net = addNetworkStateListener((e) => apply({ online: e.isConnected !== false && e.isInternetReachable !== false }));
    void getNetworkStateAsync().then((e) => {
      presence.current = { ...presence.current, online: e.isConnected !== false };
      setOnline(e.isConnected !== false);
    });
    return () => {
      sub.remove();
      net.remove();
    };
  }, [reload]);

  // Página que não carregou (sem rede, PC desligado): tenta de novo sozinha, 2, 4, 8, 15, 30 s.
  useEffect(() => {
    if (!failed || !active) return;
    const t = setTimeout(() => {
      setAttempt((a) => a + 1);
      reload();
    }, retryDelayMs(attempt));
    return () => clearTimeout(t);
  }, [failed, attempt, reload, active]);

  // --- texto pronto -> campo de mensagem do web app
  const offered = useRef(new Set<string>());
  const place = useCallback((t: Take) => {
    if (t.text) web.current?.injectJavaScript(pageVoiceRef.current ? pageTextScript(t.id, t.text) : deliverTextScript(t.id, t.text));
  }, []);
  useEffect(() => {
    if (!active) return;
    for (const t of snap.takes) {
      // o ditado de uma conversa com IA não cai sozinho num terminal
      if (t.status === "ready" && t.chat === undefined && !offered.current.has(t.id)) {
        offered.current.add(t.id);
        place(t);
      }
    }
  }, [snap.takes, place, active]);

  // --- o seletor: a página dorme escondida e o rascunho vai junto
  const pane = sw?.pane;
  const drafts = sw?.drafts;
  const toPage = useCallback(() => {
    if (pane === undefined) return;
    web.current?.injectJavaScript(sideScript(active));
    if (active && drafts) {
      const d = drafts.get(pane);
      web.current?.injectJavaScript(draftScript(pane, d.text, d.voice, d.fromPc));
    }
  }, [pane, drafts, active]);
  useEffect(() => toPage(), [toPage]);

  const changeServer = () => {
    Alert.alert("Trocar servidor ou senha", `Este celular sai de ${host} e volta para a tela de conectar (QR code ou domínio e senha). Os áudios na lista continuam guardados.`, [
      { text: "Cancelar", style: "cancel" },
      { text: "Trocar", style: "destructive", onPress: onChangeServer },
    ]);
  };

  const onMessage = (e: WebViewMessageEvent) => {
    const msg = parsePageMessage(e.nativeEvent.data);
    if (msg?.kind === "side-ok") {
      sw?.onSleeps(true);
      return toPage();
    }
    if (msg?.kind === "draft") {
      if (!sw?.drafts || msg.pane !== sw.pane) return;
      const cur = sw.drafts.get(msg.pane);
      if (cur.text !== msg.text || cur.voice !== msg.voice) sw.drafts.set(msg.pane, { text: msg.text, voice: msg.voice, raw: null, fromPc: !!msg.text.trim() && (msg.fromPc || cur.fromPc) });
      return;
    }
    if (msg?.kind === "mic-ready") return setPageMic(true);
    if (msg?.kind === "mic") return void onMic();
    if (msg?.kind === "mic-cancel") return void voice.cancelRecording();
    if (msg?.kind === "rec-ui") return setPageRec(msg.on);
    if (msg?.kind === "takes") return setPanel(true);
    if (msg?.kind === "server") return changeServer();
    if (msg?.kind === "list") return onList?.();
    if (msg?.kind === "voice-ui") return setPageVoice(true);
    if (msg?.kind === "voice-cancel") return voice.cancelSend(msg.id);
    if (msg?.kind === "voice-retry") {
      setWatch(msg.id);
      return voice.retry(msg.id);
    }
    if (msg?.kind === "voice-discard") {
      voice.discard(msg.id);
      return voice.notice("Áudio descartado.");
    }
    if (msg?.kind === "caps") {
      setPageMenu(msg.menu);
      if (msg.bg) setPageBg(msg.bg);
      if (msg.theme) {
        if (pageTheme.current !== null && msg.theme !== pageTheme.current) onTheme?.(msg.theme);
        pageTheme.current = msg.theme;
      }
      return;
    }
    const ack = parseAck(e.nativeEvent.data);
    if (!ack) return;
    if (ack.ok) voice.delivered(ack.id);
    else voice.notice("Abra um terminal para receber o texto. Ele está guardado na lista.", true);
  };

  const onMic = async () => {
    if (snap.recording) {
      const id = await voice.stopRecording();
      if (id) setWatch(id);
      else setRecError(voice.getSnapshot().notice?.text ?? null);
      return;
    }
    setRecError(null);
    if (!(await voice.ensurePrivacy(askPrivacy))) return;
    await voice.startRecording();
  };

  // botão da página mostra "parar" enquanto o app grava
  const recording = !!snap.recording;
  const recJs = recStateScript(recording, { startedAt: snap.recording?.startedAt ?? null, error: recording ? null : recError });
  useEffect(() => {
    web.current?.injectJavaScript(recJs);
  }, [recJs]);
  // o medidor muda o snap a cada leitura: um nível por leitura para a onda da página
  useEffect(() => {
    if (snap.recording && pageRec) web.current?.injectJavaScript(levelScript(snap.level));
  }, [snap, pageRec]);

  const waiting = snap.takes.filter((t) => t.status !== "recording" || t.parts.length > 0);
  const ready = snap.takes.filter((t) => t.status === "ready").length;
  const failedTakes = snap.takes.filter((t) => t.status === "failed").length;
  const elapsed = snap.recording ? now - snap.recording.startedAt : 0;
  const bar = nativeBar({ menu: pageMenu, settled, failed, recording, pageRec });
  const band = pageBg ?? C.bgPanel;

  // estado do áudio recém-gravado para a barra de voz da página (some quando o texto entra ou o áudio é descartado)
  const watched = watch ? snap.takes.find((t) => t.id === watch) : undefined;
  const voiceState = pageVoice ? pageVoiceState(watched, online) : null;
  const voiceJs = voiceStateScript(voiceState);
  useEffect(() => {
    web.current?.injectJavaScript(voiceJs);
  }, [voiceJs]);

  // fila do app para o selo do ⋮ da página
  const queue = queueScript({ waiting: waiting.length, failed: failedTakes, ready });
  useEffect(() => {
    web.current?.injectJavaScript(queue);
  }, [queue]);

  return (
    <View style={s.root}>
      {bar === "none" ? (
        <>
          {!sw && <StatusBar style={isLightColor(band) ? "dark" : "light"} />}
          <View style={{ height: top, backgroundColor: band }} />
        </>
      ) : (
        <View style={[s.bar, { paddingTop: top + 4 }, snap.recording && s.barRec]}>
          {!sw && <StatusBar style="light" />}
          {snap.recording ? (
            <>
              <Ionicons name="radio-button-on" size={16} color={C.err} />
              <Text style={s.timer}>{clock(elapsed)}</Text>
              <View style={s.meter}>
                <View style={[s.meterFill, { width: `${Math.round(snap.level * 100)}%` }]} />
              </View>
              <Pressable style={s.iconBtn} onPress={() => void voice.cancelRecording()} accessibilityRole="button" accessibilityLabel="Descartar gravação">
                <Ionicons name="close" size={24} color={C.text1} />
              </Pressable>
              <Pressable style={[s.iconBtn, s.stop]} onPress={() => void onMic()} accessibilityRole="button" accessibilityLabel="Parar e transcrever">
                <Ionicons name="checkmark" size={22} color={C.text1} />
              </Pressable>
            </>
          ) : (
            <>
              <Text style={s.brand}>Beth Studio</Text>
              <View style={{ flex: 1 }} />
              <Pressable style={s.iconBtn} onPress={() => setPanel(true)} accessibilityRole="button" accessibilityLabel={`Áudios e textos, ${waiting.length} na lista`}>
                <Ionicons name="list" size={24} color={failedTakes ? C.err : C.text1} />
                {waiting.length > 0 && (
                  <View style={[s.badge, failedTakes > 0 && { backgroundColor: C.err }]}>
                    <Text style={s.badgeText}>{waiting.length}</Text>
                  </View>
                )}
              </Pressable>
              {!pageMic && (
                <Pressable style={[s.iconBtn, s.mic]} onPress={() => void onMic()} accessibilityRole="button" accessibilityLabel="Gravar voz">
                  <Ionicons name="mic" size={22} color={C.text1} />
                </Pressable>
              )}
            </>
          )}
        </View>
      )}

      {snap.notice && (
        <Banner kind={snap.notice.error ? "error" : "info"} onClose={voice.dismissNotice}>
          {snap.notice.text}
        </Banner>
      )}
      {ready > 0 && !panel && !snap.notice && (
        <Banner kind="info">{ready === 1 ? "Há um texto pronto na lista." : `Há ${ready} textos prontos na lista.`}</Banner>
      )}

      <View style={s.web}>
        <WebView
          ref={web}
          source={{ uri: startUrl }}
          style={s.webview}
          originWhitelist={[origin]}
          setSupportMultipleWindows={false}
          mediaCapturePermissionGrantType="grant"
          allowsInlineMediaPlayback
          mediaPlaybackRequiresUserAction={false}
          allowsBackForwardNavigationGestures={false}
          pullToRefreshEnabled
          onMessage={onMessage}
          injectedJavaScriptBeforeContentLoaded={boot}
          onLoadStart={() => {
            pageTheme.current = null;
            setPageMic(false);
            setPageVoice(false);
            setPageRec(false);
            setPageMenu(null);
            setSettled(false);
            sw?.onSleeps(false);
          }}
          onShouldStartLoadWithRequest={(r) => {
            if (isAllowedNavigation(r.url, host)) return true;
            if (/^https:\/\//i.test(r.url)) void Linking.openURL(r.url).catch(() => undefined);
            return false;
          }}
          onLoadEnd={(e) => {
            const url = e.nativeEvent.url;
            if (!url.startsWith("https://") || !isAllowedNavigation(url, host)) return;
            // de novo depois de carregar: no Android o script de antes da página pode chegar tarde
            web.current?.injectJavaScript(recJs);
            web.current?.injectJavaScript(queue);
            web.current?.injectJavaScript(voiceJs);
            toPage();
            setLoadedAt(Date.now());
            if (passwordRef.current) web.current?.injectJavaScript(loginScript(passwordRef.current));
            else if (sessionRef.current) web.current?.injectJavaScript(resumeScript(sessionRef.current));
          }}
          onLoad={() => {
            setFailed(false);
            setAttempt(0);
          }}
          onError={() => setFailed(true)}
          onHttpError={(e) => {
            if ((e.nativeEvent.url === mainUrl || e.nativeEvent.url === startUrl) && e.nativeEvent.statusCode >= 500) setFailed(true);
          }}
          onContentProcessDidTerminate={reload}
          onRenderProcessGone={reload}
        />
        {failed && (
          <View style={s.offline}>
            <Ionicons name="cloud-offline-outline" size={40} color={C.text2} />
            <Text style={s.offTitle}>Sem conexão com o servidor</Text>
            <Text style={s.offText}>O app tenta de novo sozinho e quando a rede voltar. Seus áudios continuam guardados.</Text>
            <Button
              label="Tentar agora"
              icon="refresh"
              onPress={() => {
                setAttempt(0);
                reload();
              }}
            />
            <Button label="Trocar servidor ou senha" kind="secondary" icon="swap-horizontal-outline" onPress={changeServer} />
          </View>
        )}
      </View>

      <TakesPanel visible={panel} takes={waiting} now={now} host={host} onClose={() => setPanel(false)} onPlace={place} onChangeServer={onChangeServer} onSubscription={onSubscription} />
    </View>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  bar: { flexDirection: "row", alignItems: "center", gap: 8, paddingHorizontal: 12, paddingBottom: 4, backgroundColor: C.bgPanel, borderBottomWidth: 1, borderColor: C.border },
  barRec: { backgroundColor: "#3B1219" },
  brand: { color: C.text2, fontSize: 14, fontWeight: "600" },
  iconBtn: { minWidth: 44, height: 40, borderRadius: 8, alignItems: "center", justifyContent: "center" },
  mic: { backgroundColor: C.accent },
  stop: { backgroundColor: "#7F1D1D" },
  timer: { color: C.text1, fontSize: 16, fontVariant: ["tabular-nums"], minWidth: 48 },
  meter: { flex: 1, height: 8, borderRadius: 4, backgroundColor: "#00000055", overflow: "hidden" },
  meterFill: { height: 8, backgroundColor: C.err },
  badge: { position: "absolute", top: 2, right: 2, minWidth: 18, height: 18, borderRadius: 9, backgroundColor: C.accent, alignItems: "center", justifyContent: "center", paddingHorizontal: 4 },
  badgeText: { color: C.text1, fontSize: 11, fontWeight: "700" },
  web: { flex: 1 },
  webview: { flex: 1, backgroundColor: C.bgBody },
  offline: { position: "absolute", top: 0, left: 0, right: 0, bottom: 0, backgroundColor: C.bgBody, alignItems: "center", justifyContent: "center", gap: 12, padding: 32 },
  offTitle: { color: C.text1, fontSize: 18, fontWeight: "600" },
  offText: { color: C.text2, fontSize: 14, textAlign: "center", lineHeight: 20 },
});

import Ionicons from "@expo/vector-icons/Ionicons";
import { StatusBar } from "expo-status-bar";
import { useEffect, useRef, useState } from "react";
import { Alert, Linking, Pressable, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { WebView, type WebViewMessageEvent } from "react-native-webview";
import { DEMO } from "@/billing/texts";
import { DEMO_PAGE_HTML } from "@/demo/demoPage.generated";
import { BASE_URL, demoBootScript, demoNavigation, type DemoShot } from "@/demo/page";
import { DemoRecorder } from "@/demo/recorder";
import type { Lang } from "@/i18n/lang";
import { clock } from "@/voice/describe";
import { deliverTextScript, isLightColor, parsePageMessage, queueScript, recStateScript } from "@/web/inject";
import { Banner } from "./components";
import { C } from "./theme";

// "Ver demonstração": a mesma página do celular, empacotada no app com um
// servidor de mentira (bethstudio-web/frontend/src/phone/demo), sem rede.
// Faixa fixa em cima avisa que é demonstração e tem "Sair". O microfone grava
// de verdade, mas o áudio é apagado: a fila só mostra o que aconteceria.

interface Props {
  lang: Lang;
  /** só para capturas de tela da loja (bethstudio://demo?shot=...) */
  shot?: DemoShot | null;
  onExit: () => void;
  onConnect: () => void;
}

export function DemoShell({ lang, shot = null, onExit, onConnect }: Props) {
  const t = DEMO[lang];
  const insets = useSafeAreaInsets();
  const web = useRef<WebView>(null);
  const rec = useRef(new DemoRecorder());
  const asked = useRef(false);
  const [band, setBand] = useState<string>(C.bgPanel);
  const [recording, setRecording] = useState<{ startedAt: number } | null>(() => (shot === "voice" ? { startedAt: Date.now() - 7000 } : null));
  const [level, setLevel] = useState(shot === "voice" ? 0.62 : 0);
  const [now, setNow] = useState(() => Date.now());
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    if (!recording) return;
    const iv = setInterval(() => {
      setNow(Date.now());
      if (rec.current.recording) setLevel(rec.current.level());
    }, 200);
    return () => clearInterval(iv);
  }, [recording]);

  useEffect(() => {
    web.current?.injectJavaScript(recStateScript(!!recording));
  }, [recording]);

  // sai da demonstração no meio de uma gravação: o arquivo é apagado
  useEffect(() => {
    const r = rec.current;
    return () => void r.stop();
  }, []);

  const askPrivacy = () =>
    new Promise<boolean>((resolve) => {
      if (asked.current) return resolve(true);
      Alert.alert(lang === "pt" ? "Gravar voz" : "Record voice", t.privacy, [
        { text: t.privacyNo, style: "cancel", onPress: () => resolve(false) },
        {
          text: t.privacyOk,
          onPress: () => {
            asked.current = true;
            resolve(true);
          },
        },
      ]);
    });

  const stop = async () => {
    const seconds = shot === "voice" && !rec.current.recording ? 7 : await rec.current.stop();
    setRecording(null);
    setLevel(0);
    // o que aconteceria conectado: o áudio entra na fila, vira texto e vai para o campo
    web.current?.injectJavaScript(queueScript({ waiting: 1, failed: 0, ready: 0 }));
    setTimeout(() => {
      web.current?.injectJavaScript(deliverTextScript("demo", DEMO_DICTATED[lang]));
      web.current?.injectJavaScript(queueScript({ waiting: 0, failed: 0, ready: 0 }));
    }, 1200);
    setNotice(t.recorded(seconds));
  };

  const onMic = async () => {
    if (recording) return stop();
    if (!(await askPrivacy())) return;
    const r = await rec.current.start();
    if (r === "denied") return setNotice(t.micBlocked);
    if (r !== "ok") return;
    setNotice(null);
    setRecording({ startedAt: Date.now() });
  };

  const cancel = async () => {
    await rec.current.stop();
    setRecording(null);
    setLevel(0);
  };

  const onMessage = (e: WebViewMessageEvent) => {
    const msg = parsePageMessage(e.nativeEvent.data);
    if (!msg) return;
    if (msg.kind === "mic") return void onMic();
    if (msg.kind === "takes") return Alert.alert(lang === "pt" ? "Áudios e textos" : "Recordings and texts", t.menuTakes);
    if (msg.kind === "server") return onConnect();
    if (msg.kind === "caps" && msg.bg) setBand(msg.bg);
  };

  const light = isLightColor(band);
  return (
    <View style={s.root}>
      <StatusBar style={recording ? "light" : light ? "dark" : "light"} />
      <View style={[s.top, { paddingTop: insets.top }, recording ? s.topRec : { backgroundColor: C.accentSoft }]}>
        {recording ? (
          <View style={s.line}>
            <Ionicons name="radio-button-on" size={16} color={C.err} />
            <Text style={s.timer}>{clock(now - recording.startedAt)}</Text>
            <View style={s.meter}>
              <View style={[s.meterFill, { width: `${Math.round(level * 100)}%` }]} />
            </View>
            <Pressable style={s.iconBtn} onPress={() => void cancel()} accessibilityRole="button" accessibilityLabel={lang === "pt" ? "Descartar gravação" : "Discard recording"}>
              <Ionicons name="close" size={24} color={C.text1} />
            </Pressable>
            <Pressable style={[s.iconBtn, s.stop]} onPress={() => void stop()} accessibilityRole="button" accessibilityLabel={lang === "pt" ? "Parar" : "Stop"}>
              <Ionicons name="checkmark" size={22} color={C.text1} />
            </Pressable>
          </View>
        ) : (
          <View style={s.line}>
            <Ionicons name="play-circle-outline" size={18} color={C.accentText} />
            <Text style={s.bannerText} numberOfLines={2}>
              {t.banner}
            </Text>
            <Pressable style={s.exit} onPress={onExit} accessibilityRole="button" accessibilityLabel={t.exit}>
              <Text style={s.exitText}>{t.exit}</Text>
            </Pressable>
          </View>
        )}
      </View>
      {notice && (
        <Banner kind="info" onClose={() => setNotice(null)}>
          {notice}
        </Banner>
      )}
      <WebView
        ref={web}
        source={{ html: DEMO_PAGE_HTML, baseUrl: BASE_URL }}
        style={s.web}
        originWhitelist={["*"]}
        setSupportMultipleWindows={false}
        allowsBackForwardNavigationGestures={false}
        injectedJavaScriptBeforeContentLoaded={demoBootScript(lang, shot)}
        onMessage={onMessage}
        onShouldStartLoadWithRequest={(r) => {
          const v = demoNavigation(r.url);
          if (v === "external") void Linking.openURL(r.url).catch(() => undefined);
          return v === "stay";
        }}
        onLoadEnd={() => {
          web.current?.injectJavaScript(recStateScript(!!recording));
          web.current?.injectJavaScript(queueScript({ waiting: 0, failed: 0, ready: 0 }));
        }}
      />
    </View>
  );
}

const DEMO_DICTATED: Record<Lang, string> = {
  pt: "rode os testes de novo e me mostre o resultado",
  en: "run the tests again and show me the result",
};

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  top: { paddingHorizontal: 12, paddingBottom: 6, borderBottomWidth: 1, borderColor: C.border },
  topRec: { backgroundColor: "#3B1219" },
  line: { flexDirection: "row", alignItems: "center", gap: 8, minHeight: 44 },
  bannerText: { color: C.text1, fontSize: 13.5, fontWeight: "600", flex: 1 },
  exit: { minHeight: 36, paddingHorizontal: 14, borderRadius: 18, backgroundColor: C.accent, alignItems: "center", justifyContent: "center" },
  exitText: { color: C.text1, fontSize: 14, fontWeight: "700" },
  iconBtn: { minWidth: 44, height: 40, borderRadius: 8, alignItems: "center", justifyContent: "center" },
  stop: { backgroundColor: "#7F1D1D" },
  timer: { color: C.text1, fontSize: 16, fontVariant: ["tabular-nums"], minWidth: 48 },
  meter: { flex: 1, height: 8, borderRadius: 4, backgroundColor: "#00000055", overflow: "hidden" },
  meterFill: { height: 8, backgroundColor: C.err },
  web: { flex: 1, backgroundColor: C.bgBody },
});

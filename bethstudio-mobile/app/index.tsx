import { router, useFocusEffect } from "expo-router";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Platform, Settings, View } from "react-native";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { wipeIa } from "@/ia/local";
import { deviceLang } from "@/i18n/lang";
import { wipeSsh } from "@/ssh/pcServers";
import { clearCredentials, loadHost, loadPassword, loadSession } from "@/storage/secrets";
import { Paywall } from "@/ui/Paywall";
import { Setup } from "@/ui/Setup";
import { TerminalList } from "@/ui/TerminalList";
import { C } from "@/ui/theme";

// Tela inicial: na primeira vez pede o domínio e a senha (ou o QR code do Beth
// Studio); depois mostra a lista nativa de terminais (TerminalList). Tocar num
// terminal abre /terminal/<id> (app/terminal/[id].tsx): a página do celular,
// em WebView, já naquele terminal (migração para telas nativas, fase 1).
//
// No iOS, conectar ao PC exige a assinatura Beth Studio Pro (ou o teste
// grátis): sem ela, a tela de assinatura (Paywall) aparece no lugar. A
// demonstração ("Ver demonstração", app/demo.tsx) é sempre livre.

/** Espera máxima pela loja antes de decidir (sem rede, vale o que estiver guardado). */
const STORE_WAIT_MS = 6000;

async function loadState(): Promise<State> {
  const [host, password, session] = await Promise.all([loadHost(), loadPassword(), loadSession()]);
  return host && (password || session) ? { kind: "ready", host } : { kind: "setup" };
}

type State = { kind: "loading" } | { kind: "setup" } | { kind: "ready"; host: string };

export default function Home() {
  const [state, setState] = useState<State>({ kind: "loading" });
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  const [storeWaited, setStoreWaited] = useState(false);
  const [paywall, setPaywall] = useState(false);
  const lang = deviceLang();
  useEffect(() => {
    void billing.start();
    const t = setTimeout(() => setStoreWaited(true), STORE_WAIT_MS);
    return () => clearTimeout(t);
  }, []);
  const allowed = connectAllowed(bill.required, bill.testBuild, bill.access);
  const openDemo = useCallback(() => router.push("/demo"), []);
  const closePaywall = useCallback(() => setPaywall(false), []);

  // Capturas da loja no simulador: `xcrun simctl launch <udid> br.com.mcu.bethstudio
  // -bethDemoShot chat -bethDemoLang en` abre a demonstração na tela pedida
  // (argumentos de inicialização viram NSUserDefaults; o link bethstudio://demo
  // pede confirmação do sistema e não serve para automatizar).
  useEffect(() => {
    if (Platform.OS !== "ios") return;
    const shot = Settings.get("bethDemoShot");
    if (typeof shot !== "string" || !shot) return;
    const l = Settings.get("bethDemoLang");
    router.push(`/demo?shot=${encodeURIComponent(shot)}&lang=${encodeURIComponent(typeof l === "string" ? l : "")}`);
  }, []);

  const refresh = useCallback(async () => {
    setState(await loadState());
  }, []);

  useEffect(() => {
    let alive = true;
    void loadState().then((st) => {
      if (alive) setState(st);
    });
    return () => {
      alive = false;
    };
  }, []);

  // Volta de app/pair.tsx (link bethstudio://pair aberto pela câmera): relê o cofre.
  useFocusEffect(
    useCallback(() => {
      void refresh();
    }, [refresh]),
  );

  const storeUnknown = bill.required && !bill.checked && !storeWaited;
  if (state.kind === "loading" || (state.kind === "ready" && storeUnknown)) {
    return (
      <View style={{ flex: 1, backgroundColor: C.bgBody, alignItems: "center", justifyContent: "center" }}>
        <ActivityIndicator color={C.accentText} />
      </View>
    );
  }
  // versão de teste: a tela de assinatura só abre pelo menu (para o revisor ver a compra)
  const openSubscription = bill.testBuild ? () => setPaywall(true) : undefined;
  if (state.kind === "setup") {
    if (paywall && (!allowed || bill.testBuild)) return <Paywall lang={lang} onAllowed={closePaywall} onDemo={openDemo} onBack={closePaywall} />;
    return <Setup onDone={refresh} onDemo={openDemo} allowed={allowed} onNeedSubscription={() => setPaywall(true)} onSubscription={openSubscription} />;
  }
  if (!allowed) return <Paywall lang={lang} onAllowed={refresh} onDemo={openDemo} />;
  if (paywall && bill.testBuild) return <Paywall lang={lang} onAllowed={closePaywall} onDemo={openDemo} onBack={closePaywall} />;
  return (
    <TerminalList
      host={state.host}
      onSubscription={openSubscription}
      onChangeServer={async () => {
        await clearCredentials();
        await Promise.allSettled([wipeIa(), wipeSsh()]);
        await refresh();
      }}
    />
  );
}

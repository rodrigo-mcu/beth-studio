import { router, useLocalSearchParams } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Alert, Keyboard, useColorScheme, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { firstSide, loadSide, saveSide, type Side } from "@/chat/side";
import { chatStore, type ChatStore } from "@/chat/store";
import { wipeIa } from "@/ia/local";
import { prefs } from "@/phone/prefs";
import { startFragment } from "@/phone/rows";
import { wipeSsh } from "@/ssh/pcServers";
import { clearCredentials, loadHost } from "@/storage/secrets";
import { NativeChat } from "@/ui/chat/NativeChat";
import { paletteFor } from "@/ui/phoneColors";
import { Shell } from "@/ui/Shell";
import { SideSwitch, SWITCH_HEIGHT } from "@/ui/SideSwitch";
import { C } from "@/ui/theme";

// Tela de um terminal aberta pela lista nativa (fase 1): a página do celular
// em WebView, já no terminal (/terminal/12 -> #pane=12). /terminal/novo abre
// "Abrir agente", /terminal/grade, a grade e /terminal/painel, o Painel. O Voltar da página, o gesto de
// voltar do iPhone e o Voltar do Android voltam para a lista nativa, que
// ficou montada por baixo (com a fila de voz andando).
//
// Num terminal (/terminal/12), o topo tem o seletor Chat | Terminal: Chat é a conversa em tela nativa,
// Terminal é a página. Abre na última escolha daquele terminal; sem escolha, o padrão do menu da lista
// ("Abrir agentes no chat"). ?pagina=1 pede o Terminal, e um terminal sem conversa passa para ele sozinho.
// O outro lado só é montado no primeiro uso; escondido, não lê nada do PC.

function one(v: string | string[] | undefined): string {
  return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}

function back() {
  if (router.canGoBack()) router.back();
  else router.replace("/");
}

export default function Terminal() {
  const params = useLocalSearchParams<{ id?: string; pagina?: string }>();
  const id = one(params.id);
  const start = startFragment(id);
  const [host, setHost] = useState<string | null>(null);
  // null até ler a última escolha; chat/term: os lados já abertos nesta tela
  const [view, setView] = useState<{ side: Side; chat: boolean; term: boolean } | null>(null);
  // a página sabe dormir escondida: pode ficar montada (a do Studio antigo é desmontada)
  const [pageSleeps, setPageSleeps] = useState(false);
  const [store, setStore] = useState<ChatStore | null>(null);
  // pediu o Chat (agora ou da outra vez): não é levado ao Terminal sozinho
  const askedChat = useRef(false);
  const pane = start?.startsWith("pane=") ? Number(id) : null;
  const wantsPage = one(params.pagina) === "1" || !start?.startsWith("pane=");
  const p = useSyncExternalStore(prefs.subscribe, prefs.get);
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  const allowed = connectAllowed(bill.required, bill.testBuild, bill.access);
  const insets = useSafeAreaInsets();
  const scheme = useColorScheme();

  const show = useCallback((s: Side) => {
    Keyboard.dismiss();
    setView((v) => ({ chat: false, term: false, ...v, side: s, [s]: true }));
  }, [setView]);

  useEffect(() => {
    let alive = true;
    void Promise.all([loadHost(), prefs.load()]).then(async ([h]) => {
      if (!alive) return;
      // sem servidor guardado (link de fora, servidor trocado): volta ao começo
      if (!h) return router.replace("/");
      if (pane !== null) {
        const [remembered, s] = await Promise.all([loadSide(h, pane), chatStore(h)]);
        if (!alive) return;
        const first = firstSide({ wantsTerm: wantsPage, remembered, chatDefault: prefs.get().nativeChat });
        askedChat.current = !wantsPage && remembered === "chat";
        setStore(s);
        show(first);
      }
      setHost(h);
    });
    return () => {
      alive = false;
    };
  }, [id, pane, wantsPage, show]);

  // sozinho (sem conversa) ou por um botão da tela: não conta como escolha
  const toTerm = useCallback(() => show("term"), [show]);
  const noChat = useCallback(() => {
    if (!askedChat.current) show("term");
  }, [show]);
  const pick = (s: Side) => {
    if (s === "chat") askedChat.current = true;
    show(s);
    if (host && pane !== null) void saveSide(host, pane, s);
  };
  const changeServer = async () => {
    await clearCredentials();
    await Promise.allSettled([wipeIa(), wipeSsh()]);
    if (router.canDismiss()) router.dismissTo("/");
    else router.replace("/");
  };

  // rota inválida ou sem assinatura (link aberto de fora): a tela inicial decide
  const blocked = !start || (bill.checked && !allowed);
  useEffect(() => {
    if (blocked) router.replace("/");
  }, [blocked]);

  if (!host || !start || blocked) {
    return (
      <View style={{ flex: 1, backgroundColor: C.bgBody, alignItems: "center", justifyContent: "center" }}>
        <ActivityIndicator color={C.accentText} />
      </View>
    );
  }
  const askServer = () =>
    Alert.alert("Trocar servidor ou senha", `Este celular sai de ${host} e volta para a tela de conectar (QR code ou domínio e senha). Os áudios na lista continuam guardados.`, [
      { text: "Cancelar", style: "cancel" },
      { text: "Trocar", style: "destructive", onPress: () => void changeServer() },
    ]);
  const page = (sw?: Parameters<typeof Shell>[0]["sw"]) => (
    <Shell host={host} start={start} theme={p.theme} onTheme={(t) => prefs.setTheme(t)} onList={back} ownsVoice={false} onChangeServer={changeServer} sw={sw} />
  );
  // Abrir agente, grade e Painel: só a página
  if (pane === null || !view) return page();
  const { side } = view;

  const c = paletteFor(p.theme, scheme);
  const termMounted = side === "term" || (view.term && pageSleeps);
  return (
    <View style={{ flex: 1, backgroundColor: c.bg }}>
      <StatusBar style={c.dark ? "light" : "dark"} />
      <SideSwitch side={side} onPick={pick} top={insets.top} c={c} />
      {view.chat && (
        <View style={{ flex: 1, display: side === "chat" ? "flex" : "none" }}>
          <NativeChat key={id} host={host} pane={pane} active={side === "chat"} under={insets.top + SWITCH_HEIGHT} onBack={back} onTerminal={toTerm} onNoChat={noChat} onChangeServer={askServer} />
        </View>
      )}
      {termMounted && (
        <View style={{ flex: 1, display: side === "term" ? "flex" : "none" }}>{page({ pane, active: side === "term", drafts: store?.drafts ?? null, onSleeps: setPageSleeps })}</View>
      )}
    </View>
  );
}

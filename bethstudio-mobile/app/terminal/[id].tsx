import { router, useLocalSearchParams } from "expo-router";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, Alert, View } from "react-native";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { wipeIa } from "@/ia/local";
import { prefs } from "@/phone/prefs";
import { pageHref, startFragment } from "@/phone/rows";
import { wipeSsh } from "@/ssh/pcServers";
import { clearCredentials, loadHost } from "@/storage/secrets";
import { NativeChat } from "@/ui/chat/NativeChat";
import { Shell } from "@/ui/Shell";
import { C } from "@/ui/theme";

// Tela de um terminal aberta pela lista nativa (fase 1): a página do celular
// em WebView, já no terminal (/terminal/12 -> #pane=12). /terminal/novo abre
// "Abrir agente", /terminal/grade, a grade e /terminal/painel, o Painel. O Voltar da página, o gesto de
// voltar do iPhone e o Voltar do Android voltam para a lista nativa, que
// ficou montada por baixo (com a fila de voz andando).
//
// Com "Chat nativo (teste)" ligado no menu da lista (fase 2, desligado por padrão), /terminal/12 é a conversa
// em tela nativa. ?pagina=1 pede a página mesmo assim, e um terminal sem conversa passa para ela sozinho.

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
  // decidido ao abrir, com as preferências já lidas; "page" fica até sair da tela
  const [mode, setMode] = useState<"native" | "page">("page");
  const wantsPage = one(params.pagina) === "1" || !start?.startsWith("pane=");
  const p = useSyncExternalStore(prefs.subscribe, prefs.get);
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  const allowed = connectAllowed(bill.required, bill.testBuild, bill.access);

  useEffect(() => {
    let alive = true;
    void Promise.all([loadHost(), prefs.load()]).then(([h]) => {
      if (!alive) return;
      setMode(prefs.get().nativeChat && !wantsPage ? "native" : "page");
      // sem servidor guardado (link de fora, servidor trocado): volta ao começo
      if (!h) router.replace("/");
      else setHost(h);
    });
    return () => {
      alive = false;
    };
  }, [id, wantsPage]);

  const toPage = useCallback(() => setMode("page"), [setMode]);
  const openPage = useCallback(() => router.push(pageHref(Number(id))), [id]);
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
  if (mode === "native") {
    return (
      <NativeChat
        key={id}
        host={host}
        pane={Number(id)}
        onBack={back}
        onOpenPage={openPage}
        onNoChat={toPage}
        onChangeServer={() =>
          Alert.alert("Trocar servidor ou senha", `Este celular sai de ${host} e volta para a tela de conectar (QR code ou domínio e senha). Os áudios na lista continuam guardados.`, [
            { text: "Cancelar", style: "cancel" },
            { text: "Trocar", style: "destructive", onPress: () => void changeServer() },
          ])
        }
      />
    );
  }
  return (
    <Shell
      host={host}
      start={start}
      theme={p.theme}
      onTheme={(t) => prefs.setTheme(t)}
      onList={back}
      ownsVoice={false}
      onChangeServer={changeServer}
    />
  );
}

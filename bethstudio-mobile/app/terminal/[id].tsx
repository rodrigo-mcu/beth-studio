import { router, useLocalSearchParams } from "expo-router";
import { useEffect, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, View } from "react-native";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { prefs } from "@/phone/prefs";
import { startFragment } from "@/phone/rows";
import { clearCredentials, loadHost } from "@/storage/secrets";
import { Shell } from "@/ui/Shell";
import { C } from "@/ui/theme";

// Tela de um terminal aberta pela lista nativa (fase 1): a página do celular
// em WebView, já no terminal (/terminal/12 -> #pane=12). /terminal/novo abre
// "Abrir agente", /terminal/grade, a grade e /terminal/painel, o Painel. O Voltar da página, o gesto de
// voltar do iPhone e o Voltar do Android voltam para a lista nativa, que
// ficou montada por baixo (com a fila de voz andando).

function one(v: string | string[] | undefined): string {
  return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}

function back() {
  if (router.canGoBack()) router.back();
  else router.replace("/");
}

export default function Terminal() {
  const params = useLocalSearchParams<{ id?: string }>();
  const start = startFragment(one(params.id));
  const [host, setHost] = useState<string | null>(null);
  const p = useSyncExternalStore(prefs.subscribe, prefs.get);
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  const allowed = connectAllowed(bill.required, bill.testBuild, bill.access);

  useEffect(() => {
    let alive = true;
    void Promise.all([loadHost(), prefs.load()]).then(([h]) => {
      if (!alive) return;
      // sem servidor guardado (link de fora, servidor trocado): volta ao começo
      if (!h) router.replace("/");
      else setHost(h);
    });
    return () => {
      alive = false;
    };
  }, []);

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
  return (
    <Shell
      host={host}
      start={start}
      theme={p.theme}
      onTheme={(t) => prefs.setTheme(t)}
      onList={back}
      ownsVoice={false}
      onChangeServer={async () => {
        await clearCredentials();
        if (router.canDismiss()) router.dismissTo("/");
        else router.replace("/");
      }}
    />
  );
}

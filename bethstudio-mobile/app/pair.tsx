import { router, useLocalSearchParams } from "expo-router";
import { useEffect, useState, useSyncExternalStore } from "react";
import { ScrollView, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { connectAllowed } from "@/billing/access";
import { billing } from "@/billing/store";
import { parsePairLink } from "@/config/pairLink";
import { deviceLang } from "@/i18n/lang";
import { Paywall } from "@/ui/Paywall";
import { Banner, Button } from "@/ui/components";
import { pairAndSave } from "@/ui/pairing";
import { C } from "@/ui/theme";

// bethstudio://pair?domain=...&token=... aberto de fora do app (a câmera do
// iPhone lendo o QR code do Beth Studio). Pergunta antes de conectar: um link
// desses vindo de outro lugar não troca o servidor sem a pessoa ver o endereço.

function one(v: string | string[] | undefined): string {
  return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}

function home() {
  if (router.canDismiss()) router.dismissTo("/");
  else router.replace("/");
}

export default function Pair() {
  const insets = useSafeAreaInsets();
  const params = useLocalSearchParams<{ domain?: string; token?: string }>();
  const link = parsePairLink(`bethstudio://pair?domain=${encodeURIComponent(one(params.domain))}&token=${encodeURIComponent(one(params.token))}`);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // conectar exige a assinatura (iOS): sem ela, a tela de assinatura vem antes
  const bill = useSyncExternalStore(billing.subscribe, billing.getSnapshot);
  useEffect(() => {
    void billing.start();
  }, []);

  const connect = async () => {
    if (!link.ok) return;
    setBusy(true);
    setError(null);
    try {
      await pairAndSave(link);
      home();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Não deu para conectar.");
    } finally {
      setBusy(false);
    }
  };

  if (bill.checked && !connectAllowed(bill.required, bill.testBuild, bill.access)) {
    return <Paywall lang={deviceLang()} onAllowed={() => undefined} onDemo={() => router.push("/demo")} onBack={home} />;
  }

  return (
    <ScrollView style={s.root} contentContainerStyle={[s.body, { paddingTop: insets.top + 32, paddingBottom: insets.bottom + 24 }]}>
      <Text style={s.title}>Conectar ao Beth Studio</Text>
      {link.ok ? (
        <>
          <Text style={s.sub}>Conectar este celular ao servidor</Text>
          <Text style={s.host}>{link.host}</Text>
          <Text style={s.sub}>Só continue se este QR code veio do Beth Studio do seu PC. O app passa a usar este servidor no lugar do que estava configurado.</Text>
        </>
      ) : (
        <View style={{ marginHorizontal: -12 }}>
          <Banner kind="error">{link.error}</Banner>
        </View>
      )}
      {error && (
        <View style={{ marginHorizontal: -12 }}>
          <Banner kind="error">{error}</Banner>
        </View>
      )}
      {link.ok && <Button label={busy ? "Conectando…" : "Conectar"} icon="link-outline" onPress={() => void connect()} disabled={busy} style={{ marginTop: 12 }} />}
      <Button label="Cancelar" icon="close" kind="secondary" onPress={home} disabled={busy} />
    </ScrollView>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  body: { paddingHorizontal: 24, gap: 12 },
  title: { color: C.text1, fontSize: 24, fontWeight: "700" },
  sub: { color: C.text2, fontSize: 15, lineHeight: 21 },
  host: { color: C.accentText, fontSize: 18, fontWeight: "600" },
});

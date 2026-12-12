import Ionicons from "@expo/vector-icons/Ionicons";
import { useEffect, useSyncExternalStore } from "react";
import { ActivityIndicator, Linking, ScrollView, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { canConnect } from "@/billing/access";
import { billing } from "@/billing/store";
import { PAYWALL, PRIVACY_URL, TERMS_URL } from "@/billing/texts";
import type { Lang } from "@/i18n/lang";
import { Banner, Button } from "./components";
import { C } from "./theme";

// Tela de assinatura (Beth Studio Pro, semestral, com teste grátis). Aparece ao
// tentar conectar ao PC sem assinatura. Preço e teste grátis vêm da loja; a
// demonstração continua a um toque, sempre grátis.

function fmtDate(ms: number, lang: Lang): string {
  try {
    return new Date(ms).toLocaleDateString(lang === "pt" ? "pt-BR" : "en-US", { day: "numeric", month: "long", year: "numeric" });
  } catch {
    return new Date(ms).toISOString().slice(0, 10);
  }
}

interface Props {
  lang: Lang;
  /** assinatura ativa (ou teste grátis): segue para conectar */
  onAllowed: () => void;
  onDemo: () => void;
  /** volta à tela anterior (sem isso, o botão não aparece) */
  onBack?: () => void;
}

export function Paywall({ lang, onAllowed, onDemo, onBack }: Props) {
  const t = PAYWALL[lang];
  const insets = useSafeAreaInsets();
  const snap = useSyncExternalStore(billing.subscribe, billing.getSnapshot);

  useEffect(() => {
    void billing.start();
    return () => billing.clearMessage();
  }, []);

  const allowed = canConnect(snap.access);
  useEffect(() => {
    if (allowed) onAllowed();
  }, [allowed, onAllowed]);

  const p = snap.product;
  const trial = p?.trialDays && p.trialEligible ? p.trialDays : null;
  const busy = snap.busy != null;

  let message: { kind: "error" | "info"; text: string } | null = null;
  if (snap.error) message = { kind: "error", text: snap.error };
  else if (snap.restored === "nothing") message = { kind: "info", text: t.nothing };
  else if (snap.restored === "expired") message = { kind: "info", text: t.expired };
  else if (snap.restored === "restored") message = { kind: "info", text: t.restored };
  else if (snap.access.state === "expired") message = { kind: "info", text: t.expired };
  else if (snap.checked && !p) message = { kind: "error", text: t.unavailable };

  return (
    <ScrollView style={s.root} contentContainerStyle={[s.body, { paddingTop: insets.top + 24, paddingBottom: insets.bottom + 24 }]}>
      {onBack && <Button label={t.back} icon="chevron-back" kind="secondary" onPress={onBack} style={s.back} />}
      <Text style={s.title}>{t.title}</Text>
      <Text style={s.sub}>{t.subtitle}</Text>
      <View style={s.list}>
        {t.bullets.map((b) => (
          <View key={b} style={s.row}>
            <Ionicons name="checkmark-circle" size={20} color={C.ok} />
            <Text style={s.item}>{b}</Text>
          </View>
        ))}
      </View>

      <View style={s.priceBox}>
        {p ? (
          <>
            <Text style={s.price}>{trial ? t.trial(trial, p.displayPrice) : t.price(p.displayPrice)}</Text>
            <Text style={s.fine}>{t.renew}</Text>
          </>
        ) : snap.checked ? null : (
          <View style={s.row}>
            <ActivityIndicator color={C.accentText} />
            <Text style={s.fine}>{t.loading}</Text>
          </View>
        )}
      </View>

      {message && (
        <View style={{ marginHorizontal: -12 }}>
          <Banner kind={message.kind}>{message.text}</Banner>
        </View>
      )}

      <Button
        label={snap.busy === "buy" ? "…" : trial ? t.subscribeTrial(trial) : t.subscribe}
        icon="star"
        onPress={() => void billing.buy()}
        disabled={busy || !p}
        style={{ marginTop: 8 }}
      />
      <Button label={snap.busy === "restore" ? "…" : t.restore} icon="refresh" kind="secondary" onPress={() => void billing.restore()} disabled={busy} />
      <Button label={t.demo} icon="play-circle-outline" kind="secondary" onPress={onDemo} disabled={busy} />

      <Text style={s.fine}>{t.cancel}</Text>
      {snap.access.expiresAt != null && allowed && (
        <Text style={s.fine}>{snap.access.state === "trial" ? t.trialUntil(fmtDate(snap.access.expiresAt, lang)) : t.activeUntil(fmtDate(snap.access.expiresAt, lang))}</Text>
      )}
      <View style={s.links}>
        <Text style={s.link} accessibilityRole="link" onPress={() => void Linking.openURL(TERMS_URL)}>
          {t.terms}
        </Text>
        <Text style={s.link} accessibilityRole="link" onPress={() => void Linking.openURL(PRIVACY_URL[lang])}>
          {t.privacy}
        </Text>
        <Text style={s.link} accessibilityRole="link" onPress={() => void billing.manage()}>
          {t.manage}
        </Text>
      </View>
    </ScrollView>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  body: { paddingHorizontal: 24, gap: 12 },
  back: { alignSelf: "flex-start", minHeight: 40, paddingHorizontal: 12 },
  title: { color: C.text1, fontSize: 28, fontWeight: "700" },
  sub: { color: C.text2, fontSize: 16, lineHeight: 22 },
  list: { gap: 10, marginTop: 8 },
  row: { flexDirection: "row", alignItems: "center", gap: 10 },
  item: { color: C.text1, fontSize: 15, lineHeight: 21, flex: 1 },
  priceBox: { backgroundColor: C.bgCard, borderRadius: 12, borderWidth: 1, borderColor: C.borderStrong, padding: 16, gap: 8, marginTop: 8 },
  price: { color: C.text1, fontSize: 19, fontWeight: "700" },
  fine: { color: C.text2, fontSize: 12.5, lineHeight: 18 },
  links: { flexDirection: "row", flexWrap: "wrap", gap: 16, marginTop: 4 },
  link: { color: C.accentText, fontSize: 14, textDecorationLine: "underline", paddingVertical: 6 },
});

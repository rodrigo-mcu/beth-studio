import { useState } from "react";
import { KeyboardAvoidingView, Platform, ScrollView, StyleSheet, Text, TextInput, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { normalizeDomain } from "@/config/domain";
import { parsePairLink } from "@/config/pairLink";
import { TEST_BUILD } from "@/billing/texts";
import { deviceLang } from "@/i18n/lang";
import { saveCredentials } from "@/storage/secrets";
import { PhoneApi } from "@/voice/api";
import { nativeHttp } from "@/voice/http";
import { Banner, Button } from "./components";
import { pairAndSave } from "./pairing";
import { Scanner } from "./Scanner";
import { C, TOUCH } from "./theme";

// Primeira abertura (e "trocar servidor"): QR code do Beth Studio ou, à mão,
// domínio + senha do celular. Testa a entrada antes de guardar; domínio e
// senha (ou a sessão do QR code) só vão para o cofre do aparelho.

const SETUP = {
  pt: {
    sub: "Conecte este celular ao seu PC uma vez só: escaneie o QR code que o Beth Studio mostra, ou digite o endereço e a senha do celular.",
    demo: "Ver demonstração",
    demoFine: "Sem PC e sem assinatura: veja como o app funciona com terminais de exemplo.",
    connect: "Conectar ao meu PC",
    connecting: "Conectando…",
    scan: "Escanear QR code do Beth Studio",
    scanFine: "No PC: Configurações → Celular (o QR code fica no topo).",
    or: "ou digite",
    address: "Endereço do servidor",
    placeholder: "beth.suaempresa.com.br",
    password: "Senha do celular",
    needPassword: "Digite a senha do celular.",
    entering: "Entrando…",
    enter: "Entrar",
    fine: "O app só fala HTTPS. A senha (ou a sessão do QR code) fica guardada no cofre do aparelho (Keychain/Keystore) e nunca vai para log.",
  },
  en: {
    sub: "Connect this phone to your PC once: scan the QR code that Beth Studio shows, or type the phone address and password.",
    demo: "See demo",
    demoFine: "No PC and no subscription needed: see how the app works with sample terminals.",
    connect: "Connect to my PC",
    connecting: "Connecting…",
    scan: "Scan the Beth Studio QR code",
    scanFine: "On the PC: Configurações (Settings) → Celular (Phone); the QR code is at the top.",
    or: "or type",
    address: "Server address",
    placeholder: "beth.yourcompany.com",
    password: "Phone password",
    needPassword: "Type the phone password.",
    entering: "Signing in…",
    enter: "Sign in",
    fine: "The app only uses HTTPS. The password (or the QR code session) is kept in the device vault (Keychain/Keystore) and never logged.",
  },
} as const;

interface Props {
  onDone: () => void;
  /** T.demo (sempre livre) */
  onDemo: () => void;
  /** pode conectar ao PC (assinatura ativa no iOS; sempre no Android) */
  allowed: boolean;
  /** tentou conectar sem assinatura: mostra a tela de assinatura */
  onNeedSubscription: () => void;
  /** só na versão de teste (TestFlight): aviso discreto e link para a tela de assinatura */
  onSubscription?: () => void;
}

export function Setup({ onDone, onDemo, allowed, onNeedSubscription, onSubscription }: Props) {
  const insets = useSafeAreaInsets();
  const T = SETUP[deviceLang()];
  const TB = TEST_BUILD[deviceLang()];
  const [domain, setDomain] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [scanning, setScanning] = useState(false);

  const scanned = async (data: string) => {
    setScanning(false);
    setError(null);
    const link = parsePairLink(data);
    if (!link.ok) return setError(link.error);
    setBusy(true);
    try {
      await pairAndSave(link);
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Não deu para conectar.");
    } finally {
      setBusy(false);
    }
  };

  const submit = async () => {
    setError(null);
    if (!allowed) return onNeedSubscription();
    const d = normalizeDomain(domain);
    if (!d.ok) return setError(d.error);
    if (!password.trim()) return setError(T.needPassword);
    setBusy(true);
    try {
      await new PhoneApi({ host: d.host, getPassword: async () => password, http: nativeHttp }).checkLogin();
      await saveCredentials({ host: d.host, password });
      onDone();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Não deu para entrar.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <KeyboardAvoidingView style={s.root} behavior={Platform.OS === "ios" ? "padding" : undefined}>
      <ScrollView contentContainerStyle={[s.body, { paddingTop: insets.top + 32, paddingBottom: insets.bottom + 24 }]} keyboardShouldPersistTaps="handled">
        <Text style={s.title}>Beth Studio</Text>
        <Text style={s.sub}>{T.sub}</Text>
        <Button label={T.demo} icon="play-circle-outline" kind="secondary" onPress={onDemo} disabled={busy} />
        <Text style={s.fine}>{T.demoFine}</Text>
        <Text style={s.section}>{T.connect}</Text>
        <Button
          label={busy && !password ? T.connecting : T.scan}
          icon="qr-code-outline"
          kind="secondary"
          onPress={() => {
            setError(null);
            if (!allowed) return onNeedSubscription();
            setScanning(true);
          }}
          disabled={busy}
        />
        <Text style={s.fine}>{T.scanFine}</Text>
        <Text style={s.or}>{T.or}</Text>
        <Text style={s.label}>{T.address}</Text>
        <TextInput
          style={s.input}
          value={domain}
          onChangeText={setDomain}
          placeholder={T.placeholder}
          placeholderTextColor={C.text3}
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="url"
          textContentType="URL"
          accessibilityLabel={T.address}
        />
        <Text style={s.label}>{T.password}</Text>
        <TextInput
          style={s.input}
          value={password}
          onChangeText={setPassword}
          secureTextEntry
          autoCapitalize="none"
          autoCorrect={false}
          textContentType="password"
          placeholderTextColor={C.text3}
          accessibilityLabel={T.password}
          onSubmitEditing={() => void submit()}
        />
        {error && (
          <View style={{ marginHorizontal: -12 }}>
            <Banner kind="error">{error}</Banner>
          </View>
        )}
        <Button label={busy && password ? T.entering : T.enter} icon="log-in-outline" onPress={() => void submit()} disabled={busy} style={{ marginTop: 20 }} />
        <Text style={s.fine}>{T.fine}</Text>
        {onSubscription && (
          <>
            <Text style={s.fine}>{TB.notice}</Text>
            <Text style={s.link} accessibilityRole="link" onPress={onSubscription}>
              {TB.subscription}
            </Text>
          </>
        )}
      </ScrollView>
      <Scanner visible={scanning} onScanned={(d) => void scanned(d)} onClose={() => setScanning(false)} />
    </KeyboardAvoidingView>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  body: { paddingHorizontal: 24, gap: 8 },
  title: { color: C.text1, fontSize: 28, fontWeight: "700" },
  sub: { color: C.text2, fontSize: 15, lineHeight: 21, marginBottom: 12 },
  label: { color: C.text2, fontSize: 13, marginTop: 8 },
  input: {
    minHeight: TOUCH,
    borderWidth: 1,
    borderColor: C.borderStrong,
    borderRadius: 8,
    paddingHorizontal: 12,
    color: C.text1,
    backgroundColor: C.bgCard,
    fontSize: 16,
  },
  fine: { color: C.text3, fontSize: 12, marginTop: 16, lineHeight: 17 },
  section: { color: C.text1, fontSize: 17, fontWeight: "700", marginTop: 24 },
  or: { color: C.text2, fontSize: 13, marginTop: 20, textAlign: "center" },
  link: { color: C.accentText, fontSize: 14, textDecorationLine: "underline", paddingVertical: 6 },
});

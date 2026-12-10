import { useState } from "react";
import { KeyboardAvoidingView, Platform, ScrollView, StyleSheet, Text, TextInput, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { normalizeDomain } from "@/config/domain";
import { parsePairLink } from "@/config/pairLink";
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

export function Setup({ onDone }: { onDone: () => void }) {
  const insets = useSafeAreaInsets();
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
    const d = normalizeDomain(domain);
    if (!d.ok) return setError(d.error);
    if (!password.trim()) return setError("Digite a senha do celular.");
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
        <Text style={s.sub}>Conecte este celular ao seu PC uma vez só: escaneie o QR code que o Beth Studio mostra, ou digite o endereço e a senha do celular.</Text>
        <Button
          label={busy && !password ? "Conectando…" : "Escanear QR code do Beth Studio"}
          icon="qr-code-outline"
          kind="secondary"
          onPress={() => {
            setError(null);
            setScanning(true);
          }}
          disabled={busy}
        />
        <Text style={s.fine}>No PC: Configurações → Celular → Conectar app iOS/Android por QR code.</Text>
        <Text style={s.or}>ou digite</Text>
        <Text style={s.label}>Endereço do servidor</Text>
        <TextInput
          style={s.input}
          value={domain}
          onChangeText={setDomain}
          placeholder="beth.suaempresa.com.br"
          placeholderTextColor={C.text3}
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="url"
          textContentType="URL"
          accessibilityLabel="Endereço do servidor"
        />
        <Text style={s.label}>Senha do celular</Text>
        <TextInput
          style={s.input}
          value={password}
          onChangeText={setPassword}
          secureTextEntry
          autoCapitalize="none"
          autoCorrect={false}
          textContentType="password"
          placeholderTextColor={C.text3}
          accessibilityLabel="Senha do celular"
          onSubmitEditing={() => void submit()}
        />
        {error && (
          <View style={{ marginHorizontal: -12 }}>
            <Banner kind="error">{error}</Banner>
          </View>
        )}
        <Button label={busy && password ? "Entrando…" : "Entrar"} icon="log-in-outline" onPress={() => void submit()} disabled={busy} style={{ marginTop: 20 }} />
        <Text style={s.fine}>O app só fala HTTPS. A senha (ou a sessão do QR code) fica guardada no cofre do aparelho (Keychain/Keystore) e nunca vai para log.</Text>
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
  or: { color: C.text2, fontSize: 13, marginTop: 20, textAlign: "center" },
});

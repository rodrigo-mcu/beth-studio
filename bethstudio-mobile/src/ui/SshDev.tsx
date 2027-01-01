import * as Clipboard from "expo-clipboard";
import { useRef, useState } from "react";
import { StyleSheet, Text, TextInput, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";
import { SshTerminal, type SshState, type SshTerminalRef, type bethSsh } from "../../modules/beth-ssh/src";
import { Button } from "@/ui/components";
import { SshPcList } from "@/ui/SshPcList";
import { C } from "@/ui/theme";

// Tela de desenvolvimento do SSH, em português e sem acabamento de propósito.
// A senha é pedida pela view nativa: não existe campo de senha aqui.

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function SshDev({ ssh }: { ssh: NonNullable<typeof bethSsh> }) {
  const term = useRef<SshTerminalRef>(null);
  const [host, setHost] = useState("");
  const [port, setPort] = useState("22");
  const [user, setUser] = useState("");
  const [command, setCommand] = useState("");
  const [status, setStatus] = useState("desconectado");

  const run = (what: () => Promise<void> | undefined) => {
    void Promise.resolve()
      .then(what)
      .catch((e: unknown) => setStatus(message(e)));
  };
  const connect = () =>
    run(() => {
      setStatus("conectando");
      return term.current?.connect(host.trim(), Number(port) || 22, user.trim(), command.trim());
    });
  const copyKey = () =>
    run(async () => {
      await Clipboard.setStringAsync(await ssh.devPublicKey());
      setStatus("chave pública do Secure Enclave copiada");
    });
  const onState = ({ nativeEvent: e }: { nativeEvent: SshState }) =>
    setStatus(e.state === "ready" ? `conectado: ${e.detail}` : `fechado: código ${e.code}, saída ${e.exitStatus} ${e.detail}`);

  const field = { autoCapitalize: "none", autoCorrect: false, placeholderTextColor: C.text3, style: s.field } as const;
  return (
    <SafeAreaView style={s.root}>
      <SshPcList
        onPick={(x) => {
          setHost(x.endereco);
          setPort(String(x.porta));
          setUser(x.usuario);
        }}
      />
      <View style={s.row}>
        <TextInput {...field} placeholder="servidor" value={host} onChangeText={setHost} />
        <TextInput {...field} placeholder="porta" value={port} onChangeText={setPort} keyboardType="number-pad" />
        <TextInput {...field} placeholder="usuário" value={user} onChangeText={setUser} />
        <TextInput {...field} placeholder="comando (vazio = shell)" value={command} onChangeText={setCommand} />
      </View>
      <View style={s.row}>
        <Button label="Conectar" onPress={connect} />
        <Button label="Fechar" onPress={() => run(() => term.current?.disconnect())} />
        <Button label="Copiar chave" onPress={copyKey} />
        <Button label="Apagar chave" onPress={() => run(() => ssh.devDeleteKey())} />
      </View>
      <Text style={s.status} numberOfLines={2}>
        {status}
      </Text>
      {SshTerminal && <SshTerminal ref={term} style={s.term} onState={onState} />}
    </SafeAreaView>
  );
}

const s = StyleSheet.create({
  root: { flex: 1, backgroundColor: C.bgBody },
  row: { flexDirection: "row", flexWrap: "wrap", gap: 6, padding: 6 },
  field: { flexGrow: 1, minWidth: 80, color: C.text1, backgroundColor: C.bgCard, borderRadius: 6, padding: 8 },
  status: { color: C.text2, fontSize: 11, paddingHorizontal: 8 },
  term: { flex: 1 },
});

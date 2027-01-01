import { useEffect, useState, useSyncExternalStore } from "react";
import { Pressable, ScrollView, StyleSheet, Text } from "react-native";
import { ChatApi, SharedSession } from "@/chat/api";
import { nativeSession } from "@/phone/nativeSession";
import { PcServers, STATUS_TEXT } from "@/ssh/pcServers";
import { mergeServers, type ListedServer } from "@/ssh/servers";
import { loadHost } from "@/storage/secrets";
import { C, TOUCH } from "@/ui/theme";
import { nativeHttp } from "@/voice/http";

// Os servidores do PC na tela de desenvolvimento do SSH. Tocar só preenche os campos.

export function SshPcList({ onPick }: { onPick: (s: ListedServer) => void }) {
  const [pc, setPc] = useState<PcServers | null>(null);
  useEffect(() => {
    let alive = true;
    void loadHost().then((host) => {
      if (!alive || !host) return;
      const p = new PcServers(host, new ChatApi({ host, http: nativeHttp, session: new SharedSession(nativeSession(host)) }));
      setPc(p);
      void p.refresh();
    });
    return () => {
      alive = false;
    };
  }, []);
  return pc && <Rows pc={pc} onPick={onPick} />;
}

function Rows({ pc, onPick }: { pc: PcServers; onPick: (s: ListedServer) => void }) {
  const { servers, status } = useSyncExternalStore(pc.subscribe, pc.getSnapshot);
  return (
    <ScrollView style={s.list} keyboardShouldPersistTaps="handled">
      <Text accessibilityRole="button" style={s.note} onPress={() => void pc.refresh()}>
        {STATUS_TEXT[status]} ({servers.length}). Toque para atualizar.
      </Text>
      {mergeServers([], servers).map((x) => (
        <Pressable key={x.id} accessibilityRole="button" disabled={x.nao_suportado} style={[s.row, { borderLeftColor: x.cor ?? C.border }]} onPress={() => onPick(x)}>
          <Text style={s.name} numberOfLines={1}>
            {x.grupo ? `${x.grupo} · ${x.nome}` : x.nome}
          </Text>
          <Text style={s.note} numberOfLines={1}>
            {`${x.usuario ? `${x.usuario}@` : ""}${x.endereco} : ${x.porta}`}
            {x.nao_suportado ? " · ainda não abre pelo app" : ""}
          </Text>
        </Pressable>
      ))}
    </ScrollView>
  );
}

const s = StyleSheet.create({
  list: { maxHeight: 180, flexGrow: 0, paddingHorizontal: 6 },
  row: { minHeight: TOUCH, justifyContent: "center", borderLeftWidth: 4, backgroundColor: C.bgCard, borderRadius: 6, marginBottom: 4, paddingHorizontal: 8 },
  name: { color: C.text1 },
  note: { color: C.text2, fontSize: 12, paddingVertical: 2 },
});

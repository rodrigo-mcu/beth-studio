import { randomUUID } from "expo-crypto";
import { router } from "expo-router";
import { View } from "react-native";
import { IaListScreen } from "@/ui/ia/IaListScreen";
import { C } from "@/ui/theme";
import { useConnectedHost } from "@/ui/useConnectedHost";

// Conversa com IA: a lista. Aberta pela linha "Conversar com IA" da lista de terminais (src/ui/TerminalList.tsx).
export default function IaList() {
  const host = useConnectedHost();
  if (!host) return <View style={{ flex: 1, backgroundColor: C.bgBody }} />;
  return (
    <IaListScreen
      host={host}
      onBack={() => (router.canGoBack() ? router.back() : router.replace("/"))}
      onOpen={(id) => router.push(`/ia/${id}`)}
      onNew={() => router.push(`/ia/${randomUUID()}`)}
    />
  );
}

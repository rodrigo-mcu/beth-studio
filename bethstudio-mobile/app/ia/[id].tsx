import { router, useLocalSearchParams } from "expo-router";
import { useEffect } from "react";
import { View } from "react-native";
import { IaConversationScreen } from "@/ui/ia/IaConversationScreen";
import { C } from "@/ui/theme";
import { useConnectedHost } from "@/ui/useConnectedHost";

// Uma conversa com IA. O id nasce no celular; uma conversa nova só existe no PC depois do primeiro envio.
export default function IaChat() {
  const host = useConnectedHost();
  const raw = useLocalSearchParams<{ id?: string }>().id;
  const id = typeof raw === "string" && /^[A-Za-z0-9_-]{8,64}$/.test(raw) ? raw : null;
  useEffect(() => {
    if (!id) router.replace("/");
  }, [id]);
  if (!host || !id) return <View style={{ flex: 1, backgroundColor: C.bgBody }} />;
  return <IaConversationScreen key={id} host={host} id={id} onBack={() => (router.canGoBack() ? router.back() : router.replace("/ia"))} />;
}

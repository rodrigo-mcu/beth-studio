import { useFocusEffect } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { ActivityIndicator, View } from "react-native";
import { clearCredentials, loadHost, loadPassword, loadSession } from "@/storage/secrets";
import { Setup } from "@/ui/Setup";
import { Shell } from "@/ui/Shell";
import { C } from "@/ui/theme";

// Uma tela só: na primeira vez pede o domínio e a senha (ou o QR code do Beth
// Studio) e depois abre o web app do celular dentro do Shell (WebView +
// microfone nativo).

async function loadState(): Promise<State> {
  const [host, password, session] = await Promise.all([loadHost(), loadPassword(), loadSession()]);
  return host && (password || session) ? { kind: "ready", host } : { kind: "setup" };
}

type State = { kind: "loading" } | { kind: "setup" } | { kind: "ready"; host: string };

export default function Home() {
  const [state, setState] = useState<State>({ kind: "loading" });

  const refresh = useCallback(async () => {
    setState(await loadState());
  }, []);

  useEffect(() => {
    let alive = true;
    void loadState().then((st) => {
      if (alive) setState(st);
    });
    return () => {
      alive = false;
    };
  }, []);

  // Volta de app/pair.tsx (link bethstudio://pair aberto pela câmera): relê o cofre.
  useFocusEffect(
    useCallback(() => {
      void refresh();
    }, [refresh]),
  );

  if (state.kind === "loading") {
    return (
      <View style={{ flex: 1, backgroundColor: C.bgBody, alignItems: "center", justifyContent: "center" }}>
        <ActivityIndicator color={C.accentText} />
      </View>
    );
  }
  if (state.kind === "setup") return <Setup onDone={refresh} />;
  return (
    <Shell
      host={state.host}
      onChangeServer={async () => {
        await clearCredentials();
        await refresh();
      }}
    />
  );
}

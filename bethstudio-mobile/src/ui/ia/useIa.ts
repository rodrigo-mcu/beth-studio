import { useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { useColorScheme } from "react-native";
import { ChatApi, SharedSession } from "@/chat/api";
import { IaApi } from "@/ia/api";
import { IaDirectory } from "@/ia/directory";
import { iaLocal, type IaLocal } from "@/ia/local";
import { nativeSession } from "@/phone/nativeSession";
import { prefs } from "@/phone/prefs";
import { nativeHttp } from "@/voice/http";
import { chatStyles } from "../chat/styles";
import { paletteFor } from "../phoneColors";

export interface Ia {
  api: IaApi;
  local: IaLocal;
  dir: IaDirectory;
}

/** A conexão e o que este celular guarda, para uma tela. null enquanto lê o aparelho. */
export function useIa(host: string): Ia | null {
  const [ia, setIa] = useState<Ia | null>(null);
  useEffect(() => {
    let alive = true;
    void iaLocal(host).then((local) => {
      if (!alive) return;
      const api = new IaApi(new ChatApi({ host, http: nativeHttp, session: new SharedSession(nativeSession(host)) }));
      setIa({ api, local, dir: new IaDirectory(api, local) });
    });
    return () => {
      alive = false;
    };
  }, [host]);
  return ia;
}

/** Cores e estilos do chat nativo, com o tema e o tamanho do texto do app. */
export function useLook() {
  const scheme = useColorScheme();
  const pref = useSyncExternalStore(prefs.subscribe, prefs.get);
  const k = pref.scale / 100;
  // a paleta é refeita a cada desenho: os estilos só mudam com o tema e o tamanho
  const look = JSON.stringify(paletteFor(pref.theme, scheme));
  return useMemo(() => {
    const c = JSON.parse(look) as ReturnType<typeof paletteFor>;
    return { c, k, s: chatStyles(c, k) };
  }, [look, k]);
}

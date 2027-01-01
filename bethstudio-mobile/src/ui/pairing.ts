import Constants from "expo-constants";
import { Platform } from "react-native";
import { wipeIa } from "@/ia/local";
import { wipeSsh } from "@/ssh/pcServers";
import { loadHost, saveCredentials } from "@/storage/secrets";
import { appUserAgent, pairWithToken } from "@/voice/api";
import { nativeHttp } from "@/voice/http";

// Conclui o pareamento por QR code: troca o token de uso único por uma sessão
// de aparelho no PC e guarda domínio + sessão no cofre (no lugar da senha).

export async function pairAndSave(link: { host: string; token: string }): Promise<void> {
  const session = await pairWithToken({
    host: link.host,
    token: link.token,
    http: nativeHttp,
    userAgent: appUserAgent(Platform.OS, Constants.expoConfig?.version ?? "0"),
  });
  // outro servidor: as conversas com IA e os servidores SSH do anterior não ficam neste celular
  const before = await loadHost();
  if (before && before !== link.host) await Promise.allSettled([wipeIa(), wipeSsh()]);
  await saveCredentials({ host: link.host, session });
}

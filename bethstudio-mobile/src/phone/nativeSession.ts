// PhoneSession ligada ao aparelho: cofre, rede e nome do aparelho. Usada pela lista e pelo chat nativos.

import Constants from "expo-constants";
import { Platform } from "react-native";
import { loadPassword, loadPwCookie, loadSession, savePwCookie } from "@/storage/secrets";
import { appUserAgent } from "@/voice/api";
import { nativeHttp } from "@/voice/http";
import { PhoneSession } from "./session";

export function nativeSession(host: string): PhoneSession {
  return new PhoneSession({
    host,
    http: nativeHttp,
    getPassword: loadPassword,
    getSession: loadSession,
    getCached: loadPwCookie,
    setCached: savePwCookie,
    userAgent: appUserAgent(Platform.OS, Constants.expoConfig?.version ?? "0"),
  });
}

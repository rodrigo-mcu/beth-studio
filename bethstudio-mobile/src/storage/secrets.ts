import * as SecureStore from "expo-secure-store";

// Domínio e senha do celular (ou a sessão do pareamento por QR code) ficam SÓ
// no cofre do aparelho (Keychain no iOS, Keystore no Android), presos a este
// aparelho. São lidos depois do primeiro desbloqueio, para o reenvio de áudio
// funcionar com a tela bloqueada. Nada disso vai para log.

const DOMAIN_KEY = "bethstudio_domain";
const PASSWORD_KEY = "bethstudio_password";
// Sessão do aparelho que o PC deu ao escanear o QR code (o mesmo valor do
// cookie bethstudio_phone). Vale até ser revogada em Configurações → Celular.
const SESSION_KEY = "bethstudio_session";
// Cookie do último login com senha feito pela lista nativa (src/phone/session.ts):
// sem ele, cada abertura do app criaria um aparelho novo no PC.
const PW_COOKIE_KEY = "bethstudio_pw_cookie";
const OPTS: SecureStore.SecureStoreOptions = { keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY };

/** Entrada pela senha (tela manual) ou pela sessão do QR code. */
export type Credentials = { host: string; password: string; session?: undefined } | { host: string; session: string; password?: undefined };

export async function loadHost(): Promise<string | null> {
  try {
    return (await SecureStore.getItemAsync(DOMAIN_KEY, OPTS)) || null;
  } catch {
    return null;
  }
}

export async function loadPassword(): Promise<string | null> {
  try {
    return (await SecureStore.getItemAsync(PASSWORD_KEY, OPTS)) || null;
  } catch {
    return null;
  }
}

export async function loadSession(): Promise<string | null> {
  try {
    return (await SecureStore.getItemAsync(SESSION_KEY, OPTS)) || null;
  } catch {
    return null;
  }
}

export async function loadPwCookie(): Promise<string | null> {
  try {
    return (await SecureStore.getItemAsync(PW_COOKIE_KEY, OPTS)) || null;
  } catch {
    return null;
  }
}

export async function savePwCookie(cookie: string | null): Promise<void> {
  if (cookie) await SecureStore.setItemAsync(PW_COOKIE_KEY, cookie, OPTS);
  else await SecureStore.deleteItemAsync(PW_COOKIE_KEY, OPTS).catch(() => undefined);
}

/** Guarda um jeito de entrar e apaga o outro (trocar de servidor não deixa sobra). */
export async function saveCredentials(c: Credentials): Promise<void> {
  await SecureStore.setItemAsync(DOMAIN_KEY, c.host, OPTS);
  await SecureStore.deleteItemAsync(PW_COOKIE_KEY, OPTS).catch(() => undefined);
  if (c.password !== undefined) {
    await SecureStore.setItemAsync(PASSWORD_KEY, c.password, OPTS);
    await SecureStore.deleteItemAsync(SESSION_KEY, OPTS).catch(() => undefined);
  } else {
    await SecureStore.setItemAsync(SESSION_KEY, c.session, OPTS);
    await SecureStore.deleteItemAsync(PASSWORD_KEY, OPTS).catch(() => undefined);
  }
}

export async function clearCredentials(): Promise<void> {
  await SecureStore.deleteItemAsync(DOMAIN_KEY, OPTS).catch(() => undefined);
  await SecureStore.deleteItemAsync(PASSWORD_KEY, OPTS).catch(() => undefined);
  await SecureStore.deleteItemAsync(SESSION_KEY, OPTS).catch(() => undefined);
  await SecureStore.deleteItemAsync(PW_COOKIE_KEY, OPTS).catch(() => undefined);
}

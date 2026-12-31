// Cópia das preferências da página no PC (ui_origin.go).
//
// O localStorage do WebView2 é separado por origem, porta incluída: quando o Studio abre
// numa porta nova, a página começa vazia. A página guarda as chaves dela no Studio
// (/api/ui-prefs, um arquivo por janela) e, numa origem que ainda não recuperou nada, as
// traz de volta antes de abrir. Só preenche o que falta: nunca troca um valor que já está aqui.
//
// Fora da cópia: rascunhos do chat, o rascunho da pasta, o texto ditado, o histórico de falas
// e a caixa de avisos (texto escrito ou recebido, não preferência).

export const PREFS_MARK = "bethstudio.prefsRestored";
export const PREFS_SKIP: ReadonlySet<string> = new Set([
  PREFS_MARK,
  "bethstudio.chatDrafts",
  "bethstudio.scratch.last",
  "bethstudio:chat-insert",
  "bt.speak.history",
  "bethstudio-web.inbox",
]);
export const PREFS_ITEM_MAX = 256 * 1024;
export const PREFS_TOTAL_MAX = 1536 * 1024;
export const PREFS_MAX_ITEMS = 400;

export interface PrefsStorage {
  readonly length: number;
  key(i: number): string | null;
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

/** O perfil (arquivo) desta janela: main, db, editor, sftp, tasks, term. */
export function prefsProfile(mode: string | null): string {
  if (mode === "settings" || mode === "routerstats") return "main"; // estas janelas usam o localStorage do Studio
  return mode && /^[a-z]{1,12}$/.test(mode) ? mode : "main";
}

/** As chaves que vão para a cópia, em ordem, dentro dos limites. */
export function pickPrefs(st: PrefsStorage): Record<string, string> {
  const keys: string[] = [];
  for (let i = 0; i < st.length; i++) {
    const k = st.key(i);
    if (k && !PREFS_SKIP.has(k) && k.length <= 200) keys.push(k);
  }
  keys.sort();
  const out: Record<string, string> = {};
  let total = 0;
  let n = 0;
  for (const k of keys) {
    const v = st.getItem(k);
    if (v == null || v.length > PREFS_ITEM_MAX) continue;
    if (total + v.length > PREFS_TOTAL_MAX || n >= PREFS_MAX_ITEMS) break;
    out[k] = v;
    total += v.length;
    n++;
  }
  return out;
}

/** Grava só o que falta aqui. Devolve quantas chaves voltaram. */
export function fillMissing(st: PrefsStorage, saved: Record<string, unknown>): number {
  let n = 0;
  for (const [k, v] of Object.entries(saved)) {
    if (typeof v !== "string" || PREFS_SKIP.has(k)) continue;
    if (st.getItem(k) !== null) continue;
    try {
      st.setItem(k, v);
      n++;
    } catch {
      /* cheio: o resto fica no padrão */
    }
  }
  return n;
}

interface SyncEnv {
  storage: PrefsStorage;
  fetch: typeof fetch;
  url: string; // .../api/ui-prefs?p=<perfil>
  token: string;
}

function headers(env: SyncEnv, json: boolean): Record<string, string> {
  const h: Record<string, string> = {};
  if (env.token) h["X-BethStudio-Token"] = env.token;
  if (json) h["Content-Type"] = "application/json";
  return h;
}

/**
 * Numa origem que ainda não recuperou: busca a cópia e preenche. true = esta página pode
 * guardar a cópia (já recuperou antes, ou recuperou agora). Falhou (Studio sem a rota,
 * fora do ar): false, e a página não grava, para não trocar a cópia boa por uma vazia.
 */
export async function restorePrefs(env: SyncEnv, timeoutMs = 1500): Promise<boolean> {
  if (env.storage.getItem(PREFS_MARK) !== null) return true;
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), timeoutMs);
  try {
    const r = await env.fetch(env.url, { headers: headers(env, false), credentials: "include", signal: ctl.signal });
    if (!r.ok) return false;
    const data = (await r.json()) as { items?: Record<string, unknown> };
    fillMissing(env.storage, data.items && typeof data.items === "object" ? data.items : {});
    env.storage.setItem(PREFS_MARK, String(Date.now()));
    return true;
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

/** Guarda a cópia quando mudou: a cada 15 s e quando a janela some. */
export function startPrefsSave(env: SyncEnv, everyMs = 15000): () => void {
  let last = "";
  const save = () => {
    let body: string;
    try {
      body = JSON.stringify({ items: pickPrefs(env.storage) });
    } catch {
      return;
    }
    if (body === last) return;
    last = body;
    void env
      .fetch(env.url, { method: "POST", headers: headers(env, true), credentials: "include", body, keepalive: body.length < 60000 })
      .then((r) => {
        if (!r.ok) last = "";
      })
      .catch(() => {
        last = "";
      });
  };
  const onHide = () => {
    if (document.visibilityState === "hidden") save();
  };
  const timer = setInterval(save, everyMs);
  document.addEventListener("visibilitychange", onHide);
  window.addEventListener("pagehide", save);
  setTimeout(save, 2000);
  return () => {
    clearInterval(timer);
    document.removeEventListener("visibilitychange", onHide);
    window.removeEventListener("pagehide", save);
  };
}

/** Antes de abrir a página (main.tsx). Nunca falha nem segura mais que ~1,5 s. */
export async function syncUiPrefs(mode: string | null, remote: boolean): Promise<void> {
  if (remote || typeof window === "undefined") return;
  try {
    const q = new URLSearchParams(window.location.search);
    const api = q.get("api") ?? window.location.host;
    const env: SyncEnv = {
      storage: window.localStorage,
      fetch: window.fetch.bind(window),
      url: `${window.location.protocol}//${api}/api/ui-prefs?p=${prefsProfile(mode)}`,
      token: q.get("t") ?? "",
    };
    if (await restorePrefs(env)) startPrefsSave(env);
  } catch {
    /* sem localStorage: segue sem cópia */
  }
}

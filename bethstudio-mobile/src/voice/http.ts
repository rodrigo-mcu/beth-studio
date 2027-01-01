// Rede de verdade (fetch do RN e envio de arquivo do expo-file-system) atrás
// da interface HttpClient de api.ts. Fina de propósito: a lógica está em api.ts.

import { fetch as expoFetch } from "expo/fetch";
import { Directory, File, Paths, UploadType } from "expo-file-system";
import type { HttpClient, HttpResult } from "./api";

const REQUEST_TIMEOUT_MS = 30_000;
const UPLOAD_TIMEOUT_MS = 120_000;

function lower(h: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const k of Object.keys(h)) out[k.toLowerCase()] = h[k] ?? "";
  return out;
}

function withTimeout<T>(p: Promise<T>, ms: number): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const t = setTimeout(() => reject(new TypeError("Tempo esgotado ao falar com o servidor.")), ms);
    p.then(
      (v) => {
        clearTimeout(t);
        resolve(v);
      },
      (e: unknown) => {
        clearTimeout(t);
        reject(e instanceof Error ? e : new TypeError(String(e)));
      },
    );
  });
}

const AUDIO_DIR = "bethstudio-ouvir";
/** Áudios guardados enquanto o app está aberto: continuar e repetir não gastam de novo. */
export const KEPT_AUDIO = 40;
const kept: File[] = [];
let audioFiles = 0;

function saveAudio(bytes: Uint8Array, type: string): string {
  const dir = new Directory(Paths.cache, AUDIO_DIR);
  // o que sobrou da vez passada
  if (audioFiles === 0 && dir.exists) dir.delete();
  dir.create({ intermediates: true, idempotent: true });
  const file = new File(dir, `${++audioFiles}.${type.includes("wav") ? "wav" : "mp3"}`);
  file.create({ overwrite: true });
  file.write(bytes);
  kept.push(file);
  while (kept.length > KEPT_AUDIO) {
    const old = kept.shift();
    try {
      if (old?.exists) old.delete();
    } catch {
      /* já apagado */
    }
  }
  return file.uri;
}

export const nativeHttp: HttpClient = {
  async request(req): Promise<HttpResult> {
    const ac = new AbortController();
    const timer = setTimeout(() => ac.abort(), req.timeoutMs ?? REQUEST_TIMEOUT_MS);
    const onAbort = () => ac.abort();
    if (req.signal?.aborted) ac.abort();
    req.signal?.addEventListener("abort", onAbort);
    try {
      // credentials "omit": o cookie vai explícito no cabeçalho, para o app não
      // depender do que o iOS/Android guardam por conta própria.
      const r = await fetch(req.url, { method: req.method, headers: req.headers, body: req.body, credentials: "omit", signal: ac.signal });
      const headers: Record<string, string> = {};
      r.headers.forEach((v, k) => {
        headers[k.toLowerCase()] = v;
      });
      return { status: r.status, body: await r.text(), headers };
    } finally {
      clearTimeout(timer);
      req.signal?.removeEventListener("abort", onAbort);
    }
  },

  async download(req) {
    const ac = new AbortController();
    const timer = setTimeout(() => ac.abort(), req.timeoutMs ?? REQUEST_TIMEOUT_MS);
    const onAbort = () => ac.abort();
    if (req.signal?.aborted) ac.abort();
    req.signal?.addEventListener("abort", onAbort);
    try {
      const r = await expoFetch(req.url, { method: "POST", headers: req.headers, body: req.body, credentials: "omit", signal: ac.signal });
      if (!r.ok) return { status: r.status, body: await r.text(), headers: {} };
      return { status: r.status, body: "", headers: {}, uri: saveAudio(new Uint8Array(await r.arrayBuffer()), r.headers.get("content-type") ?? "") };
    } finally {
      clearTimeout(timer);
      req.signal?.removeEventListener("abort", onAbort);
    }
  },

  async uploadFile(req): Promise<HttpResult> {
    const file = new File(req.fileUri);
    const r = await withTimeout(
      file.upload(req.url, {
        httpMethod: "POST",
        uploadType: UploadType.BINARY_CONTENT,
        headers: req.headers,
        mimeType: req.headers["Content-Type"],
      }),
      UPLOAD_TIMEOUT_MS,
    );
    return { status: r.status, body: r.body, headers: lower(r.headers) };
  },
};

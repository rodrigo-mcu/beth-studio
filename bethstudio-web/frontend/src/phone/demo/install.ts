// Liga o servidor de mentira (server.ts) à página: troca o WebSocket e o fetch
// de /api por versões locais. Só roda no build de demonstração
// (phone-demo.html, embutido no app do celular); a página servida pelo PC
// nunca carrega este arquivo.

import type { DemoLang } from "./content.ts";
import { PHONE_CHAT_PANES_KEY } from "../../lib/phoneChat.ts";
import { DemoServer, type Emit } from "./server.ts";

interface DemoWindow {
  __bethDemoLang?: unknown;
  __bethDemoShot?: unknown;
  __bethDemo?: DemoServer;
}

export function demoLang(w: DemoWindow, navLang: string | undefined): DemoLang {
  if (w.__bethDemoLang === "pt" || w.__bethDemoLang === "en") return w.__bethDemoLang;
  return /^pt\b/i.test(navLang ?? "") ? "pt" : "en";
}

/** Caminho da API a partir de qualquer URL (com ou sem /studio na frente). */
export function apiPath(url: string): string | null {
  const path = url.replace(/^[a-z]+:\/\/[^/]+/i, "").split(/[?#]/)[0] ?? "";
  const i = path.indexOf("/api/");
  return i >= 0 ? path.slice(i) : null;
}

export function installDemo(): DemoServer {
  const w = window as unknown as DemoWindow & Window;
  const server = new DemoServer(demoLang(w, navigator.language));
  w.__bethDemo = server;

  class DemoSocket {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSING = 2;
    static readonly CLOSED = 3;
    readonly CONNECTING = 0;
    readonly OPEN = 1;
    readonly CLOSING = 2;
    readonly CLOSED = 3;
    readyState = 0;
    url: string;
    onopen: ((e: Event) => void) | null = null;
    onmessage: ((e: MessageEvent) => void) | null = null;
    onclose: ((e: CloseEvent) => void) | null = null;
    onerror: ((e: Event) => void) | null = null;
    private emit: Emit = (ev) => {
      if (this.readyState !== 1) return;
      const data = JSON.stringify(ev);
      window.setTimeout(() => {
        if (this.readyState === 1) this.onmessage?.(new MessageEvent("message", { data }));
      }, 0);
    };
    constructor(url: string) {
      this.url = url;
      window.setTimeout(() => {
        if (this.readyState !== 0) return;
        this.readyState = 1;
        this.onopen?.(new Event("open"));
        server.open(this.emit);
      }, 30);
    }
    send(data: string) {
      if (this.readyState === 1) server.message(this.emit, String(data));
    }
    close() {
      if (this.readyState >= 2) return;
      this.readyState = 3;
      server.close(this.emit);
      window.setTimeout(() => this.onclose?.(new CloseEvent("close", { code: 1000 })), 0);
    }
    addEventListener() {}
    removeEventListener() {}
  }
  (window as unknown as { WebSocket: unknown }).WebSocket = DemoSocket;

  const realFetch = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const path = apiPath(new URL(url, location.href).href);
    if (!path) return realFetch(input, init);
    let body: unknown;
    if (typeof init?.body === "string") {
      try {
        body = JSON.parse(init.body);
      } catch {
        body = undefined;
      }
    }
    const r = server.api((init?.method ?? "GET").toUpperCase(), path, body);
    await new Promise((res) => window.setTimeout(res, 40));
    return new Response(JSON.stringify(r.body), { status: r.status, headers: { "Content-Type": "application/json" } });
  };

  driveShot(w.__bethDemoShot);
  return server;
}

/**
 * Para as capturas de tela da loja (bethstudio://demo?shot=...): abre sozinho
 * o terminal do Claude na tela pedida. Sem "shot", a demonstração começa na lista.
 */
function driveShot(shot: unknown) {
  if (shot !== "terminal" && shot !== "chat") return;
  try {
    localStorage.setItem(PHONE_CHAT_PANES_KEY, shot === "chat" ? "[1,2,3,4]" : "[]"); // os terminais de content.ts
  } catch {
    /* sem storage */
  }
  let tries = 0;
  const t = window.setInterval(() => {
    const first = document.querySelector<HTMLButtonElement>(".p-item");
    if (first || ++tries > 100) {
      window.clearInterval(t);
      first?.click();
    }
  }, 100);
}

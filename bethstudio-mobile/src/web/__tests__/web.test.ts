import {
  appBootScript,
  deliverTextScript,
  draftScript,
  isAllowedNavigation,
  isLightColor,
  levelScript,
  loginScript,
  nativeBar,
  pageTextScript,
  parseAck,
  parsePageMessage,
  queueScript,
  recStateScript,
  resumeScript,
  safeColor,
  shouldWake,
  sideScript,
  voiceStateScript,
  wakeScript,
} from "../inject";

describe("isAllowedNavigation", () => {
  const host = "beth.exemplo.com";
  it("deixa só https do mesmo domínio dentro do app", () => {
    expect(isAllowedNavigation("https://beth.exemplo.com/", host)).toBe(true);
    expect(isAllowedNavigation("https://beth.exemplo.com/assets/x.js?v=1", host)).toBe(true);
    expect(isAllowedNavigation("about:blank", host)).toBe(true);
  });
  it("recusa outro domínio, http, esquemas estranhos e truque de subdomínio", () => {
    expect(isAllowedNavigation("https://evil.com/", host)).toBe(false);
    expect(isAllowedNavigation("http://beth.exemplo.com/", host)).toBe(false);
    expect(isAllowedNavigation("https://beth.exemplo.com.evil.com/", host)).toBe(false);
    expect(isAllowedNavigation("https://evil.com/?https://beth.exemplo.com/", host)).toBe(false);
    expect(isAllowedNavigation("javascript:alert(1)", host)).toBe(false);
    expect(isAllowedNavigation("file:///etc/passwd", host)).toBe(false);
    expect(isAllowedNavigation("intent://x#Intent;end", host)).toBe(false);
  });
  it("respeita a porta quando o domínio tem porta", () => {
    expect(isAllowedNavigation("https://beth.exemplo.com:8443/x", "beth.exemplo.com:8443")).toBe(true);
    expect(isAllowedNavigation("https://beth.exemplo.com/x", "beth.exemplo.com:8443")).toBe(false);
  });
});

/** Roda o script como o WebView rodaria, num "navegador" falso mínimo. */
function run(script: string, env: Record<string, unknown>) {
  const names = Object.keys(env);
  const fn = new Function(...names, `${script}`);
  return fn(...names.map((n) => env[n]));
}

describe("loginScript", () => {
  it("é JavaScript válido e leva a senha escapada (aspas, barra, quebra de linha, </script>)", () => {
    const pw = 'a"b\\c\n</script> x';
    const script = loginScript(pw);
    expect(() => new Function(script)).not.toThrow();
    const calls: { url: string; init: { method?: string; body?: string } }[] = [];
    const fetchFake = (url: string, init: { method?: string; body?: string }) => {
      calls.push({ url, init });
      return Promise.resolve({ status: url.includes("/me") ? 401 : 200, ok: false });
    };
    run(script, { fetch: fetchFake, location: { reload: () => undefined }, setTimeout });
    return new Promise<void>((resolve) =>
      setTimeout(() => {
        const login = calls.find((c) => c.url === "/api/phone/login");
        expect(login).toBeDefined();
        expect(JSON.parse(login?.init.body ?? "{}")).toEqual({ password: pw });
        resolve();
      }, 20),
    );
  });

  it("não entra de novo se a sessão já vale", async () => {
    const calls: string[] = [];
    run(loginScript("x"), {
      fetch: (url: string) => {
        calls.push(url);
        return Promise.resolve({ status: 200, ok: true });
      },
      location: { reload: () => undefined },
    });
    await new Promise((r) => setTimeout(r, 20));
    expect(calls).toEqual(["/api/phone/me"]);
  });
});

describe("resumeScript (entrou pelo QR code)", () => {
  it("troca a sessão guardada pelo cookie e recarrega; nunca chama o login por senha", async () => {
    const sess = 'S"e\\s</script>';
    const script = resumeScript(sess);
    expect(() => new Function(script)).not.toThrow();
    const calls: { url: string; init: { method?: string; body?: string } }[] = [];
    let reloaded = false;
    run(script, {
      fetch: (url: string, init: { method?: string; body?: string }) => {
        calls.push({ url, init });
        return Promise.resolve({ status: url.includes("/me") ? 401 : 200, ok: !url.includes("/me") });
      },
      location: { reload: () => (reloaded = true) },
    });
    await new Promise((r) => setTimeout(r, 20));
    expect(calls.map((c) => c.url)).toEqual(["/api/phone/me", "/api/phone/resume"]);
    expect(JSON.parse(calls[1]?.init.body ?? "{}")).toEqual({ token: sess });
    expect(reloaded).toBe(true);
  });

  it("sessão já vale: não faz nada", async () => {
    const calls: string[] = [];
    run(resumeScript("x"), {
      fetch: (url: string) => {
        calls.push(url);
        return Promise.resolve({ status: 200, ok: true });
      },
      location: { reload: () => undefined },
    });
    await new Promise((r) => setTimeout(r, 20));
    expect(calls).toEqual(["/api/phone/me"]);
  });
});

describe("deliverTextScript", () => {
  function fakeDom(value: string) {
    const events: string[] = [];
    const ta = {
      value,
      focus: () => events.push("focus"),
      dispatchEvent: (e: { type: string }) => events.push(e.type),
    };
    const posted: string[] = [];
    return {
      ta,
      events,
      posted,
      env: {
        document: { querySelector: (sel: string) => (sel.includes("textarea") ? ta : null) },
        window: { ReactNativeWebView: { postMessage: (m: string) => posted.push(m) } },
        Event: class {
          constructor(public type: string) {}
        },
        Object: Object,
        HTMLTextAreaElement: {
          prototype: {},
        },
      },
    };
  }

  it("é JavaScript válido com texto cheio de caracteres especiais", () => {
    expect(() => new Function(deliverTextScript("t1", 'oi "mundo" \\ \n </script>  '))).not.toThrow();
  });

  it("junta ao que já está no campo, dispara 'input' e confirma com o id", () => {
    const d = fakeDom("já escrito  ");
    const setter = jest.fn(function (this: { value: string }, v: string) {
      this.value = v;
    });
    Object.defineProperty(d.env.HTMLTextAreaElement.prototype, "value", { set: setter, get: () => "" });
    run(deliverTextScript("t1", "texto novo"), d.env);
    expect(d.ta.value).toBe("já escrito texto novo");
    expect(d.events).toContain("input");
    expect(JSON.parse(d.posted[0] ?? "{}")).toEqual({ beth: "ack", id: "t1", ok: true });
  });

  it("sem campo de mensagem na tela, confirma com ok:false (o texto fica no app)", () => {
    const posted: string[] = [];
    run(deliverTextScript("t2", "x"), {
      document: { querySelector: () => null },
      window: { ReactNativeWebView: { postMessage: (m: string) => posted.push(m) } },
      Event: class {},
      Object,
      HTMLTextAreaElement: { prototype: {} },
    });
    expect(JSON.parse(posted[0] ?? "{}")).toEqual({ beth: "ack", id: "t2", ok: false });
  });
});

describe("parseAck", () => {
  it("só aceita a mensagem no formato combinado", () => {
    expect(parseAck('{"beth":"ack","id":"t1","ok":true}')).toEqual({ id: "t1", ok: true });
    expect(parseAck('{"beth":"ack","id":"t1","ok":false}')).toEqual({ id: "t1", ok: false });
    expect(parseAck('{"beth":"outra","id":"t1","ok":true}')).toBeNull();
    expect(parseAck('{"beth":"ack","id":5,"ok":true}')).toBeNull();
    expect(parseAck("lixo")).toBeNull();
    expect(parseAck("")).toBeNull();
  });
});

describe("wakeScript / shouldWake", () => {
  it("avisa o web app que voltou à tela e que a rede voltou", () => {
    const events: string[] = [];
    run(wakeScript(), {
      window: { dispatchEvent: (e: { type: string }) => events.push(`w:${e.type}`) },
      document: { dispatchEvent: (e: { type: string }) => events.push(`d:${e.type}`) },
      Event: class {
        constructor(public type: string) {}
      },
    });
    expect(events).toEqual(["w:online", "d:visibilitychange"]);
  });

  it("acorda ao voltar para o app e quando a rede volta, não nas outras trocas", () => {
    expect(shouldWake({ appState: "background", online: true }, { appState: "active", online: true })).toBe(true);
    expect(shouldWake({ appState: "inactive", online: true }, { appState: "active", online: true })).toBe(true);
    expect(shouldWake({ appState: "active", online: false }, { appState: "active", online: true })).toBe(true);
    expect(shouldWake({ appState: "active", online: true }, { appState: "active", online: true })).toBe(false);
    expect(shouldWake({ appState: "active", online: true }, { appState: "background", online: true })).toBe(false);
    expect(shouldWake({ appState: "active", online: true }, { appState: "active", online: false })).toBe(false);
  });
});

describe("um microfone só (página e app)", () => {
  it("antes da página carregar, avisa que o microfone do app vai embaixo", () => {
    const w: Record<string, unknown> = {};
    run(appBootScript(), { window: w });
    expect(w.__bethAppMic).toBe(true);
  });
  it("passa o estado da gravação para o botão da página", () => {
    const events: string[] = [];
    const w: Record<string, unknown> = { dispatchEvent: (e: { type: string }) => events.push(e.type) };
    class Ev {
      constructor(public type: string) {}
    }
    run(recStateScript(true), { window: w, Event: Ev });
    expect(w.__bethAppRec).toBe(true);
    expect(w.__bethAppMic).toBe(true);
    run(recStateScript(false), { window: w, Event: Ev });
    expect(w.__bethAppRec).toBe(false);
    expect(events).toEqual(["bethapp:rec", "bethapp:rec"]);
  });
  it("entende só os pedidos de microfone da página", () => {
    expect(parsePageMessage(JSON.stringify({ beth: "mic" }))).toEqual({ kind: "mic" });
    expect(parsePageMessage(JSON.stringify({ beth: "mic-ready" }))).toEqual({ kind: "mic-ready" });
    expect(parsePageMessage(JSON.stringify({ beth: "ack", id: "1", ok: true }))).toBeNull();
    expect(parsePageMessage(JSON.stringify({ beth: "outra" }))).toBeNull();
    expect(parsePageMessage("lixo")).toBeNull();
    expect(parseAck(JSON.stringify({ beth: "mic" }))).toBeNull();
  });
});

describe("gravação em tela cheia na página (2026-12-24)", () => {
  class Ev {
    detail: unknown;
    constructor(
      public type: string,
      init?: { detail: unknown },
    ) {
      this.detail = init?.detail;
    }
  }
  it("manda o início e o motivo da falha, e mantém o true/false da página antiga", () => {
    const w: Record<string, unknown> = { dispatchEvent: () => true };
    run(recStateScript(true, { startedAt: 1234, error: null }), { window: w, Event: Ev });
    expect(w.__bethAppRec).toBe(true);
    expect(w.__bethAppRecInfo).toEqual({ startedAt: 1234, error: null });
    run(recStateScript(false, { startedAt: null, error: 'sem "som" </script>' }), { window: w, Event: Ev });
    expect(w.__bethAppRec).toBe(false);
    expect(w.__bethAppRecInfo).toEqual({ startedAt: null, error: 'sem "som" </script>' });
  });
  it("manda o nível do microfone, sempre entre 0 e 1", () => {
    const got: unknown[] = [];
    const w = { dispatchEvent: (e: Ev) => got.push([e.type, e.detail]) };
    for (const v of [0.4567, 7, NaN]) run(levelScript(v), { window: w, CustomEvent: Ev });
    expect(got).toEqual([
      ["bethapp:level", 0.457],
      ["bethapp:level", 1],
      ["bethapp:level", 0],
    ]);
  });
  it("entende cancelar e o aviso da tela cheia", () => {
    expect(parsePageMessage(JSON.stringify({ beth: "mic-cancel" }))).toEqual({ kind: "mic-cancel" });
    expect(parsePageMessage(JSON.stringify({ beth: "rec-ui", on: true }))).toEqual({ kind: "rec-ui", on: true });
    expect(parsePageMessage(JSON.stringify({ beth: "rec-ui", on: "true" }))).toBeNull();
  });
  it("a barra vermelha some só enquanto a página mostra a gravação e está de pé", () => {
    const base = { menu: true, settled: true, failed: false, recording: true };
    expect(nativeBar({ ...base, pageRec: true })).toBe("none");
    expect(nativeBar({ ...base, pageRec: false })).toBe("rec");
    expect(nativeBar({ ...base, pageRec: true, failed: true })).toBe("rec");
  });
});

describe("uma tarja só (menu do app no ⋮ da página)", () => {
  class Ev {
    constructor(public type: string) {}
  }
  it("antes da página: diz que leva o microfone e o menu", () => {
    const w: Record<string, unknown> = {};
    run(appBootScript(), { window: w });
    expect(w.__bethAppMenu).toBe(true);
  });
  it("passa a fila para o selo da página, só com números", () => {
    const events: string[] = [];
    const w: Record<string, unknown> = { dispatchEvent: (e: { type: string }) => events.push(e.type) };
    run(queueScript({ waiting: 3, failed: 1, ready: 2 }), { window: w, Event: Ev });
    expect(w.__bethAppQueue).toEqual({ waiting: 3, failed: 1, ready: 2 });
    expect(w.__bethAppMenu).toBe(true);
    run(queueScript({ waiting: NaN, failed: -2, ready: 1.9 }), { window: w, Event: Ev });
    expect(w.__bethAppQueue).toEqual({ waiting: 0, failed: 0, ready: 1 });
    expect(events).toEqual(["bethapp:queue", "bethapp:queue"]);
  });
  it("entende caps, takes e server; recusa caps sem menu booleano e cor estranha", () => {
    expect(parsePageMessage(JSON.stringify({ beth: "caps", menu: true, bg: "#14203a" }))).toEqual({ kind: "caps", menu: true, bg: "#14203a" });
    expect(parsePageMessage(JSON.stringify({ beth: "caps", menu: false, bg: "url(javascript:x)" }))).toEqual({ kind: "caps", menu: false, bg: null });
    expect(parsePageMessage(JSON.stringify({ beth: "caps", menu: "true" }))).toBeNull();
    expect(parsePageMessage(JSON.stringify({ beth: "takes" }))).toEqual({ kind: "takes" });
    expect(parsePageMessage(JSON.stringify({ beth: "server" }))).toEqual({ kind: "server" });
  });
  it("cor da faixa do relógio", () => {
    expect(safeColor(" #EEF2F9 ")).toBe("#EEF2F9");
    expect(safeColor("rgb(20, 32, 58)")).toBe("rgb(20, 32, 58)");
    expect(safeColor("red")).toBeNull();
    expect(safeColor(12)).toBeNull();
    expect(isLightColor("#eef2f9")).toBe(true);
    expect(isLightColor("#14203a")).toBe(false);
    expect(isLightColor("#fff")).toBe(true);
    expect(isLightColor("rgb(27, 29, 33)")).toBe(false);
  });
  it("barra: some com a página nova, volta gravando, no erro, sem ⋮ e com página antiga", () => {
    const base = { menu: null, settled: false, failed: false, recording: false };
    // carregando: não pisca a barra
    expect(nativeBar(base)).toBe("none");
    // página nova com ⋮
    expect(nativeBar({ ...base, menu: true, settled: true })).toBe("none");
    // gravando: tempo, parar, descartar
    expect(nativeBar({ ...base, menu: true, recording: true })).toBe("rec");
    // tela de entrar / PC desconectado (sem ⋮)
    expect(nativeBar({ ...base, menu: false })).toBe("full");
    // não carregou
    expect(nativeBar({ ...base, menu: true, failed: true })).toBe("full");
    // página antiga: carregou e não disse nada
    expect(nativeBar({ ...base, settled: true })).toBe("full");
  });

  it("lista nativa: o script de antes da página leva o Voltar e o tema; sem opções, fica como antes", () => {
    expect(appBootScript()).toBe("window.__bethAppMic = true;\nwindow.__bethAppMenu = true;\ntrue;");
    const store: Record<string, string> = {};
    const localStorage = {
      setItem: (k: string, v: string) => {
        store[k] = v;
      },
      removeItem: (k: string) => {
        delete store[k];
      },
    };
    const w: Record<string, unknown> = {};
    run(appBootScript({ list: true, theme: "nord" }), { window: w, localStorage });
    expect(w.__bethAppList).toBe(true);
    expect(store["bethphone.theme"]).toBe("nord");
    run(appBootScript({ list: true, theme: "auto" }), { window: w, localStorage });
    expect(store["bethphone.theme"]).toBeUndefined();
    // tema estranho não entra no script
    expect(appBootScript({ list: true, theme: '");alert(1);("' })).not.toContain("alert");
  });

  it("lista nativa: entende {beth:list} e o tema no caps (só id válido)", () => {
    expect(parsePageMessage(JSON.stringify({ beth: "list" }))).toEqual({ kind: "list" });
    expect(parsePageMessage(JSON.stringify({ beth: "caps", menu: true, bg: "#282a36", theme: "dracula" }))).toEqual({ kind: "caps", menu: true, bg: "#282a36", theme: "dracula" });
    expect(parsePageMessage(JSON.stringify({ beth: "caps", menu: true, bg: "#282a36", theme: "<x>" }))).toEqual({ kind: "caps", menu: true, bg: "#282a36" });
  });
});

describe("voz do app na página (2026-12-13)", () => {
  class FakeEvent {
    constructor(
      public type: string,
      public init?: { detail?: unknown },
    ) {}
    get detail() {
      return this.init?.detail;
    }
  }

  it("pageTextScript: a página pega o texto e o app recebe ok:true; ninguém pega, ok:false", () => {
    for (const take of [true, false]) {
      const posted: string[] = [];
      const seen: string[] = [];
      run(pageTextScript("t1", 'oi "mundo" </script>'), {
        window: {
          ReactNativeWebView: { postMessage: (m: string) => posted.push(m) },
          dispatchEvent: (e: FakeEvent) => {
            const d = e.detail as { text: string; taken: boolean };
            seen.push(`${e.type}:${d.text}`);
            if (take) d.taken = true;
          },
        },
        CustomEvent: FakeEvent,
      });
      expect(seen).toEqual(['bethapp:text:oi "mundo" </script>']);
      expect(JSON.parse(posted[0] ?? "{}")).toEqual({ beth: "ack", id: "t1", ok: take });
    }
  });

  it("voiceStateScript: põe o estado (ou null) e avisa a página", () => {
    const w: Record<string, unknown> = { dispatchEvent: (e: FakeEvent) => ((w.last = e.type), true) };
    run(voiceStateScript({ id: "t1", phase: "failed", error: 'x "y" </script>' }), { window: w, Event: FakeEvent, JSON });
    expect(w.__bethAppVoice).toEqual({ id: "t1", phase: "failed", error: 'x "y" </script>' });
    expect(w.last).toBe("bethapp:voice");
    run(voiceStateScript(null), { window: w, Event: FakeEvent, JSON });
    expect(w.__bethAppVoice).toBeNull();
  });

  it("parsePageMessage: voice-ui e os botões só com id válido", () => {
    expect(parsePageMessage('{"beth":"voice-ui"}')).toEqual({ kind: "voice-ui" });
    expect(parsePageMessage('{"beth":"voice-cancel","id":"ab-1"}')).toEqual({ kind: "voice-cancel", id: "ab-1" });
    expect(parsePageMessage('{"beth":"voice-retry","id":"ab-1"}')).toEqual({ kind: "voice-retry", id: "ab-1" });
    expect(parsePageMessage('{"beth":"voice-discard","id":"ab-1"}')).toEqual({ kind: "voice-discard", id: "ab-1" });
    expect(parsePageMessage('{"beth":"voice-discard"}')).toBeNull();
    expect(parsePageMessage('{"beth":"voice-cancel","id":"a b"}')).toBeNull();
    expect(parsePageMessage('{"beth":"voice-send","id":"ab"}')).toBeNull();
  });
});

describe("seletor Chat | Terminal", () => {
  function run(script: string, win: Record<string, unknown>, storage = new Map<string, string>()) {
    const events: string[] = [];
    const w = Object.assign(win, { dispatchEvent: (e: { type: string }) => events.push(e.type) });
    const ls = { getItem: (k: string) => storage.get(k) ?? null, setItem: (k: string, v: string) => void storage.set(k, v), removeItem: (k: string) => void storage.delete(k) };
    new Function("window", "localStorage", "document", "Event", script)(w, ls, { activeElement: null }, class { constructor(readonly type: string) {} });
    return { events, storage };
  }

  it("com o seletor, a página abre na tela do terminal, mesmo que este aparelho a tenha deixado em conversa", () => {
    const w: Record<string, unknown> = {};
    const storage = new Map([["bethphone.chatpanes", "[3,7]"]]);
    run(appBootScript({ list: true, switchPane: 7 }), w, storage);
    expect(w.__bethAppSwitch).toBe(true);
    expect(storage.get("bethphone.chatpanes")).toBe("[3]");
    expect(appBootScript({ list: true })).not.toContain("__bethAppSwitch");
  });

  it("leva o rascunho e avisa quando a página fica escondida", () => {
    const w: Record<string, unknown> = {};
    const text = 'duas\nlinhas "com aspas" </script>';
    expect(run(draftScript(7, text, true), w).events).toEqual(["bethapp:draft"]);
    expect(w.__bethAppDraft).toEqual({ pane: 7, text, voice: true });
    expect(run(sideScript(false), w).events).toEqual(["bethapp:side"]);
    expect(w.__bethAppHidden).toBe(true);
    run(sideScript(true), w);
    expect(w.__bethAppHidden).toBe(false);
  });

  it("entende o que a página manda e recusa lixo", () => {
    expect(parsePageMessage('{"beth":"side-ok"}')).toEqual({ kind: "side-ok" });
    expect(parsePageMessage('{"beth":"draft","pane":7,"text":"oi","voice":false}')).toEqual({ kind: "draft", pane: 7, text: "oi", voice: false });
    expect(parsePageMessage('{"beth":"draft","pane":7,"text":"oi","voice":false,"fromPc":true}')).toMatchObject({ fromPc: true });
    expect(draftScript(7, "oi", false, true)).toContain("fromPc: true");
    expect(parsePageMessage('{"beth":"draft","pane":"7","text":"oi"}')).toBeNull();
    expect(parsePageMessage('{"beth":"draft","pane":7}')).toBeNull();
  });
});

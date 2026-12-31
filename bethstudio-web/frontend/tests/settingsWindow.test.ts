import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { STATS_WINDOW_FAILED, STUDIO_WINDOW_MODES, askTypingFlush, loadSettingsWindow, onSettingsMessage, parseSettingsEvent, relayEvents, saveSettingsWindow, type SettingsChannel, type SettingsMessage } from "../src/lib/settingsWindow.ts";
import { knownUIColors, savedUIColors, LIGHT, NAVY_DARK, VSCODE_DARK, deriveUI } from "../src/lib/uiTheme.ts";
import { prefsProfile } from "../src/lib/uiPrefsSync.ts";

/** Duas pontas ligadas, como o BroadcastChannel: quem manda não recebe. */
function pair(): [SettingsChannel, SettingsChannel, string[]] {
  const log: string[] = [];
  const a = new EventTarget();
  const b = new EventTarget();
  const end = (self: EventTarget, other: EventTarget, name: string) =>
    ({
      postMessage: (data: SettingsMessage) => {
        log.push(`${name}:${data.t}`);
        other.dispatchEvent(Object.assign(new Event("message"), { data }));
      },
      addEventListener: self.addEventListener.bind(self),
      removeEventListener: self.removeEventListener.bind(self),
    }) as unknown as SettingsChannel;
  return [end(a, b, "a"), end(b, a, "b"), log];
}

test("preferência: padrão é a caixa; o maximizado antigo não vale e é apagado", () => {
  const kept = new Map([["bethstudio.settingsMax", "1"]]);
  const st = () => ({
    getItem: (k: string) => kept.get(k) ?? null,
    setItem: (k: string, v: string) => void kept.set(k, v),
    removeItem: (k: string) => void kept.delete(k),
  });
  assert.equal(loadSettingsWindow(st), false);
  saveSettingsWindow(st, true);
  assert.equal(loadSettingsWindow(st), true);
  assert.equal(kept.has("bethstudio.settingsMax"), false);
  saveSettingsWindow(st, false);
  assert.equal(loadSettingsWindow(st), false);
  const broken = (): never => {
    throw new Error("sem armazenamento");
  };
  assert.equal(loadSettingsWindow(broken), false);
  saveSettingsWindow(broken, true);
});

test("avisos do Studio sobre as Configurações", () => {
  assert.deepEqual(parseSettingsEvent("config:ponte-rede"), { kind: "box", section: "ponte-rede" });
  assert.deepEqual(parseSettingsEvent("config-janela:sobre"), { kind: "window", section: "sobre" });
  assert.deepEqual(parseSettingsEvent("config-janela-falhou:wsl"), { kind: "failed", section: "wsl" });
  assert.deepEqual(parseSettingsEvent("config-abrir:claude-studio"), { kind: "open", section: "claude-studio" });
  assert.deepEqual(parseSettingsEvent("config-janela-fechou"), { kind: "closed" });
  for (const w of [STATS_WINDOW_FAILED, "parados", "pausa", "config", "config:", "config-janela:<b>"]) assert.equal(parseSettingsEvent(w), null);
});

test("eventos passam de uma janela à outra, sem eco e só os da lista", () => {
  const [ca, cb, log] = pair();
  const wa = new EventTarget();
  const wb = new EventTarget();
  const offA = relayEvents(ca, wa, ["mudou"]);
  relayEvents(cb, wb, ["mudou"]);
  let got = 0;
  wb.addEventListener("mudou", () => got++);
  wa.dispatchEvent(new Event("mudou"));
  assert.equal(got, 1);
  assert.deepEqual(log, ["a:event"]);
  wa.dispatchEvent(new Event("outro"));
  ca.postMessage({ t: "event", name: "outro" });
  assert.equal(got, 1);
  offA();
  wa.dispatchEvent(new Event("mudou"));
  assert.equal(got, 1);
});

test("resumo da digitação: o Studio responde; sem resposta, erro", async () => {
  const [win, studio] = pair();
  const off = onSettingsMessage(studio, (m) => m.t === "flush" && studio.postMessage({ t: "flushed", text: "12 teclas" }));
  assert.equal(await askTypingFlush(win, 200), "12 teclas");
  off();
  await assert.rejects(askTypingFlush(win, 20), /não respondeu/);
});

test("cores salvas da interface e perfil das preferências", () => {
  const theme = { name: "T", colors: { background: "#101010", foreground: "#eeeeee" } } as unknown as Parameters<typeof deriveUI>[0];
  const byId = new Map([["t", theme]]);
  assert.equal(savedUIColors(null, byId), VSCODE_DARK);
  assert.equal(savedUIColors({ ui_theme: { mode: "light" } }, byId), LIGHT);
  assert.equal(savedUIColors({ ui_theme: { mode: "navy" } }, byId), NAVY_DARK);
  assert.deepEqual(savedUIColors({ ui_theme: { mode: "theme", theme_id: "t" } }, byId), deriveUI(theme));
  assert.deepEqual(savedUIColors({ ui_theme: { mode: "follow" }, default: { theme: "t" } }, byId), deriveUI(theme));
  assert.equal(savedUIColors({ ui_theme: { mode: "follow" } }, byId), VSCODE_DARK);
  assert.equal(savedUIColors({ ui_theme: { mode: "theme", theme_id: "sumiu" } }, byId), VSCODE_DARK);
  for (const mode of STUDIO_WINDOW_MODES) assert.equal(prefsProfile(mode), "main");
});

test("a janela não pisca ao abrir: nada de cor padrão antes de saber o tema salvo", () => {
  const none = null;
  const themes = new Map();
  assert.equal(knownUIColors(null, none), null);
  assert.equal(knownUIColors(null, themes), null);
  // modos fixos não dependem da lista de temas
  assert.equal(knownUIColors({ ui_theme: { mode: "light" } }, none), LIGHT);
  assert.equal(knownUIColors({ ui_theme: { mode: "dark" } }, none), VSCODE_DARK);
  assert.equal(knownUIColors({}, none), VSCODE_DARK);
  // tema escolhido: espera a lista; tema que sumiu dela cai no Escuro, como antes
  for (const mode of ["theme", "follow"]) assert.equal(knownUIColors({ ui_theme: { mode, theme_id: "x" } }, none), null, mode);
  assert.equal(knownUIColors({ ui_theme: { mode: "theme", theme_id: "x" } }, themes), VSCODE_DARK);
});

test("a janela não pisca ao abrir: abertura no fundo do tema e conteúdo só depois dele", () => {
  const html = fs.readFileSync("index.html", "utf8");
  assert.match(html, /\.boot-settings #boot \{ background: transparent;/);
  // no <head> e em arquivo próprio: o CSP (server.go) não roda script inline
  assert.ok(html.indexOf('<script src="/boot-mode.js"></script>') > 0 && html.indexOf("boot-mode.js") < html.indexOf("</head>"));
  assert.match(fs.readFileSync("public/boot-mode.js", "utf8"), /get\("mode"\) === "settings"\) document\.documentElement\.classList\.add\("boot-settings"\)/);
  const app = fs.readFileSync("src/components/SettingsWindowApp.tsx", "utf8");
  assert.match(app, /if \(!shown\) return <div id="boot" \/>/);
  assert.doesNotMatch(app, /savedUIColors/);
});

test("Estatísticas do Router: Ferramentas abre a página própria, não as Configurações", () => {
  const src = (p: string) => fs.readFileSync(p, "utf8").replaceAll("\r\n", "\n");
  const app = src("src/App.tsx");
  assert.match(app, /onRouterStats=\{\s*!readOnly && !isRemote\(\)\s*\? \(\) => \{\s*openRouterStats\(\);/);
  assert.match(app, /action: "stats"/);
  // a página, o título e o aviso são os mesmos nos dois lados
  assert.match(src("../settings_window_windows.go"), /statsPageMode = "routerstats"/);
  assert.match(src("src/main.tsx"), /mode === "routerstats"/);
  assert.ok(src("../settings_window.go").includes(`"${STATS_WINDOW_FAILED}"`));
  assert.match(src("public/boot-mode.js"), /"routerstats"\) document\.documentElement\.classList\.add\("boot-settings", "boot-stats"\)/);
  // a aba continua, com a saída para a janela própria
  assert.match(src("src/components/ClaudeStudioRouter.tsx"), /<ClaudeStudioStats [^\n]* onDetach=\{detachStats\}/);
  assert.doesNotMatch(src("src/components/RouterStatsPage.tsx"), /SettingsDialog/);
});

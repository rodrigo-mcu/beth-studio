import { AGENT_COMMAND, agentFolder } from "../src/lib/agents.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  agentChatPhase,
  applyAgent,
  freshHook,
  cwdFromPickedFolder,
  explorerStart,
  Pending,
  requestIdFromError,
  shellKind,
  spawnCwd,
  titleLooksWorking,
  waitingList,
  type AgentState,
} from "../src/lib/agents.ts";

test("fase do chat: rodando / aguardando / pronto", () => {
  assert.equal(titleLooksWorking("◐ Claude"), true);
  assert.equal(titleLooksWorking("⠋ thinking"), true);
  assert.equal(titleLooksWorking("Image Preview Chat"), false);
  assert.equal(titleLooksWorking("Image Preview - ⏳ Working…"), true);
  assert.equal(titleLooksWorking("Chat - ⌨️ Running shell command"), true);
  assert.equal(agentChatPhase({ title: "◐ x", agentName: "Cursor" }), "running");
  assert.equal(agentChatPhase({ title: "◐ x", agentName: "Cursor", waiting: true }), "waiting");
  assert.equal(agentChatPhase({ title: "Apple Page", agentName: "Cursor" }), "ready");
  assert.equal(agentChatPhase({ title: "Chat - ❓ Waiting for you", agentName: "Cursor" }), "waiting");
  assert.equal(agentChatPhase({ title: "Image Preview", agentName: "Cursor", screen: "…\nctrl+c to stop\n" }), "running");
  assert.equal(agentChatPhase({ title: "Image Preview", agentName: "Cursor", screen: "Add a follow-up" }), "ready");
  assert.equal(
    agentChatPhase({
      title: "Mobicortex Visual Fix",
      agentName: "Cursor",
      screen: "…\n: Calling 38.2k tokens\nAdd a follow-up\n",
    }),
    "running",
  );
  assert.equal(
    agentChatPhase({
      title: "Commit And Push",
      agentName: "Cursor",
      screen: "Thinking…\n",
    }),
    "running",
  );
  assert.equal(agentChatPhase({ title: "◐ x" }), "none");
  const now = Date.now();
  assert.equal(freshHook({ phase: "running", at: now - 1000 }, now), "running");
  assert.equal(freshHook({ phase: "running", at: now - 46 * 60 * 1000 }, now), null);
  assert.equal(agentChatPhase({ title: "quieto", agentName: "Claude", hook: { phase: "running", at: now }, screen: "> " }), "running");
  assert.equal(agentChatPhase({ title: "quieto", agentName: "Claude", waiting: true, hook: { phase: "ready", at: now } }), "waiting");
  assert.equal(agentChatPhase({ title: "◐ x", agentName: "Claude", hook: { phase: "ready", at: now } }), "running");
});

test("agente aguardando: marcar, contar, manter o 'desde', limpar", () => {
  let s: AgentState = {};
  s = applyAgent(s, { ev: "agent", pane_id: 7, waiting: true, reason: "user_var", detail: "claude_status=waiting" }, 100);
  s = applyAgent(s, { ev: "agent", pane_id: 3, waiting: true, reason: "bell" }, 200);
  s = applyAgent(s, { ev: "agent", pane_id: 7, waiting: true, reason: "toast", detail: "Claude precisa de você" }, 300);
  const l = waitingList(s);
  assert.deepEqual(l.map((a) => a.pane), [7, 3]); // o mais antigo primeiro
  assert.equal(l[0].since, 100); // repetir o alerta nao zera o "desde"
  assert.equal(l[0].detail, "Claude precisa de você");
  // so' conta panes que existem no host
  assert.equal(waitingList(s, new Set([3])).length, 1);
  // digitar (reason input) e dispensar limpam
  s = applyAgent(s, { ev: "agent", pane_id: 7, waiting: false, reason: "input" });
  s = applyAgent(s, { ev: "agent", pane_id: 3, waiting: false, reason: "dismissed" });
  assert.equal(waitingList(s).length, 0);
  // limpar o que nao existe devolve o mesmo objeto
  assert.equal(applyAgent(s, { ev: "agent", pane_id: 99, waiting: false, reason: "input" }), s);
});

test("correlacao por request_id (spawned / erro / tempo esgotado)", async () => {
  const p = new Pending<{ pane_id: number }>();
  const a = p.add("r1", 1000);
  const b = p.add("r2", 1000);
  const c = p.add("r3", 30);
  assert.equal(p.resolve("r9", { pane_id: 1 }), false); // id desconhecido: ignora
  assert.equal(p.resolve("r1", { pane_id: 40 }), true);
  const id = requestIdFromError("spawn powershell (request r2): falhou ao criar");
  assert.equal(id, "r2");
  p.reject(id!, new Error("falhou"));
  assert.deepEqual(await a, { pane_id: 40 });
  await assert.rejects(b, /falhou/);
  await assert.rejects(c, /sem resposta/);
  assert.equal(p.size, 0);
  assert.equal(requestIdFromError("outro erro"), null);
});

test("tipo de shell pelo id", () => {
  assert.equal(shellKind("powershell"), "powershell");
  assert.equal(shellKind("pwsh"), "powershell");
  assert.equal(shellKind("cmd"), "cmd");
  assert.equal(shellKind("wsl.ubuntu"), "wsl");
  assert.equal(shellKind("container.exec.web"), "container");
  assert.equal(shellKind("gitbash"), "gitbash");
  assert.equal(shellKind("mobaxterm.local"), "ssh");
  assert.equal(shellKind("app.debug"), "log");
});

test("pasta inicial convertida para o shell", () => {
  const win = "file:///C:/src/repo/web-app/";
  const lin = "file://my-desktop/mnt/data/src/repo/api-server/";
  const home = "file://desktop/home/user/x";
  assert.equal(spawnCwd(win, "powershell"), "C:\\src\\repo\\web-app");
  assert.equal(spawnCwd(win, "wsl.ubuntu"), "/mnt/c/src/repo/web-app");
  assert.equal(spawnCwd(lin, "wsl.default"), "/mnt/data/src/repo/api-server");
  assert.equal(spawnCwd(home, "cmd"), ""); // caminho Linux sem equivalente no Windows
  assert.equal(spawnCwd("file://h/mnt/c/Users/x", "cmd"), "C:\\Users\\x");
  assert.equal(spawnCwd(win, "app.debug"), "");
  assert.equal(spawnCwd("", "cmd"), "");
  // macOS/Linux login/zsh
  assert.equal(spawnCwd("file://mac/Users/brian/src/repo", "login"), "/Users/brian/src/repo");
  assert.equal(spawnCwd("file://mac/Users/brian/src", "zsh"), "/Users/brian/src");
});

test("seletor de pasta: abre no caminho Windows e devolve o formato do shell", () => {
  assert.equal(explorerStart(""), "");
  assert.equal(explorerStart("C:\\src\\repo"), "C:\\src\\repo");
  assert.equal(explorerStart("/mnt/c/src/repo"), "C:\\src\\repo");
  assert.equal(explorerStart("/home/user"), "/home/user");
  assert.equal(explorerStart("/Users/brian/src"), "/Users/brian/src");
  assert.equal(cwdFromPickedFolder("C:\\src\\repo", "powershell"), "C:\\src\\repo");
  assert.equal(cwdFromPickedFolder("C:\\src\\repo", "wsl.ubuntu"), "/mnt/c/src/repo");
  assert.equal(cwdFromPickedFolder("D:\\", "wsl.default"), "/mnt/d");
});

test("troca de pasta do agente passa o caminho separadamente do comando", () => {
  assert.equal(agentFolder("/Volumes/Code Space/main", "file://mac/Users/brian", "login"), "/Volumes/Code Space/main");
  assert.equal(agentFolder("nova pasta", "file://mac/Users/brian", "login"), "/Users/brian/nova pasta");
  assert.equal(agentFolder("nova", "file://host/C:/src", "pwsh"), "C:\\src\\nova");
  assert.equal(agentFolder("D:\\repo", "file://host/home/brian", "wsl.ubuntu"), "/mnt/d/repo");
  assert.equal(agentFolder("/Volumes", "file://mac/Users/brian", "login"), "/Volumes");
  assert.equal(AGENT_COMMAND.cursor, "cursor-agent");
});

import { screenLooksWorking } from "../src/lib/agents.ts";
test("OpenCode ocupado: 'esc interrupt' no rodapé conta como trabalhando", () => {
  assert.equal(screenLooksWorking("texto\n ■⬝⬝ esc interrupt"), true);
  assert.equal(screenLooksWorking("texto\n ■⬝⬝ esc again to interrupt"), true);
  assert.equal(screenLooksWorking("como usar interrupt em C"), false);
});

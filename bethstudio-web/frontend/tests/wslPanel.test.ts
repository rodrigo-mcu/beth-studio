import { test } from "node:test";
import assert from "node:assert/strict";
import {
  actionsFor,
  closingTerms,
  confirmText,
  disksMissing,
  disksText,
  limiterText,
  memText,
  reopenLabel,
  riskText,
  uptimeText,
  type WslDistro,
  type WslPanelView,
} from "../src/lib/wslPanel.ts";

const deb: WslDistro = {
  name: "Debian",
  state: "ligado",
  mem_total: 20 * 2 ** 30,
  mem_avail: 12 * 2 ** 30,
  mounts: [{ path: "/mnt/kingston", fs: "ext4", source: "/dev/sdc1" }],
  zfs: true,
  pools: [{ name: "raiz", health: "ONLINE" }],
  limiter: { installed: true, active: "active", enabled: "enabled", python_mb: 6144, general_mb: 10240 },
  terminals: [{ pane: 2, distro: "Debian" }, { pane: 3, distro: "Debian" }],
  init_command: "init-wsl2 --normal",
  init_enabled: true,
};
const view: WslPanelView = {
  supported: true,
  wsl_terminals: 3,
  distros: [deb, { name: "Ubuntu", state: "desligado", terminals: [{ pane: 5, distro: "Ubuntu" }] }],
};

test("travado não oferece só 'iniciar'; desligado só inicia", () => {
  assert.deepEqual(actionsFor("desligado"), ["start"]);
  assert.ok(actionsFor("travado").includes("restart"));
  assert.ok(!actionsFor("travado").includes("start"));
  assert.deepEqual(actionsFor("iniciando"), []);
});

test("quantos terminais cada ação fecha", () => {
  assert.equal(closingTerms(view, "terminate", "debian").length, 2);
  assert.equal(closingTerms(view, "shutdown", "Debian").length, 3);
  assert.equal(closingTerms(view, "restart", "Debian").length, 3);
  assert.equal(closingTerms(view, "start", "Debian").length, 0);
});

test("textos da confirmação", () => {
  assert.match(confirmText("terminate", "Debian", 2), /2 terminais WSL vão fechar/);
  assert.match(confirmText("start", "Debian", 0, "init-wsl2 --normal"), /UAC/);
  assert.match(confirmText("shutdown", "Debian", 1), /1 terminal WSL vai fechar/);
  assert.match(reopenLabel("restart", 3), /depois de religar/);
  assert.match(reopenLabel("terminate", 1), /o terminal/);
});

test("estado legível", () => {
  assert.equal(memText(deb), "Usada 8,0 de 20,0 GB (12,0 GB livres)");
  assert.equal(disksText(deb), "/mnt/kingston (ext4) · ZFS raiz ONLINE");
  assert.equal(limiterText(deb), "rodando · python até 6 GB, outros até 10 GB");
  assert.equal(uptimeText(3725), "1 h 2 min");
  assert.equal(uptimeText(40), "40 s");
  assert.equal(disksMissing(deb), false);
  assert.equal(disksMissing({ ...deb, mounts: [], pools: [] }), true);
});

test("risco de travar", () => {
  assert.equal(riskText(deb), "");
  const r = { ...deb, risk: { signals: [{ kind: "oom" as const, label: "OOM killer matou processos", count: 2 }] } };
  assert.equal(riskText(r), "OOM killer matou processos ×2");
});

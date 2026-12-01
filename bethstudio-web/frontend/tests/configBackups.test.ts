import { test } from "node:test";
import assert from "node:assert/strict";
import { backupWhen, canRestore, groupBackups, isBackupsView, restoreBody, restoreQuestion, type BackupsView } from "../src/lib/configBackups.ts";

const version = (id: string, file: string) => ({ id, file, at: "2026-12-01T13:00:00Z", size: 10, summary: "x", place: "local" as const });

const view: BackupsView = {
  dir: "C:\\falso\\backups",
  bytes: 20,
  mirror: { path: "" },
  notices: [],
  files: [
    { file: "web-settings.json", label: "Configurações do Studio" },
    { file: "secrets.dat", label: "Senhas e chaves", sensitive: true },
    { file: "pane-specs.json", label: "Lista de terminais" },
  ],
  versions: [version("b", "secrets.dat"), version("a", "web-settings.json"), version("c", "secrets.dat")],
};

test("isBackupsView: Studio antigo não quebra a tela", () => {
  assert.equal(isBackupsView(view), true);
  for (const x of [null, undefined, {}, { files: [] }, "página"]) assert.equal(isBackupsView(x), false);
});

test("groupBackups: ordem do Studio, sem arquivo vazio", () => {
  const g = groupBackups(view);
  assert.deepEqual(
    g.map((x) => [x.file, x.versions.map((y) => y.id).join("")]),
    [
      ["web-settings.json", "a"],
      ["secrets.dat", "bc"],
    ],
  );
});

test("o cofre só vai com a segunda confirmação", () => {
  const [web, sec] = view.files;
  const v = view.versions[0];
  assert.equal(canRestore(sec, false), false);
  assert.equal(canRestore(sec, true), true);
  assert.equal(canRestore(web, false), true);
  assert.deepEqual(restoreBody(sec, v, false), { id: "b", confirm: true, sensitive_ok: false });
  assert.deepEqual(restoreBody(sec, v, true), { id: "b", confirm: true, sensitive_ok: true });
  assert.equal(restoreBody(web, v, true).sensitive_ok, false);
});

test("textos", () => {
  assert.equal(backupWhen("lixo"), "data desconhecida");
  assert.match(backupWhen("2026-12-01T13:00:00Z"), /2026/);
  assert.match(restoreQuestion(view.files[0], view.versions[1]), /^Restaurar “Configurações do Studio”/);
  assert.match(restoreQuestion(view.files[2], view.versions[1]), /^Oferecer os terminais/);
});

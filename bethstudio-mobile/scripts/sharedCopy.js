/* global __dirname */
// Código puro que o app usa igual à página do celular (lista de terminais,
// nomes, temas). A fonte fica em bethstudio-web/frontend/src/shared; o app
// leva uma cópia em src/shared, para o build do iOS (Mac, EAS) não depender do
// frontend. `npm run sync:shared` refaz a cópia; o teste
// src/shared/__tests__/sync.test.ts falha se a cópia ficar diferente da fonte.

const fs = require("node:fs");
const path = require("node:path");

const SOURCE_DIR = path.resolve(__dirname, "../../bethstudio-web/frontend/src/shared");
const TARGET_DIR = path.resolve(__dirname, "../src/shared");

const HEADER =
  "// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/{name}.\n" +
  "// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.\n\n";

/** Cópia para o app: cabeçalho e imports relativos sem a extensão .ts (Metro e o tsc do app). */
function transformShared(source, name) {
  const body = source.replace(/\r\n/g, "\n").replace(/(from\s+["']\.\.?\/[^"']+)\.ts(["'])/g, "$1$2");
  return HEADER.replace("{name}", name) + body;
}

function sharedFiles(dir = SOURCE_DIR) {
  if (!fs.existsSync(dir)) return [];
  return fs
    .readdirSync(dir)
    .filter((f) => f.endsWith(".ts") && !f.endsWith(".test.ts"))
    .sort();
}

module.exports = { SOURCE_DIR, TARGET_DIR, transformShared, sharedFiles };

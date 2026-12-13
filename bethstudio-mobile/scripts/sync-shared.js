// Copia bethstudio-web/frontend/src/shared para src/shared (veja sharedCopy.js).
const fs = require("node:fs");
const path = require("node:path");
const { SOURCE_DIR, TARGET_DIR, transformShared, sharedFiles } = require("./sharedCopy");

const files = sharedFiles();
if (!files.length) {
  console.error(`nada em ${SOURCE_DIR}`);
  process.exit(1);
}
fs.mkdirSync(TARGET_DIR, { recursive: true });
for (const old of fs.readdirSync(TARGET_DIR)) {
  if (old.endsWith(".ts") && !files.includes(old)) fs.rmSync(path.join(TARGET_DIR, old));
}
for (const f of files) {
  const src = fs.readFileSync(path.join(SOURCE_DIR, f), "utf8");
  fs.writeFileSync(path.join(TARGET_DIR, f), transformShared(src, f));
  console.log(`src/shared/${f}`);
}

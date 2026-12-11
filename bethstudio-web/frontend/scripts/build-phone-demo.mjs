// Gera a página de demonstração do app do celular (bethstudio-mobile):
//   corepack pnpm build:phone-demo
// 1. vite build com vite.phone-demo.config.ts (dist/phone-demo);
// 2. junta o JS e o CSS dentro do HTML (o app abre sem rede, sem arquivos soltos);
// 3. grava bethstudio-mobile/src/demo/demoPage.generated.ts e apaga dist/phone-demo.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "..");
const out = path.join(root, "dist", "phone-demo");
const target = path.resolve(root, "..", "..", "bethstudio-mobile", "src", "demo", "demoPage.generated.ts");

const vite = path.join(root, "node_modules", "vite", "bin", "vite.js");
execFileSync(process.execPath, [vite, "build", "--config", "vite.phone-demo.config.ts", "--logLevel", "warn"], { cwd: root, stdio: "inherit" });

let html = fs.readFileSync(path.join(out, "phone-demo.html"), "utf8");
const read = (ref) => fs.readFileSync(path.join(out, ref.replace(/^\.\//, "")), "utf8");

html = html.replace(/<script type="module" crossorigin src="([^"]+)"><\/script>/g, (_m, src) => {
  const js = read(src).replace(/<\/script/gi, "<\\/script");
  return `<script type="module">${js}</script>`;
});
html = html.replace(/<link rel="stylesheet" crossorigin href="([^"]+)">/g, (_m, href) => `<style>${read(href)}</style>`);
// A marca (Mark.tsx) aponta para ./icons/icon-192.png, que no PC vem de phone-public: vai embutida.
const icon = fs.readFileSync(path.join(root, "phone-public", "icons", "icon-192.png")).toString("base64");
html = html.split("./icons/icon-192.png").join(`data:image/png;base64,${icon}`);
if (/src="\.\/assets|href="\.\/assets/.test(html)) throw new Error("sobrou referência a arquivo em assets/: a página não seria autossuficiente");

const body = `// GERADO por bethstudio-web/frontend/scripts/build-phone-demo.mjs. Não edite à mão.
// Página do celular em modo demonstração (servidor de mentira embutido), um arquivo só.
export const DEMO_PAGE_HTML: string = ${JSON.stringify(html)};
`;
fs.mkdirSync(path.dirname(target), { recursive: true });
fs.writeFileSync(target, body);
fs.rmSync(out, { recursive: true, force: true });
console.log(`demo: ${path.relative(process.cwd(), target)} (${Math.round(body.length / 1024)} KB)`);

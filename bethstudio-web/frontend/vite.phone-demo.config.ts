import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import path from "node:path";

// Build de demonstração do celular: a mesma página (src/phone) com o servidor
// de mentira de src/phone/demo. Sai em dist/phone-demo como um arquivo só
// (scripts/build-phone-demo.mjs junta JS e CSS no HTML), para o app do
// celular abrir sem rede. Não entra no Studio nem no domínio do celular.
export default defineConfig({
  base: "./",
  publicDir: false,
  plugins: [react()],
  css: { postcss: { plugins: [] } },
  resolve: {
    alias: {
      "@/phone/pdfLib": path.resolve(__dirname, "./src/phone/demo/pdfLib.ts"),
      "@": path.resolve(__dirname, "./src"),
    },
  },
  build: {
    outDir: "dist/phone-demo",
    emptyOutDir: true,
    target: "es2020",
    sourcemap: false,
    assetsInlineLimit: 100_000_000,
    cssCodeSplit: false,
    modulePreload: false,
    rollupOptions: {
      input: { "phone-demo": path.resolve(__dirname, "phone-demo.html") },
      output: { inlineDynamicImports: true },
    },
  },
});

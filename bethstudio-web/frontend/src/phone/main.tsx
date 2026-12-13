import React from "react";
import ReactDOM from "react-dom/client";
import "./phone.css";
import { PhoneApp } from "./PhoneApp";
import { applyTheme, loadTheme } from "./theme";
import { announceCaps, announceNativeMic, announceNativeVoice, NATIVE_QUEUE_EVENT, NATIVE_REC_EVENT, setCapsTheme } from "@/lib/phoneNative";

// Entrada própria do celular (phone.html). Não importa nada da interface do
// Studio no PC; só as bibliotecas puras de src/lib.

// Área visível real. Com o teclado aberto, o iPhone encolhe e desloca a área
// visível sem mudar o 100dvh; o app acompanha as duas coisas (altura e topo),
// senão a tela "sobe" e o campo fica fora da vista.
function trackViewport() {
  const vv = window.visualViewport;
  if (!vv) return;
  const root = document.documentElement.style;
  const set = () => {
    root.setProperty("--app-h", `${Math.round(vv.height)}px`);
    root.setProperty("--vv-top", `${Math.round(Math.max(0, vv.offsetTop))}px`);
    // Teclado aberto: a área visível ficou bem menor que a janela.
    document.documentElement.toggleAttribute("data-kb", window.innerHeight - vv.height > 120);
  };
  vv.addEventListener("resize", set);
  vv.addEventListener("scroll", set);
  set();
}
trackViewport();
setCapsTheme(loadTheme());
applyTheme(loadTheme());

// Dentro do app nativo: avisa que o microfone dele está aqui embaixo (lib/phoneNative.ts).
announceNativeMic();
// ...e que mostra o estado da voz do app (transcrevendo, falhou...) e recebe o texto na caixa.
announceNativeVoice();
window.addEventListener(NATIVE_REC_EVENT, () => {
  announceNativeMic();
  announceNativeVoice();
});
// Tema trocado (menu ou sistema no Automático): o app repinta a faixa do relógio com a cor nova.
// O tema escolhido vai junto, para a lista nativa do app seguir a mesma escolha.
const recolorTop = () => {
  setCapsTheme(loadTheme());
  announceCaps(null, getComputedStyle(document.documentElement).getPropertyValue("--bg").trim());
};
window.addEventListener("bethphone:theme", recolorTop);
// O app manda a fila depois de cada carga: repete o aviso, caso ele tenha esquecido ao recarregar.
window.addEventListener(NATIVE_QUEUE_EVENT, recolorTop);
window.matchMedia?.("(prefers-color-scheme: light)").addEventListener?.("change", recolorTop);

if ("serviceWorker" in navigator && location.protocol === "https:") {
  window.addEventListener("load", () => {
    void navigator.serviceWorker.register("./sw.js", { scope: "./" }).catch(() => undefined);
  });
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <PhoneApp />
  </React.StrictMode>,
);

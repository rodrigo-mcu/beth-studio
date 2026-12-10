// A página do celular dentro do app nativo (bethstudio-mobile, WebView). Sem React, testado em
// tests/phoneNative.test.ts.
//
// Regra: um microfone só. No navegador comum, o microfone é o da página (Composer). Dentro do
// app, o microfone é o nativo (grava em arquivo, continua com a tela apagada e tem fila de envio
// persistente), mas fica no mesmo lugar de sempre, embaixo, junto ao campo de digitar:
//
//  - app que avisa que leva o microfone para a página (window.__bethAppMic, injetado antes da
//    página carregar): o botão da página vira o do app. Tocar manda {beth:"mic"} ao app, e o app
//    devolve o estado da gravação pelo evento "bethapp:rec". A página avisa {beth:"mic-ready"}
//    para o app tirar o microfone da barra de cima.
//  - app antigo (só tem window.ReactNativeWebView, com o microfone na barra de cima): a página
//    esconde o seu, para não ficarem dois.

export type MicMode = "web" | "native" | "none";

export interface NativeWindow {
  ReactNativeWebView?: { postMessage(msg: string): void };
  __bethAppMic?: unknown;
  __bethAppRec?: unknown;
}

function win(w?: NativeWindow | null): NativeWindow | null {
  if (w !== undefined) return w;
  return typeof window === "undefined" ? null : (window as unknown as NativeWindow);
}

export function micMode(w?: NativeWindow | null): MicMode {
  const x = win(w);
  if (!x?.ReactNativeWebView || typeof x.ReactNativeWebView.postMessage !== "function") return "web";
  return x.__bethAppMic === true ? "native" : "none";
}

function post(msg: object, w?: NativeWindow | null): boolean {
  const x = win(w);
  try {
    x?.ReactNativeWebView?.postMessage(JSON.stringify(msg));
    return !!x?.ReactNativeWebView;
  } catch {
    return false;
  }
}

/** Liga ou para a gravação do app (o app pergunta da privacidade na primeira vez). */
export function toggleNativeMic(w?: NativeWindow | null): boolean {
  return post({ beth: "mic" }, w);
}

/** Avisa o app que a página mostra o microfone dele: o app tira o da barra de cima. */
export function announceNativeMic(w?: NativeWindow | null): void {
  if (micMode(w) === "native") post({ beth: "mic-ready" }, w);
}

/** Gravação do app em andamento (o app põe window.__bethAppRec e dispara "bethapp:rec"). */
export function nativeRecording(w?: NativeWindow | null): boolean {
  return win(w)?.__bethAppRec === true;
}

export const NATIVE_REC_EVENT = "bethapp:rec";

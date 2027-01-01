// Frases de colar, copiar e ouvir, em português ou inglês conforme o aparelho. As de colar seguem as da página
// do celular (phone/clipPaste.ts).

import { deviceLang, type Lang } from "@/i18n/lang";

const pt = {
  paste: "Colar",
  pasteEmpty: "Não há nada copiado. Copie o texto ou a imagem e toque em Colar de novo.",
  pasteDeniedIos: "O iPhone não liberou a leitura. Toque em Colar de novo e permita, ou toque e segure no campo e escolha Colar.",
  pasteDenied: "O app não tem acesso ao que foi copiado. Para colar, toque e segure no campo e escolha Colar.",
  pasteImageFailed: "Não deu para preparar a imagem colada.",
  pastedImage: "Imagem colada",
  removeImage: "Remover imagem",
  uploading: "Subindo imagem…",
  copy: "Copiar",
  copied: "Copiado",
  copyMessage: "Copiar mensagem",
  copyReply: "Copiar resposta",
  copyCode: "Copiar o código",
  listen: "Ouvir",
  listenReply: "Ouvir a resposta",
  stopReading: "Parar de ler",
  pause: "Pausar",
  resume: "Continuar",
  stop: "Parar",
  reading: "Lendo",
  paused: "Pausado",
  preparing: "Preparando a leitura…",
  readingBar: "Leitura da resposta",
  speed: (r: string) => `Velocidade ${r}. Tocar para mudar`,
  nothingToRead: "Não há texto para ler nesta resposta.",
  noVoice: "Este aparelho não tem voz em português instalada.",
  deviceFailed: "O aparelho não falou o texto. Toque em Continuar para tentar de novo.",
  cloudFailed: "O serviço de voz não respondeu. Toque em Continuar para tentar de novo.",
  retryHint: "Toque em Continuar para tentar de novo.",
  oldPc: "O programa do PC ainda não tem esta função: reinicie o Studio.",
  slow: "O serviço de voz demorou demais.",
};

const en: typeof pt = {
  paste: "Paste",
  pasteEmpty: "Nothing is copied. Copy the text or image and tap Paste again.",
  pasteDeniedIos: "iPhone did not allow reading the clipboard. Tap Paste again and allow it, or touch and hold the field and choose Paste.",
  pasteDenied: "The app cannot read what was copied. To paste, touch and hold the field and choose Paste.",
  pasteImageFailed: "Could not prepare the pasted image.",
  pastedImage: "Pasted image",
  removeImage: "Remove image",
  uploading: "Uploading image…",
  copy: "Copy",
  copied: "Copied",
  copyMessage: "Copy message",
  copyReply: "Copy reply",
  copyCode: "Copy code",
  listen: "Listen",
  listenReply: "Listen to the reply",
  stopReading: "Stop reading",
  pause: "Pause",
  resume: "Resume",
  stop: "Stop",
  reading: "Reading",
  paused: "Paused",
  preparing: "Preparing to read…",
  readingBar: "Reading the reply",
  speed: (r: string) => `Speed ${r}. Tap to change`,
  nothingToRead: "There is no text to read in this reply.",
  noVoice: "This device has no Portuguese voice installed.",
  deviceFailed: "The device did not speak the text. Tap Resume to try again.",
  cloudFailed: "The voice service did not answer. Tap Resume to try again.",
  retryHint: "Tap Resume to try again.",
  oldPc: "The program on the PC does not have this feature yet: restart the Studio.",
  slow: "The voice service took too long.",
};

export type ChatTexts = typeof pt;

let lang: Lang | null = null;
export function chatTexts(): ChatTexts {
  lang ??= deviceLang();
  return lang === "en" ? en : pt;
}

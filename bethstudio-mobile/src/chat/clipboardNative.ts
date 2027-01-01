// A área de transferência e o arquivo da imagem colada (src/chat/paste.ts).

import * as Clipboard from "expo-clipboard";
import * as Crypto from "expo-crypto";
import { File, Paths } from "expo-file-system";
import type { ClipPort } from "./paste";

/** JPEG: um print ou foto fica bem menor que em PNG, e o PC aceita os dois. */
export const IMAGE_OPTIONS = { format: "jpeg" as const, jpegQuality: 0.88 };

export const clipboard: ClipPort = {
  hasText: () => Clipboard.hasStringAsync(),
  hasImage: () => Clipboard.hasImageAsync(),
  getText: () => Clipboard.getStringAsync(),
  getImage: () => Clipboard.getImageAsync(IMAGE_OPTIONS),
};

export function saveImage(base64: string, mime: string): string {
  const file = new File(Paths.cache, `colado-${Crypto.randomUUID()}.${mime === "image/png" ? "png" : "jpg"}`);
  file.create({ overwrite: true });
  file.write(base64, { encoding: "base64" });
  return file.uri;
}

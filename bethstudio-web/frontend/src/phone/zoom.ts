import type { FileKind } from "../lib/chatPaths.ts";

// Zoom do visualizador de arquivos: só as contas (tests/phoneZoom.test.ts). Tudo em %.

export interface ZoomRange {
  min: number;
  max: number;
  /** degrau dos botões − e + */
  step: number;
}

export type ZoomKind = "text" | "image" | "pdf";
/** text muda o tamanho da letra; image e pdf ampliam a figura. */
export const ZOOM: Record<ZoomKind, ZoomRange> = {
  text: { min: 80, max: 300, step: 10 },
  image: { min: 100, max: 800, step: 50 },
  pdf: { min: 100, max: 500, step: 50 },
};

export function zoomKind(kind: FileKind | undefined): ZoomKind | null {
  if (kind === "video" || kind === "audio") return null;
  return kind === "image" || kind === "pdf" ? kind : "text";
}

export function clampZoom(z: number, r: ZoomRange): number {
  return Number.isFinite(z) ? Math.min(r.max, Math.max(r.min, z)) : 100;
}

/** Botões: o próximo múltiplo do degrau (137 vira 140 ou 130). */
export function stepZoom(z: number, r: ZoomRange, dir: 1 | -1): number {
  const n = z / r.step;
  return clampZoom((dir > 0 ? Math.floor(n) + 1 : Math.ceil(n) - 1) * r.step, r);
}

/** Pinça: start é o zoom do começo do gesto; d0 e d são as distâncias entre os dedos. */
export function pinchZoom(start: number, d0: number, d: number, r: ZoomRange): number {
  return d0 > 0 ? clampZoom((start * d) / d0, r) : start;
}

export interface Point {
  x: number;
  y: number;
}
export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** Onde o ponto cai dentro da caixa, de 0 a 1. */
export function pointIn(b: Box, p: Point): Point {
  return { x: b.width ? (p.x - b.left) / b.width : 0, y: b.height ? (p.y - b.top) / b.height : 0 };
}

/** Quanto rolar para o lugar `at` da caixa ficar debaixo de `p`. */
export function scrollBy(b: Box, at: Point, p: Point): Point {
  return { x: b.left + at.x * b.width - p.x, y: b.top + at.y * b.height - p.y };
}

/** Tamanho da imagem na tela: em 100% cabe inteira e não passa do tamanho dela. */
export function fitImage(w: number, h: number, boxW: number, boxH: number, z: number): { w: number; h: number } | null {
  if (!(w > 0 && h > 0 && boxW > 0 && boxH > 0)) return null;
  const k = (Math.min(1, boxW / w, boxH / h) * z) / 100;
  return { w: w * k, h: h * k };
}

export const toggleZoom = (z: number) => (z > 100 ? 100 : 250);

export type Tap = Point & { t: number };
export function isDoubleTap(a: Tap | null, b: Tap): boolean {
  return !!a && b.t - a.t < 320 && Math.hypot(b.x - a.x, b.y - a.y) < 32;
}

const KEY = "bethphone.fileText";
type Store = Pick<Storage, "getItem" | "setItem">;

export function loadTextZoom(store?: Store): number {
  try {
    return clampZoom(Number((store ?? localStorage).getItem(KEY)) || 100, ZOOM.text);
  } catch {
    return 100;
  }
}

export function saveTextZoom(z: number, store?: Store): void {
  try {
    (store ?? localStorage).setItem(KEY, String(Math.round(z)));
  } catch {
    /* sem armazenamento */
  }
}

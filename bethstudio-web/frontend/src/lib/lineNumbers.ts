// Números de linha do editor de texto (Notas e arquivos .md/.txt).
// Conta linhas lógicas: com quebra de linha ligada, uma linha longa que
// ocupa várias linhas na tela tem um número só, no topo dela.

/** Linhas lógicas do texto ("a\n" tem duas: "a" e ""). */
export function splitLines(text: string): string[] {
  return text.split("\n");
}

/** Posição (índice no texto) do início de cada linha lógica. */
export function lineStarts(text: string): number[] {
  const starts = [0];
  for (let i = text.indexOf("\n"); i !== -1; i = text.indexOf("\n", i + 1)) starts.push(i + 1);
  return starts;
}

/** Linha (0-based) que contém a posição `pos`, por busca binária em `starts`. */
export function lineAt(starts: readonly number[], pos: number): number {
  let lo = 0;
  let hi = starts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (starts[mid] <= pos) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}

/**
 * Trecho que mudou entre duas versões das linhas: [start, endPrev) em `prev`
 * virou [start, endNext) em `next`. Prefixo e sufixo iguais ficam de fora,
 * para medir de novo só as linhas tocadas (digitar não custa O(n) em DOM).
 */
export function changedRange(prev: readonly string[], next: readonly string[]): { start: number; endPrev: number; endNext: number } {
  let start = 0;
  const min = Math.min(prev.length, next.length);
  while (start < min && prev[start] === next[start]) start++;
  let endPrev = prev.length;
  let endNext = next.length;
  while (endPrev > start && endNext > start && prev[endPrev - 1] === next[endNext - 1]) {
    endPrev--;
    endNext--;
  }
  return { start, endPrev, endNext };
}

/** Topo de cada linha (soma acumulada das alturas). */
export function topsFromHeights(heights: readonly number[]): number[] {
  const tops = new Array<number>(heights.length);
  let y = 0;
  for (let i = 0; i < heights.length; i++) {
    tops[i] = y;
    y += heights[i];
  }
  return tops;
}

/**
 * Linhas visíveis entre `from` e `to` (pixels, já contando a rolagem):
 * [first, last) com `tops` crescente. Busca binária: rolar não custa O(n).
 */
export function visibleRange(tops: readonly number[], from: number, to: number): [number, number] {
  const n = tops.length;
  // última linha com topo <= from
  let lo = 0;
  let hi = n - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (tops[mid] <= from) lo = mid;
    else hi = mid - 1;
  }
  const first = n ? lo : 0;
  // primeira linha com topo >= to
  lo = first;
  hi = n;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (tops[mid] < to) lo = mid + 1;
    else hi = mid;
  }
  return [first, lo];
}

/** Quantos dígitos a calha precisa (mínimo 2, para não pular de largura cedo). */
export function gutterDigits(count: number): number {
  return Math.max(2, String(Math.max(1, count)).length);
}

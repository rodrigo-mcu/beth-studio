// Texto "apagado" numa linha de terminal: é como o Claude Code mostra, na caixa de entrada,
// a sugestão que a pessoa ainda não digitou. Antes vinha esmaecido (SGR 2, visto em 10/12/2026);
// a 2.1.356 manda só uma cor cinza (38:2::95:95:95). O Go tem a mesma regra
// (hibernate_screen.go, hibSGRMuted); os dois leem os mesmos casos de teste.

export interface Muted {
  faint: boolean;
  gray: boolean;
}

/** Cinza de verdade: sem matiz, e longe do preto e do branco (que são texto normal dos temas). */
function isGray(r: number, g: number, b: number): boolean {
  const lo = Math.min(r, g, b);
  const hi = Math.max(r, g, b);
  return hi - lo <= 8 && lo >= 48 && hi <= 207;
}

/** Paleta 256: 8 (cinza escuro) e a rampa 232-255. */
function isGray256(n: number): boolean {
  if (n === 8) return true;
  const v = 8 + 10 * (n - 232);
  return n >= 232 && n <= 255 && isGray(v, v, v);
}

/** Aplica um SGR (os parâmetros entre "ESC [" e "m") ao estado. */
export function sgrMuted(params: string, s: Muted): Muted {
  let { faint, gray } = s;
  const ps = params === "" ? ["0"] : params.split(";");
  for (let k = 0; k < ps.length; k++) {
    const sub = ps[k].split(":");
    const n = Number(sub[0] || "0");
    if (n === 0) faint = gray = false;
    else if (n === 2) faint = true;
    else if (n === 22) faint = false;
    else if (n === 90) gray = true;
    else if (n === 39 || (n >= 30 && n <= 37) || (n >= 91 && n <= 97)) gray = false;
    else if (n === 38 || n === 48 || n === 58) {
      // 38:5:N, 38:2::r:g:b e 38:2:r:g:b num parâmetro só; 38;5;N e 38;2;r;g;b em vários
      let c = sub.slice(1);
      if (!c.length) {
        const len = ps[k + 1] === "5" ? 2 : ps[k + 1] === "2" ? 4 : 0;
        c = ps.slice(k + 1, k + 1 + len);
        k += len;
      }
      if (n !== 38) continue;
      const v = c.map(Number);
      if (v[0] === 5) gray = isGray256(v[1]);
      else if (v[0] === 2 && v.length >= 4) gray = isGray(v[v.length > 4 ? 2 : 1], v[v.length > 4 ? 3 : 2], v[v.length > 4 ? 4 : 3]);
      else gray = false;
    }
  }
  return { faint, gray };
}

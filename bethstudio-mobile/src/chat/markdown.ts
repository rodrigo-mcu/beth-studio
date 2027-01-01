// Markdown básico do agente para componentes nativos: parágrafos, títulos, listas, citação, negrito, itálico,
// riscado, código em linha, bloco de código, links, régua e tabela (como texto alinhado). HTML vira texto.
// Puro; nunca estoura: o que não for reconhecido aparece como foi escrito.

export type Inline =
  | { t: "text" | "code"; text: string }
  | { t: "bold" | "italic" | "strike"; children: Inline[] }
  | { t: "link"; url: string; children: Inline[] };

export type Block =
  | { t: "p"; children: Inline[] }
  | { t: "h"; level: number; children: Inline[] }
  | { t: "code"; lang: string; text: string }
  | { t: "table"; text: string }
  | { t: "item"; depth: number; mark: string; children: Inline[] }
  | { t: "quote"; blocks: Block[] }
  | { t: "hr" };

const FENCE = /^(\s*)(`{3,}|~{3,})\s*([^\s`]*)[^`]*$/;
const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const RULE = /^ {0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const QUOTE = /^ {0,3}> ?(.*)$/;
const TABLE_RULE = /^\s*\|?\s*:?-{1,}:?\s*(?:\|\s*:?-{1,}:?\s*)*\|?\s*$/;
const MAX_DEPTH = 6;

const isHttp = (u: string) => /^https?:\/\/[^\s]+$/i.test(u);

/** Fecha no par certo: "(a(b)c)" inteiro; -1 sem par. */
function closing(s: string, from: number, open: string, close: string): number {
  let depth = 0;
  for (let i = from; i < s.length; i++) {
    const c = s[i];
    if (c === "\\") i++;
    else if (c === open) depth++;
    else if (c === close && --depth === 0) return i;
  }
  return -1;
}

const wordAt = (c: string | undefined) => c !== undefined && /[A-Za-z0-9_\u00c0-\u024f]/.test(c);

export function parseInline(s: string, depth = 0): Inline[] {
  const out: Inline[] = [];
  let plain = "";
  const text = (x: string) => {
    plain += x;
  };
  const push = (n: Inline) => {
    if (plain) out.push({ t: "text", text: plain });
    plain = "";
    out.push(n);
  };
  let i = 0;
  // delimitador sem par não é procurado de novo: texto enorme não fica lento
  const missing = new Set<string>();
  while (i < s.length) {
    const c = s[i]!;
    if (c === "\\" && i + 1 < s.length && /[\\`*_{}[\]()#+\-.!~>|]/.test(s[i + 1]!)) {
      text(s[i + 1]!);
      i += 2;
      continue;
    }
    if (c === "`") {
      let n = i;
      while (s[n] === "`") n++;
      const ticks = s.slice(i, n);
      let end = missing.has(ticks) ? -1 : s.indexOf(ticks, i + ticks.length);
      while (end >= 0 && s[end + ticks.length] === "`") {
        let next = end;
        while (s[next] === "`") next++;
        end = s.indexOf(ticks, next);
      }
      if (end < 0) {
        missing.add(ticks);
        text(ticks);
        i += ticks.length;
      } else {
        const code = s.slice(i + ticks.length, end);
        push({ t: "code", text: /^ .*[^ ].* $/s.test(code) ? code.slice(1, -1) : code });
        i = end + ticks.length;
      }
      continue;
    }
    if (depth < MAX_DEPTH && (c === "*" || c === "_" || c === "~")) {
      const two = s[i + 1] === c;
      const mark = two ? c + c : c;
      const inner = i + mark.length;
      const opens = (two || c !== "~") && s[inner] !== undefined && !/\s/.test(s[inner]!) && !(c === "_" && wordAt(s[i - 1])) && !missing.has(mark);
      if (opens) {
        let end = s.indexOf(mark, inner + 1);
        const fits = (e: number) => !/\s/.test(s[e - 1]!) && !(c === "_" && wordAt(s[e + mark.length])) && (two || (s[e + 1] !== c && s[e - 1] !== c));
        while (end >= 0 && !fits(end)) end = s.indexOf(mark, end + 1);
        // "***x***": o negrito fecha no último par
        if (end >= 0 && two && s[end + 2] === c) end++;
        if (end >= 0) {
          push({ t: c === "~" ? "strike" : two ? "bold" : "italic", children: parseInline(s.slice(inner, end), depth + 1) });
          i = end + mark.length;
          continue;
        }
        missing.add(mark);
      }
      text(mark);
      i += mark.length;
      continue;
    }
    if (c === "[" || (c === "!" && s[i + 1] === "[")) {
      const from = c === "!" ? i + 1 : i;
      const close = missing.has("[") ? -1 : closing(s, from, "[", "]");
      if (close < 0) missing.add("[");
      const end = close >= 0 && s[close + 1] === "(" ? closing(s, close + 1, "(", ")") : -1;
      if (end >= 0) {
        const label = s.slice(from + 1, close);
        const url = s.slice(close + 2, end).trim().replace(/\s+["'(].*$/s, "").replace(/^<|>$/g, "");
        if (c === "!") text(label ? `[imagem: ${label}]` : "[imagem]");
        else if (isHttp(url)) push({ t: "link", url, children: depth < MAX_DEPTH ? parseInline(label, depth + 1) : [{ t: "text", text: label }] });
        // arquivo do PC: o app não abre; fica o nome
        else parseInline(label, depth + 1).forEach((n) => (n.t === "text" ? text(n.text) : push(n)));
        i = end + 1;
        continue;
      }
    }
    if ((c === "h" || c === "H" || c === "<") && !wordAt(s[i - 1])) {
      const m = /^(<?)(https?:\/\/[^\s<>"`]+)(>?)/i.exec(s.slice(i, i + 2048));
      if (m && (!m[1] || m[3])) {
        let url = m[2]!;
        if (!m[1]) {
          url = url.replace(/[.,;:!?'*_~]+$/, "");
          while (url.endsWith(")") && url.split(")").length > url.split("(").length) url = url.slice(0, -1);
        }
        push({ t: "link", url, children: [{ t: "text", text: url }] });
        i += url.length + (m[1] ? 2 : 0);
        continue;
      }
    }
    text(c);
    i++;
  }
  if (plain) out.push({ t: "text", text: plain });
  return out;
}

const indentOf = (s: string) => s.replace(/\t/g, "    ").length;

function cells(line: string): string[] {
  const t = line.trim().replace(/^\|/, "").replace(/(^|[^\\])\|$/, "$1");
  return t.split(/(?<!\\)\|/).map((c) => c.replace(/\\\|/g, "|").trim());
}

/** O texto de um trecho, sem as marcas. */
export function plainInline(nodes: Inline[]): string {
  return nodes.map((n) => ("text" in n ? n.text : plainInline(n.children))).join("");
}

function tableText(rows: string[][]): string {
  const clean = rows.map((r) => r.map((c) => plainInline(parseInline(c))));
  const n = Math.max(...clean.map((r) => r.length));
  const w = Array.from({ length: n }, (_, i) => Math.max(1, ...clean.map((r) => [...(r[i] ?? "")].length)));
  const line = (r: string[]) => w.map((x, i) => (r[i] ?? "") + " ".repeat(x - [...(r[i] ?? "")].length)).join(" │ ").trimEnd();
  const [head, ...body] = clean;
  return [line(head ?? []), w.map((x) => "─".repeat(x)).join("─┼─"), ...body.map(line)].join("\n");
}

export function parseMarkdown(src: string, depth = 0): Block[] {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ t: "p", children: parseInline(para.join("\n")) });
    para = [];
  };
  /** recuos dos itens abertos, do mais raso ao mais fundo */
  let levels: number[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i]!;
    const fence = FENCE.exec(line);
    if (fence) {
      flush();
      const pad = fence[1]!.length;
      const mark = fence[2]!;
      const body: string[] = [];
      i++;
      for (; i < lines.length; i++) {
        const l = lines[i]!;
        const t = l.trim();
        if (t.startsWith(mark) && t.replace(new RegExp(`^\\${mark[0]}+`), "") === "") break;
        body.push(l.slice(Math.min(pad, l.length - l.trimStart().length)));
      }
      i++; // sem fechar (resposta pela metade), vai até o fim
      out.push({ t: "code", lang: fence[3]!, text: body.join("\n") });
      continue;
    }
    if (!line.trim()) {
      flush();
      // linha vazia e depois texto sem recuo: a lista acabou
      const next = lines.slice(i + 1).find((l) => l.trim());
      if (next !== undefined && !ITEM.test(next) && !/^\s/.test(next)) levels = [];
      i++;
      continue;
    }
    const h = HEADING.exec(line);
    if (h) {
      flush();
      levels = [];
      out.push({ t: "h", level: h[1]!.length, children: parseInline(h[2]!) });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      flush();
      levels = [];
      out.push({ t: "hr" });
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      flush();
      const body: string[] = [];
      for (; i < lines.length && QUOTE.test(lines[i]!); i++) body.push(QUOTE.exec(lines[i]!)![1]!);
      out.push({ t: "quote", blocks: depth < MAX_DEPTH ? parseMarkdown(body.join("\n"), depth + 1) : [{ t: "p", children: [{ t: "text", text: body.join("\n") }] }] });
      continue;
    }
    if (line.includes("|") && TABLE_RULE.test(lines[i + 1] ?? "") && (lines[i + 1] ?? "").includes("|")) {
      flush();
      const rows = [cells(line)];
      for (i += 2; i < lines.length && lines[i]!.includes("|") && lines[i]!.trim(); i++) rows.push(cells(lines[i]!));
      out.push({ t: "table", text: tableText(rows) });
      continue;
    }
    const it = ITEM.exec(line);
    // "2026. O ano" no meio de um parágrafo não começa lista
    if (it && !(para.length && /^\d/.test(it[2]!) && !/^1[.)]/.test(it[2]!) && !levels.length)) {
      flush();
      const ind = indentOf(it[1]!);
      levels = levels.filter((l) => l < ind);
      const d = Math.min(levels.length, MAX_DEPTH);
      levels.push(ind);
      let body = it[3]!;
      let mark = /^\d/.test(it[2]!) ? it[2]!.replace(")", ".") : "•";
      const task = /^\[([ xX])\]\s+(.*)$/.exec(body);
      if (task) {
        mark = task[1] === " " ? "☐" : "☑";
        body = task[2]!;
      }
      const more: string[] = [body];
      // linhas seguintes do mesmo item
      for (i++; i < lines.length; i++) {
        const l = lines[i]!;
        if (!l.trim() || ITEM.test(l) || FENCE.test(l) || HEADING.test(l) || QUOTE.test(l) || RULE.test(l)) break;
        more.push(l.trim());
      }
      out.push({ t: "item", depth: d, mark, children: parseInline(more.join("\n")) });
      continue;
    }
    para.push(levels.length ? line.trim() : line.trimEnd());
    i++;
  }
  flush();
  return out;
}

/** Bloco de código longo em pedaços: um texto alto demais não é desenhado no iPhone. */
export function codeChunks(text: string, max = 120): string[] {
  const ls = text.split("\n");
  const out: string[] = [];
  for (let i = 0; i < ls.length; i += max) out.push(ls.slice(i, i + max).join("\n"));
  return out;
}

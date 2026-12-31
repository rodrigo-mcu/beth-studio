// Renderização de Markdown para o painel de preview de arquivo local:
// biblioteca leve (marked, MIT, sem dependências), sem executar script e
// sem carregar recurso remoto. Defesa em profundidade além do CSP do app
// (que já bloqueia script inline e imagem remota): HTML bruto embutido no
// Markdown nunca passa (vira texto escapado), e qualquer <script>/<iframe>/
// atributo on___= que sobrar é removido do HTML final antes de inserir.
//
// Links e imagens:
//   - http(s) (inclusive URL solta, autolink do GFM) vira <a href>: o clique
//     passa pelo caminho único de lib/links.ts (/api/open-link, navegador
//     padrão);
//   - caminho local (relativo à pasta do .md, ou absoluto) de texto/imagem
//     vira <a data-local-href> (o painel abre ali mesmo) ou <img> servida
//     por /api/local-file (mesma validação do Go);
//   - imagem remota NUNCA carrega sozinha (privacidade/rastreamento): vira
//     um marcador com a URL, que abre no navegador ao clicar.
import { Marked, type Tokens } from "marked";
import { isHttpUrl } from "./links.ts";
import { IMAGE_FILE_EXT, localFileKind, localFileURL } from "./localFile.ts";
import { resolveDocLink } from "./filePreview.ts";
import { MEDIA_FILE_EXT, mediaUrlKind, type MediaKind } from "./chatImagePaths.ts";
import { splitPaths, type PathFinder } from "./chatFilePaths.ts";

function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

/** Remove qualquer <script>/<iframe> e atributo "on___=" que ainda sobre, e neutraliza "javascript:"/"data:" em href/src. */
function stripDangerous(html: string): string {
  return html
    .replace(/<script[\s\S]*?<\/script>/gi, "")
    .replace(/<iframe[\s\S]*?<\/iframe>/gi, "")
    .replace(/\son\w+\s*=\s*(".*?"|'.*?'|[^\s>]+)/gi, "")
    .replace(/(href|src)\s*=\s*(["'])\s*(javascript:|data:text\/html)/gi, '$1=$2about:blank');
}

export interface MarkdownOpts {
  /** caminho absoluto do .md (resolve links/imagens relativos à pasta dele) */
  filePath?: string;
  /**
   * Chat do PC: este texto é um caminho de imagem que dá para abrir? Se sim, o texto vira clicável
   * ([data-bc-img], caminho codificado); nada é carregado aqui. Ausente = nenhum caminho vira link.
   */
  imagePath?: (raw: string) => boolean;
  /**
   * Chat do PC: que tipo de arquivo este caminho é (null = não abre)? Depois do caminho sai um lugar vazio
   * ([data-bc-file] ou, para endereço http(s), [data-bc-url]) que o ChatMedia preenche com o botão Abrir.
   */
  media?: (raw: string) => MediaKind | null;
  /**
   * Chat do PC: qualquer outro caminho de arquivo ou pasta vira clicável ([data-bc-go]) e ganha o botão de
   * copiar ([data-bc-cp]), que só aparece com o mouse ou o foco no caminho. O clique é do ChatView.
   */
  files?: PathFinder;
}

// Caminho de imagem solto no texto: sem espaço, a partir do começo da palavra.
const looseRe = (exts: readonly string[]) => new RegExp(String.raw`(?<![\p{L}\p{N}_.:/\\~@%&=?#+-])(?:file:///)?(?:[A-Za-z]:(?=[\\/]))?[^\s"'\x60<>|*?()\[\]{}:]+\.(?:${exts.map((e) => e.slice(1)).join("|")})(?![\p{L}\p{N}_\\/-]|\.[\p{L}\p{N}])`, "giu");
const LOOSE_IMAGE = looseRe(IMAGE_FILE_EXT);
const LOOSE_MEDIA = looseRe(MEDIA_FILE_EXT);
// "C:\Minha pasta\nota 1.pdf" solto no texto: é um palpite, e o botão só aparece se o arquivo existir
const LOOSE_SPACED = new RegExp(String.raw`(?<![\p{L}\p{N}_.:/\\~@%&=?#+-])[A-Za-z]:[\\/][^\n"'\x60<>|*?()\[\]{}:]+?\.(?:${MEDIA_FILE_EXT.map((e) => e.slice(1)).join("|")})(?![\p{L}\p{N}_\\/-]|\.[\p{L}\p{N}])`, "giu");

type Loose = { index: number; raw: string; guess?: boolean };

function looseFile(src: string, re: RegExp, ok: (raw: string) => boolean): Loose | null {
  for (const m of src.matchAll(re)) if (ok(m[0])) return { index: m.index, raw: m[0] };
  return null;
}

/** Com espaço só depois da primeira pasta, sem misturar barras nem passar por cima de outro arquivo ("C:\a\x.go e y.png"). */
function spacedPath(raw: string): boolean {
  return /\s/.test(raw) && !/\.[\p{L}\p{N}]{1,8}[,;.]?\s/u.test(raw) && !/[,;]\s/.test(raw) && !(raw.includes("\\") && raw.includes("/"));
}

/** Destino do link como foi escrito: o marked come a contrabarra antes de pontuação ("C:\a\_b"). */
function linkTarget(raw: string, href: string): string {
  const m = /\]\(\s*(?:<([^>\n]*)>|([^\s]+?))(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)$/.exec(raw);
  const t = m?.[1] ?? m?.[2] ?? href;
  if (t.includes("\\")) return t;
  try {
    return decodeURIComponent(t);
  } catch {
    return t;
  }
}

function makeMarked(opts: MarkdownOpts): Marked {
  const local = (href: string) => (opts.filePath ? resolveDocLink(href, opts.filePath) : null);
  const media = opts.media;
  const files = opts.files;
  const kindOf = media ?? (opts.imagePath && ((raw: string) => (opts.imagePath!(raw) ? ("image" as const) : null)));
  let inLink = false; // dentro de um link, quem manda é o link
  // codificado: sem aspas nem espaço, o nome do arquivo não sai do atributo
  const imageAttrs = (raw: string) => `data-bc-img="${encodeURIComponent(raw)}" role="link" tabindex="0" title="Ver imagem"`;
  const openable = (raw: string): MediaKind | null => {
    if (!kindOf || inLink) return null;
    try {
      encodeURIComponent(raw);
    } catch {
      return null; // metade de um emoji no nome
    }
    return kindOf(raw);
  };
  const goAttrs = (path: string) => `data-bc-go="${encodeURIComponent(path)}" role="link" tabindex="0" title="Abrir ${escapeHtml(path).replace(/=/g, "&#61;")}"`;
  // o ícone é do CSS: sem texto, copiar o bloco de código não leva nada a mais
  const copyButton = (path: string) => `<button type="button" class="bc-pcopy" data-bc-cp="${encodeURIComponent(path)}" tabindex="-1" title="Copiar o caminho" aria-label="Copiar o caminho"></button>`;
  const fileLink = (tag: string, cls: string, path: string, inner: string) => `<${tag} class="${cls ? `${cls} ` : ""}bc-path" ${goAttrs(path)}>${inner}</${tag}>${copyButton(path)}`;
  const wholeFile = (raw: string) => (files && !inLink ? files.whole(raw) : null);
  /** O caminho como estava, clicável se for imagem, e o lugar do botão. */
  const cited = (tag: string, cls: string, raw: string, kind: MediaKind, inner: string, guess = false) => {
    const css = [cls, kind === "image" || files ? "bc-path" : ""].filter(Boolean).join(" ");
    const attrs = `${css ? ` class="${css}"` : ""} ${kind === "image" ? imageAttrs(raw) : files ? goAttrs(raw) : `title="${escapeHtml(raw).replace(/=/g, "&#61;")}"`}`; // "=" codificado: o stripDangerous não mexe no nome
    const slot = media ? `<span class="bc-slot" data-bc-file="${encodeURIComponent(raw)}" data-kind="${kind}"${guess ? " data-guess" : ""}></span>` : "";
    return `<${tag}${attrs}>${inner}</${tag}>${slot}${files ? copyButton(raw) : ""}`;
  };
  const urlSlot = (url: string) => {
    if (!media || inLink || !isHttpUrl(url) || !mediaUrlKind(url)) return "";
    try {
      return `<span class="bc-slot" data-bc-url="${encodeURIComponent(url)}"></span>`;
    } catch {
      return "";
    }
  };
  const loose = (src: string): Loose | null => {
    const ok = (raw: string) => openable(raw) !== null;
    const one = looseFile(src, media ? LOOSE_MEDIA : LOOSE_IMAGE, ok);
    if (!media || one?.index === 0) return one;
    const two = looseFile(src, LOOSE_SPACED, (raw) => spacedPath(raw) && ok(raw));
    return two && (!one || two.index < one.index) ? { ...two, guess: true } : one;
  };
  // o marked pergunta a cada pedaço do parágrafo, sempre com o resto do mesmo texto: vale a resposta anterior
  const ahead = (find: (src: string) => number | undefined) => {
    let last: { src: string; left: number } | null = null; // left: quanto faltava para o fim no achado; 0 = nada adiante
    return (src: string): number | undefined => {
      if (!last || (last.left > 0 && last.left > src.length) || !last.src.endsWith(src)) {
        const hit = find(src);
        last = { src, left: hit === undefined ? 0 : src.length - hit };
      }
      return last.left > 0 ? src.length - last.left : undefined;
    };
  };
  const nextLoose = ahead((src) => loose(src)?.index);
  const nextFile = files && ahead(files.next);
  return new Marked({
    gfm: true,
    extensions: kindOf
      ? [
          {
            name: "bcImg",
            level: "inline",
            start: nextLoose,
            tokenizer(src: string, tokens: Tokens.Generic[]) {
              if (this.lexer.state.inLink) return undefined;
              // meio de palavra: o começo dela ficou no pedaço anterior
              if (/[\p{L}\p{N}_.:/\\~@%&=?#+-]$/u.test(tokens[tokens.length - 1]?.raw ?? "")) return undefined;
              const hit = loose(/^\S*/.exec(src)![0]) ?? (media && /^[A-Za-z]:[\\/]/.test(src) ? loose(/^[^\n]*/.exec(src)![0]) : null);
              return hit?.index === 0 ? { type: "bcImg", raw: hit.raw, guess: hit.guess } : undefined;
            },
            renderer: (token: Tokens.Generic) => cited("span", "", token.raw, openable(token.raw) ?? "image", escapeHtml(token.raw), !!token.guess),
          },
          ...(files && nextFile
            ? [
                {
                  name: "bcFile",
                  level: "inline" as const,
                  start: nextFile,
                  tokenizer(this: { lexer: { state: { inLink: boolean } } }, src: string, tokens: Tokens.Generic[]) {
                    if (this.lexer.state.inLink) return undefined;
                    const hit = files.at(src.slice(0, 2048), tokens[tokens.length - 1]?.raw.slice(-1) ?? "");
                    return hit ? { type: "bcFile", raw: hit.raw, path: hit.path } : undefined;
                  },
                  renderer: (token: Tokens.Generic) => (inLink ? escapeHtml(token.raw) : fileLink("span", "", token.path as string, escapeHtml(token.raw))),
                },
              ]
            : []),
        ]
      : [],
    renderer: {
      codespan(token: Tokens.Codespan) {
        const kind = openable(token.text);
        if (kind) return cited("code", "", token.text, kind, escapeHtml(token.text));
        const path = wholeFile(token.text);
        if (path) return fileLink("code", "", path, escapeHtml(token.text));
        const slot = urlSlot(token.text.trim());
        return slot ? `<code>${escapeHtml(token.text)}</code>${slot}` : false; // false: o normal do marked
      },
      // bloco sem linguagem costuma ser saída de comando ou lista de arquivos; código de verdade fica como está
      code(token: Tokens.Code) {
        if (!files || !/^(?:te?xt|plain(?:text)?)?$/i.test((token.lang ?? "").trim())) return false;
        const parts = splitPaths(token.text, files);
        if (parts.every((p) => typeof p === "string")) return false;
        const body = parts.map((p) => (typeof p === "string" ? escapeHtml(p) : fileLink("span", "", p.path, escapeHtml(p.raw)))).join("");
        return `<pre><code>${body}\n</code></pre>\n`;
      },
      // HTML bruto dentro do .md (ex. <script>, <img onerror=...>) nunca é
      // interpretado como HTML: sai como texto visível, escapado.
      html(token: { text: string }) {
        return escapeHtml(token.text);
      },
      link(this: { parser: { parseInline(t: Tokens.Generic[]): string } }, token: Tokens.Link) {
        const was = inLink;
        inLink = true;
        const inner = this.parser.parseInline(token.tokens);
        inLink = was;
        const href = token.href ?? "";
        if (/^https?:\/\//i.test(href) && isHttpUrl(href)) {
          return `<a href="${escapeHtml(href)}" title="${escapeHtml(href)}">${inner}</a>${urlSlot(href)}`;
        }
        const path = local(href);
        if (path && localFileKind(path)) {
          return `<a data-local-href="${escapeHtml(path)}" title="${escapeHtml(path)}">${inner}</a>`;
        }
        const target = kindOf ? linkTarget(token.raw, href) : "";
        const kind = openable(target);
        if (kind) return cited("span", "md-link-off", target, kind, inner);
        const file = wholeFile(target);
        if (file) return fileLink("span", "md-link-off", file, inner);
        return `<span class="md-link-off" title="${escapeHtml(href)}">${inner}</span>`;
      },
      image(token: Tokens.Image) {
        const href = token.href ?? "";
        const alt = escapeHtml(token.text ?? "");
        if (/^https?:\/\//i.test(href)) {
          return `<span class="md-remote-img" data-href="${escapeHtml(href)}" title="Imagem remota não carregada (privacidade). Clique para abrir no navegador.">&#128444; ${alt ? `${alt} — ` : ""}${escapeHtml(href)}</span>${urlSlot(href)}`;
        }
        const path = local(href);
        if (path && localFileKind(path) === "image") {
          // <img>, nunca SVG embutido: nenhum script de SVG roda
          return `<img src="${escapeHtml(localFileURL(path))}" alt="${alt}" title="${escapeHtml(path)}" loading="lazy">`;
        }
        const target = kindOf ? linkTarget(token.raw, href) : "";
        const kind = openable(target);
        if (kind) return cited("span", "", target, kind, alt || escapeHtml(href));
        return `<span class="md-img-missing">${alt || escapeHtml(href)}</span>`;
      },
    },
  });
}

/** Markdown -> HTML seguro para dangerouslySetInnerHTML (painel de preview). */
export function renderMarkdownSafe(md: string, opts: MarkdownOpts = {}): string {
  const html = makeMarked(opts).parse(md, { async: false }) as string;
  return stripDangerous(html);
}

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
}

// Caminho de imagem solto no texto: sem espaço, a partir do começo da palavra.
const LOOSE_IMAGE = new RegExp(String.raw`(?<![\p{L}\p{N}_.:/\\~@%&=?#+-])(?:file:///)?(?:[A-Za-z]:(?=[\\/]))?[^\s"'\x60<>|*?()\[\]{}:]+\.(?:${IMAGE_FILE_EXT.map((e) => e.slice(1)).join("|")})(?![\p{L}\p{N}_\\/-]|\.[\p{L}\p{N}])`, "giu");

function looseImage(src: string, ok: (raw: string) => boolean): { index: number; raw: string } | null {
  for (const m of src.matchAll(LOOSE_IMAGE)) if (ok(m[0])) return { index: m.index, raw: m[0] };
  return null;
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
  const isImage = opts.imagePath;
  let inLink = false; // dentro de um link, quem manda é o link
  // codificado: sem aspas nem espaço, o nome do arquivo não sai do atributo
  const imageAttrs = (raw: string) => `data-bc-img="${encodeURIComponent(raw)}" role="link" tabindex="0" title="Ver imagem"`;
  const openable = (raw: string): boolean => {
    if (!isImage || inLink) return false;
    try {
      encodeURIComponent(raw);
    } catch {
      return false; // metade de um emoji no nome
    }
    return isImage(raw);
  };
  return new Marked({
    gfm: true,
    extensions: isImage
      ? [
          {
            name: "bcImg",
            level: "inline",
            start: (src: string) => looseImage(src, openable)?.index,
            tokenizer(src: string, tokens: Tokens.Generic[]) {
              if (this.lexer.state.inLink) return undefined;
              // meio de palavra: o começo dela ficou no pedaço anterior
              if (/[\p{L}\p{N}_.:/\\~@%&=?#+-]$/u.test(tokens[tokens.length - 1]?.raw ?? "")) return undefined;
              const line = /^\S*/.exec(src)![0];
              const hit = looseImage(line, openable);
              return hit?.index === 0 ? { type: "bcImg", raw: hit.raw } : undefined;
            },
            renderer: (token: Tokens.Generic) => `<span class="bc-path" ${imageAttrs(token.raw)}>${escapeHtml(token.raw)}</span>`,
          },
        ]
      : [],
    renderer: {
      codespan(token: Tokens.Codespan) {
        if (!openable(token.text)) return false; // o normal do marked
        return `<code class="bc-path" ${imageAttrs(token.text)}>${escapeHtml(token.text)}</code>`;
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
          return `<a href="${escapeHtml(href)}" title="${escapeHtml(href)}">${inner}</a>`;
        }
        const path = local(href);
        if (path && localFileKind(path)) {
          return `<a data-local-href="${escapeHtml(path)}" title="${escapeHtml(path)}">${inner}</a>`;
        }
        const target = isImage ? linkTarget(token.raw, href) : "";
        if (openable(target)) return `<span class="md-link-off bc-path" ${imageAttrs(target)}>${inner}</span>`;
        return `<span class="md-link-off" title="${escapeHtml(href)}">${inner}</span>`;
      },
      image(token: Tokens.Image) {
        const href = token.href ?? "";
        const alt = escapeHtml(token.text ?? "");
        if (/^https?:\/\//i.test(href)) {
          return `<span class="md-remote-img" data-href="${escapeHtml(href)}" title="Imagem remota não carregada (privacidade). Clique para abrir no navegador.">&#128444; ${alt ? `${alt} — ` : ""}${escapeHtml(href)}</span>`;
        }
        const path = local(href);
        if (path && localFileKind(path) === "image") {
          // <img>, nunca SVG embutido: nenhum script de SVG roda
          return `<img src="${escapeHtml(localFileURL(path))}" alt="${alt}" title="${escapeHtml(path)}" loading="lazy">`;
        }
        const target = isImage ? linkTarget(token.raw, href) : "";
        if (openable(target)) return `<span class="bc-path" ${imageAttrs(target)}>${alt || escapeHtml(href)}</span>`;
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

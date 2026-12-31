// Caminho de arquivo ou pasta de qualquer tipo no texto do chat do PC: o que vira clique e que caminho se copia.
// Só olha o texto: nada aqui pergunta ao disco (uma conversa pode citar milhares). Se o arquivo existe e
// como abre é o Go que diz, no clique (/api/chat/files/go). Na dúvida, não é caminho.
// Testado em tests/chatFilePaths.test.ts.
import { COMMAND, INNER_ARG, MEDIA_FILE_EXT, resolveAny, withUp, WSL_UNC } from "./chatImagePaths.ts";
import { noLine } from "./chatPaths.ts";
import { paneIsWsl, resolveLinkPath, stripFileScheme, type PaneLinkCtx } from "./localFile.ts";
import { FILE_EXT_SET } from "./termLinks.ts";

export interface FileRef {
  /** o trecho do texto, com ":linha" */
  raw: string;
  /** o caminho, sem a linha */
  path: string;
}

export interface PathFinder {
  /** o texto inteiro é um caminho (entre crases ou destino de link)? */
  whole: (text: string) => string | null;
  /** onde pode começar o próximo caminho solto no texto */
  next: (text: string) => number | undefined;
  /** o caminho que começa aqui; prev = o caractere anterior */
  at: (text: string, prev: string) => FileRef | null;
}

const KNOWN = new Set<string>([
  ...FILE_EXT_SET,
  ...MEDIA_FILE_EXT.map((e) => e.slice(1)),
  ..."qml qrc ui pro pri cmake mk ld s asm ino hxx cxx m mm rc idl def proto gradle properties bundle ipynb tsv diff patch bak orig db sqlite sqlite3 bin hex elf uf2 dts dtsi service timer socket plist crt cer pem ttf otf woff woff2 ico csproj sln vcxproj props targets resx iss nsi tf adoc rst tex less sass astro graphql prisma astx cu glsl hlsl map tmp out pid kicad_pro kicad_sch kicad_pcb kicad_sym kicad_mod sch brd gbr drl step stp stl dxf dwg net cir apk aab ipa dmg deb rpm msix whl nupkg epub heic tif tiff psd ai eps cdr".split(" "),
]);
const NAMES = /^(?:makefile|dockerfile|containerfile|jenkinsfile|procfile|gemfile|rakefile|license|readme|changelog|codeowners|\.(?:gitignore|gitattributes|gitmodules|dockerignore|editorconfig|npmrc|nvmrc|prettierrc|eslintrc|bashrc|zshrc|profile|bash_profile|env))$/i;
// pastas da raiz do Linux: "/api/chat/poll" é rota, "/compact" é comando
const ROOTS = /^(?:home|mnt|media|tmp|usr|etc|var|opt|root|srv|run|boot|lib|lib64|bin|sbin|data|workspace|workspaces|users|applications|library|volumes|[a-z])$/i;
const SPACE_ROOTS = /^(?:home|tmp|mnt|media|root|users|[a-z])$/i; // "/usr/bin/node app.js" é comando
const SITE = /^(?:www\.|[\w-]+(?:\.[\w-]+)*\.(?:com|br|org|net|io|dev|app|ai|gov|edu|me|co)$)/i;
// nome sem pasta, entre crases: o que costuma ser código ou nome de projeto
const NOT_BARE_EXT = /\.(?:exe|cmd|bat|com|dll|sys|msi|lnk|scr|url|inf|reg|r|m|s|sum|mod|env|def|net|map|out|tmp|pro|ui|socket|service|bundle|props|properties|targets|ai|step)$/i;
const NOT_BARE = /^(?:(?:console|logger|log|math|np|torch)\.log|(?:res|resp|response|req|request|r|body)\.json|(?:node|next|nuxt|vue|react|express|three|d3|chart|socket|discord|alpine|ember|backbone)\.js|[A-Z][a-z]+\.js|\.[a-z0-9]+)$/;
const BARE_OK = /^(?:go\.(?:mod|sum)|(?:[\w-]+\.)?cmakelists\.txt)$/i;
const SEG = /^[^\s*?"<>|:{}`]+$/u;

const extOf = (name: string): string => /[^.]\.([a-z0-9_]{1,12})$/i.exec(name)?.[1].toLowerCase() ?? "";
const known = (name: string) => KNOWN.has(extOf(name)) || NAMES.test(name);

type Mode = "loose" | "code" | "link";

function accept(raw: string, mode: Mode): boolean {
  if (raw.length < 2 || raw.length > 1024 || /[*?"<>|{}`\x00-\x1f]/.test(raw)) return false;
  const p = stripFileScheme(raw);
  if (/^[\\/]{2}/.test(p)) return WSL_UNC.test(p) && !/[:]/.test(p); // de rede: só tocar já manda a credencial do Windows
  const spaced = /\s/.test(p);
  if (spaced && (COMMAND.test(p) || INNER_ARG.test(p) || /\s$/.test(p))) return false;
  const root = /^(?:([A-Za-z]:)|(~)|())(?=[\\/])/.exec(p);
  const body = root ? p.slice(root[0].length) : p;
  if (body.includes(":")) return false; // esquema, ou "arquivo:fluxo"
  const segs = body.split(/[\\/]+/).filter(Boolean);
  const last = segs[segs.length - 1] ?? "";
  const dir = /[\\/]$/.test(body);
  if (root) {
    if (segs.includes("..")) return false;
    if (root[1]) return segs.length > 0 || mode !== "loose";
    if (root[2]) return segs.length > 0;
    if (spaced && !SPACE_ROOTS.test(segs[0])) return false;
    return (segs.length > 1 && (ROOTS.test(segs[0]) || known(last))) || (dir && segs.length === 1 && segs[0].length > 1 && ROOTS.test(segs[0]));
  }
  // relativo
  const dots = segs.findIndex((s) => s !== "." && s !== "..");
  const rest = dots < 0 ? [] : segs.slice(dots);
  if (rest.length === 0 || rest.includes("..") || /\s/.test(rest[0]) || !rest.every((s) => SEG.test(s.replace(/ /g, "_")))) return false;
  if (dots > 0) return known(last) || mode !== "loose" || rest.length > 1;
  if (rest.length === 1 && !dir) {
    if (mode === "loose") return false;
    return mode === "link" ? known(last) : BARE_OK.test(last) || (NAMES.test(last) && last.startsWith(".")) || (KNOWN.has(extOf(last)) && !NOT_BARE_EXT.test(last) && !NOT_BARE.test(last));
  }
  // "Node.js/Express.js", "a.ts/b.ts": lista, não pasta
  if (SITE.test(rest[0]) || /^HK(?:LM|CU|CR|EY)/.test(rest[0]) || rest.slice(0, -1).some((s) => KNOWN.has(extOf(s)))) return false;
  return known(last) || (dir && mode !== "loose" && rest.every((s) => /[\p{L}]{2}/u.test(s)));
}

/** Onde o clique procura, em ordem. Vazio = não dá para saber, e não vira clique. */
export function fileTries(path: string, ctx: PaneLinkCtx): string[] {
  let p = stripFileScheme(path.trim());
  // Git Bash: "/c/repo" é C:\repo; no WSL não
  const bash = paneIsWsl(ctx) ? null : /^\/([A-Za-z])(\/.*)$/.exec(p);
  if (bash) p = `${bash[1].toUpperCase()}:${bash[2]}`;
  const up = /^(?:\.[\\/])*((?:\.\.[\\/])+)/.exec(p);
  if (up) {
    const base = ctx.paneCwd ? resolveLinkPath(ctx.paneCwd, ctx) : null;
    const m = base ? /^([A-Za-z]:|\\\\[^\\]+\\[^\\]+)(.*)$/.exec(base) : null;
    if (!m) return [];
    const segs = m[2].split("\\").filter(Boolean);
    const n = up[1].match(/\.\./g)!.length;
    if (n > segs.length) return [];
    p = [m[1], ...segs.slice(0, segs.length - n), p.slice(up[0].length).replace(/\//g, "\\")].join("\\");
  }
  const full = resolveAny(p, ctx);
  if (!full) return [];
  const clean = (s: string) => (s.length > 3 ? s.replace(/\\+$/, "") : s);
  return withUp(p, full, ctx).map(clean);
}

const BEFORE = String.raw`\p{L}\p{N}_.:/\\~@%&=?#+$}\])-`;
const NOT_BEFORE = new RegExp(`[${BEFORE}]$`, "u");
const START = new RegExp(String.raw`(?<![${BEFORE}])(?=file://|[A-Za-z]:[\\/]|\\\\wsl|~[\\/]|\.{0,2}[\\/]|[\p{L}\p{N}_@.][\p{L}\p{N}_@.+-]{0,200}[\\/])`, "giu");
const TOKEN = /^(?:file:\/\/)?(?:\/?[A-Za-z]:(?=[\\/]))?[^\s"'`<>|*?()[\]{}:,;“”«»]{1,1024}/u;
const LINE = /^(?::\d+){1,2}(?:-\d+)?(?![\p{L}\p{N}_])/u;
const CLOSE: Record<string, string> = { '"': '"', "'": "'", "`": "`", "“": "”", "«": "»" };

// "C:\Minha pasta\nota 1.txt" solto: a pasta com espaço vai até a próxima barra; o nome, até a extensão
const W = String.raw`[^\s"'\x60<>|*?()\[\]{}:,;\\/“”«»]+`;
const PF = String.raw`(?:Program Files|Arquivos de Programas)(?: \(x86\))?`;
const SPACED = new RegExp(String.raw`^[A-Za-z]:([\\/])(?:(?:${PF}|${W}(?: ${W}){0,4})\1)*(?:${PF}(?![\p{L}\p{N}])|${W}(?: ${W}){0,4}\.[A-Za-z][A-Za-z0-9_]{0,11}(?![\p{L}\p{N}_\\/-])|${W})?`, "iu");
const JOINS = /\s(?:e|ou|o|a|os|as|and|or|the|para|to|em|in|no|na|com|with|->|→|=>|-|–|—)\s/i;

/** Com espaço o fim é um palpite: para na palavra que liga ("C:\a e src\b.ts") e no arquivo que já acabou. */
function spacedAt(src: string): string | null {
  const m = SPACED.exec(src.slice(0, 600))?.[0].replace(/[.!…]+$/u, "");
  if (!m || !/\s/.test(m)) return null;
  const sep = m[2];
  const segs = m.split(sep);
  let out = segs[0];
  for (const [i, seg] of segs.entries()) {
    if (i === 0) continue;
    const last = i === segs.length - 1;
    let cut = seg;
    if (!/^(?:Program Files|Arquivos de Programas)(?: \(x86\))?$/i.test(seg)) {
      cut = seg.split(JOINS)[0].replace(/^(\S*\.[\p{L}\p{N}]{1,8})\s.*$/u, "$1");
      if (last && /\s/.test(cut) && !KNOWN.has(extOf(cut))) cut = cut.split(" ")[0];
    }
    out += sep + cut;
    if (cut !== seg) break;
  }
  return /\s/.test(out) ? out : null;
}

const encodable = (s: string) => {
  try {
    encodeURIComponent(s);
    return true;
  } catch {
    return false; // metade de um emoji no nome
  }
};

export function pathFinder(ctx: PaneLinkCtx): PathFinder {
  const ok = (p: string, mode: Mode) => accept(p, mode) && encodable(p) && fileTries(p, ctx).length > 0;
  const at = (src: string, prev: string): FileRef | null => {
    if (NOT_BEFORE.test(prev)) return null;
    const close = CLOSE[prev];
    if (close) {
      const end = src.slice(0, 400).indexOf(close);
      const q = end > 0 ? src.slice(0, end) : "";
      if (/\s/.test(q) && !q.includes("\n")) {
        const path = noLine(q);
        if (/^(?:[A-Za-z]:|~)?[\\/]/.test(path) && ok(path, "loose")) return { raw: q, path };
      }
    }
    const spaced = spacedAt(src);
    let raw = spaced && ok(spaced, "loose") ? spaced : null;
    if (!raw) {
      const t = TOKEN.exec(src)?.[0] ?? "";
      if (/^[*?[{(<]/.test(src.slice(t.length))) return null; // "src/*.ts", "app/[id]/x": o caminho não acaba aqui
      raw = t.replace(/[.!…]+$/u, "");
    }
    const path = noLine(raw);
    if (!ok(path, "loose")) return null;
    const line = path === raw && extOf(path) ? (LINE.exec(src.slice(raw.length))?.[0] ?? "") : "";
    return { raw: raw + line, path };
  };
  return {
    at,
    whole: (text) => {
      const path = noLine(text.trim());
      return ok(path, "code") ? path : null;
    },
    next: (text) => {
      for (const m of text.matchAll(START)) if (at(text.slice(m.index, m.index + 2048), text.slice(Math.max(0, m.index - 1), m.index))) return m.index;
      return undefined;
    },
  };
}

const PLAIN_MAX = 20_000; // um log colado inteiro não ganha milhares de links

/** Texto puro partido nos caminhos que ele cita. */
export function splitPaths(text: string, finder: PathFinder): (string | FileRef)[] {
  if (text.length > PLAIN_MAX) return [text];
  const out: (string | FileRef)[] = [];
  let done = 0;
  for (const m of text.matchAll(START)) {
    if (m.index < done) continue;
    const hit = finder.at(text.slice(m.index, m.index + 2048), text.slice(Math.max(0, m.index - 1), m.index));
    if (!hit) continue;
    if (m.index > done) out.push(text.slice(done, m.index));
    out.push(hit);
    done = m.index + hit.raw.length;
  }
  if (done < text.length || out.length === 0) out.push(text.slice(done));
  return out;
}

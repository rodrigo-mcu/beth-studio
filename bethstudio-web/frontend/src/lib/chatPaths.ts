// Arquivos que o agente citou numa mensagem, para o celular oferecer Ver e Salvar (phone/Files.tsx).
// Aqui só se reconhece o que parece caminho; quem diz se o arquivo existe e pode sair é o PC
// (phone_files.go), que confere se o texto está mesmo na conversa. Por isso cada item é um
// trecho literal da mensagem. Funções puras, testadas em tests/chatPaths.test.ts.

export type FileKind = "video" | "audio" | "image" | "pdf" | "text" | "other";

export interface FileInfo {
  raw: string;
  id?: string;
  name?: string;
  size?: number;
  kind?: FileKind;
  state: "ok" | "missing" | "blocked";
}

const MEDIA = "mp4|m4v|mov|webm|mp3|m4a|aac|wav|ogg|opus|flac|png|jpe?g|gif|webp|bmp|svg|heic";
const OFFICE = "pdf|docx?|xlsx?|pptx?|odt|ods|odp|rtf|zip|7z|rar|tar|gz|apk|aab|ipa|dmg|exe|msi|stl|step|stp|dxf|dwg|cdr|psd|ai|eps";
const TEXTS = "md|markdown|txt|csv|html?|log";
const has = (exts: string) => new RegExp(String.raw`\.(?:${exts})$`, "i");
const RESULT = has(`${MEDIA}|${OFFICE}`);
const DOC = has(TEXTS);
const EXT = /\.[a-z0-9]{1,8}$/i;
const ABS = /^(?:[a-z]:[\\/]|\\\\|~[\\/]|\/)/i;

/** "a.ts:12", "a.ts:12:3" e "a.ts#L3" apontam para o arquivo. */
export const noLine = (s: string) => s.replace(/(?:#L\d+(?:-L?\d+)?|(?::\d+){1,2}(?:-\d+)?)$/i, "");

function asPath(raw: string): string | null {
  const p = noLine(raw.trim());
  if (p.length < 4 || p.length > 1024 || /[*?"<>|{}\n]/.test(p) || /^[a-z][a-z0-9+.-]+:/i.test(p) || p.includes("..") || !EXT.test(p)) return null;
  if (ABS.test(p)) return p;
  // relativo: só o que costuma ser entrega (vídeo, imagem, PDF…) ou documento com a pasta escrita
  if (/\s/.test(p) && !/[\\/]/.test(p)) return null;
  return RESULT.test(p) || (DOC.test(p) && /[\\/]/.test(p)) ? p : null;
}

/** Os caminhos de arquivo do texto, sem repetir: primeiro os que são entrega, depois documentos e o resto. */
export function citedFiles(md: string): string[] {
  const out: string[] = [];
  const add = (s: string) => {
    const p = asPath(s);
    if (p && !out.includes(p)) out.push(p);
  };
  let rest = md.replace(/!?\[[^\]\n]*\]\(\s*(?:<([^>\n]+)>|([^)\s]+))(?:\s+"[^"\n]*")?\s*\)/g, (_all, a?: string, b?: string) => {
    add(a ?? b ?? "");
    return " ";
  });
  rest = rest.replace(/(`+)([^`\n]+)\1/g, (_all, _t, code: string) => {
    add(code);
    return " ";
  });
  // solto no texto (ou num bloco de código): só caminho completo, sem espaço
  for (const m of rest.matchAll(/(?:^|[\s("'=])((?:[a-z]:[\\/]|\\\\|~[\\/]|\/)[^\s"'<>|*?`()]+)/gim)) add(m[1].replace(/[.,;:!\])]+$/, ""));
  const rank = (p: string) => (RESULT.test(p) ? 0 : DOC.test(p) ? 1 : 2);
  return out.sort((a, b) => rank(a) - rank(b));
}

export function fileSize(n: number): string {
  if (n < 1024) return `${n} bytes`;
  const kb = n / 1024;
  if (kb < 1000) return `${Math.round(kb)} KB`;
  const mb = kb / 1024;
  const f = (v: number) => v.toLocaleString("pt-BR", { maximumFractionDigits: v < 10 ? 1 : 0 });
  return mb < 1000 ? `${f(mb)} MB` : `${f(mb / 1024)} GB`;
}

export function fileURL(id: string, download = false): string {
  return `/api/phone/file/${id}${download ? "?download=1" : ""}`;
}

/** Quem pergunta ao PC pelos arquivos: junta os pedidos, guarda as respostas e tenta de novo os que faltaram. */
export class FileBook {
  private got = new Map<string, FileInfo & { at: number }>();
  private queue = new Set<string>();
  private busy = false;
  private off = false;
  private subs = new Set<() => void>();
  version = 0;

  private ask: (paths: string[]) => Promise<FileInfo[]>;
  private now: () => number;
  constructor(ask: (paths: string[]) => Promise<FileInfo[]>, now: () => number = Date.now) {
    this.ask = ask;
    this.now = now;
  }

  get(raw: string): FileInfo | undefined {
    return this.got.get(raw);
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  getVersion = () => this.version;

  want(raws: string[]): void {
    for (const r of raws) {
      const g = this.got.get(r);
      // o agente pode citar o arquivo antes de terminar de gravar
      if (!g || (g.state === "missing" && this.now() - g.at > 30_000)) this.queue.add(r);
    }
    void this.flush();
  }

  /** Pergunta de novo por um arquivo (o Studio reiniciou, o arquivo mudou). */
  async fresh(raw: string): Promise<FileInfo> {
    const [f] = await this.ask([raw]);
    if (!f) throw new Error("O PC não respondeu sobre este arquivo.");
    this.put([f]);
    return f;
  }

  private put(files: FileInfo[]) {
    for (const f of files) this.got.set(f.raw, { ...f, at: this.now() });
    this.version++;
    this.subs.forEach((fn) => fn());
  }

  private async flush() {
    if (this.busy || this.off) return;
    this.busy = true;
    await Promise.resolve(); // junta os pedidos das mensagens desenhadas juntas
    try {
      while (this.queue.size) {
        const batch = [...this.queue].slice(0, 40);
        batch.forEach((r) => this.queue.delete(r));
        this.put(await this.ask(batch));
      }
    } catch (e) {
      // programa do PC sem esta função: nada de insistir
      if ((e as { status?: number }).status === 404) this.off = true;
      this.queue.clear();
    } finally {
      this.busy = false;
    }
  }
}

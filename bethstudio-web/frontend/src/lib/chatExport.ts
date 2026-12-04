// Exporta a conversa do chat para markdown: mensagens, cada ação em uma linha, imagens como caminhos.
// Só o que já está carregado na janela. O conteúdo nunca vai a log.
import type { ChatItem } from "./chat.ts";
import { extractUserImages } from "./chatImages.ts";
import { classifyUser } from "./chatSystem.ts";
import { fmtTime, shortArg, toolKind, toolStatus, type ToolKind } from "./chatView.ts";

const VERB: Record<ToolKind, string> = { read: "Ler", edit: "Editar", bash: "Comando", search: "Buscar", web: "Web", task: "Tarefa", other: "Ação" };
const STATUS: Record<string, string> = { running: "executando", ok: "concluído", err: "erro", none: "" };

function oneLine(s: string): string {
  return s.replace(/\s+/g, " ").trim();
}

export function exportFileName(now: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `conversa-${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}-${p(now.getHours())}${p(now.getMinutes())}.md`;
}

export function chatToMarkdown(items: ChatItem[], opts: { agent: string; now: Date; hasOlder?: boolean }): string {
  const p = (n: number) => String(n).padStart(2, "0");
  const when = `${p(opts.now.getDate())}/${p(opts.now.getMonth() + 1)}/${opts.now.getFullYear()} ${p(opts.now.getHours())}:${p(opts.now.getMinutes())}`;
  const out: string[] = [`# Conversa com o ${opts.agent}`, "", `Exportada do Beth Studio em ${when}.`];
  if (opts.hasOlder) out.push("", "_Só as mensagens carregadas na janela; há mais antigas que não entraram._");
  for (const it of items) {
    const time = fmtTime(it.ts);
    if (it.kind === "separator") {
      out.push("", "---", "", `_${it.text || "Conversa compactada"}_`);
    } else if (it.kind === "user") {
      const c = classifyUser(it);
      if (c.kind === "note") {
        out.push("", `> Aviso: ${oneLine(c.note.title)}`);
        continue;
      }
      out.push("", `### Você${time ? ` · ${time}` : ""}`, "", c.text.trim() || "[imagem]");
      const imgs = extractUserImages(c.text);
      if (imgs.length) out.push("", ...imgs.map((x) => `Imagem: ${x}`));
      else if (it.images) out.push("", `[${it.images === 1 ? "1 imagem" : `${it.images} imagens`}]`);
    } else {
      const parts: string[] = [];
      let acts: string[] = [];
      const flush = () => {
        if (acts.length) parts.push(acts.join("\n"));
        acts = [];
      };
      for (const b of it.blocks ?? []) {
        if (b.kind === "text" && (b.text ?? "").trim()) {
          flush();
          parts.push((b.text ?? "").trim());
        } else if (b.kind === "tool") {
          const kind = toolKind(b.tool);
          const arg = shortArg(kind, b.brief);
          const st = STATUS[toolStatus(b)];
          acts.push(`- ${VERB[kind] === "Ação" ? b.tool || "Ação" : VERB[kind]}${arg ? `: \`${arg.replace(/`/g, "'")}\`` : ""}${st ? ` (${st})` : ""}`);
        }
      }
      flush();
      if (parts.length) out.push("", `### ${opts.agent}${time ? ` · ${time}` : ""}`, "", parts.join("\n\n"));
    }
  }
  return out.join("\n") + "\n";
}

// Imagens coladas ou soltas no campo do chat. O Go salva o PNG (mesma pasta e mesmo
// ![image](caminho) do terminal, com /mnt/c/... em terminal WSL) e devolve o texto;
// aqui só se decide o que enviar, onde inserir e como tirar o anexo antes de enviar.
import { filesFromTransfer, isImageFile, MAX_PASTE_BYTES } from "./pasteMedia.ts";

export interface ChatChip {
  id: number;
  /** texto que o servidor devolveu (![image](caminho)); é o que está no campo */
  text: string;
  /** miniatura (object URL); vazia quando o anexo não é imagem */
  thumb: string;
  /** anexo que não é imagem: chip com o nome e o caminho no texto */
  file?: boolean;
  name: string;
}

type Transfer = Parameters<typeof filesFromTransfer>[0];

/** Imagens de um clipboardData/dataTransfer. Vazio se for só texto. */
export function imageFilesFrom(data: Transfer): File[] {
  return filesFromTransfer(data).filter((f) => isImageFile(f));
}

/** Recusa vazio e arquivo grande; devolve a mensagem ou null. */
export function imageProblem(f: { size: number; name?: string }): string | null {
  const n = f.name || "imagem";
  if (f.size === 0) return `${n} está vazia`;
  if (f.size > MAX_PASTE_BYTES) return `${n} passa de 25 MB`;
  return null;
}

/** POST que só salva a imagem (nopaste=1): nada vai ao terminal. */
export function chatImageURL(pane: number): string {
  return `/api/paste-image?${new URLSearchParams({ pane_id: String(pane), nopaste: "1" }).toString()}`;
}

/** Insere text entre start e end (o cursor), separado por espaço do que está ao lado. */
export function insertAtSelection(draft: string, start: number, end: number, text: string): { value: string; cursor: number } {
  const s = Math.max(0, Math.min(start, draft.length));
  const e = Math.max(s, Math.min(end, draft.length));
  const before = draft.slice(0, s);
  const after = draft.slice(e);
  const lead = before !== "" && !/\s$/u.test(before) ? " " : "";
  const ins = lead + text + " ";
  const trail = after.startsWith(" ") ? after.slice(1) : after; // evita espaço duplo
  return { value: before + ins + trail, cursor: before.length + ins.length };
}

/** Tira o anexo: remove o texto dele do campo (e um espaço vizinho) e o chip da lista. */
export function removeChip(chips: ChatChip[], draft: string, id: number): { chips: ChatChip[]; draft: string } {
  const c = chips.find((x) => x.id === id);
  const rest = chips.filter((x) => x.id !== id);
  if (!c) return { chips, draft };
  const i = draft.indexOf(c.text);
  if (i < 0) return { chips: rest, draft };
  let a = i;
  let b = i + c.text.length;
  if (draft[b] === " ") b++;
  else if (a > 0 && draft[a - 1] === " ") a--;
  return { chips: rest, draft: draft.slice(0, a) + draft.slice(b) };
}

/** Chips cujo texto a pessoa apagou do campo à mão somem também. */
export function pruneChips(chips: ChatChip[], draft: string): ChatChip[] {
  const kept = chips.filter((c) => draft.includes(c.text));
  return kept.length === chips.length ? chips : kept;
}

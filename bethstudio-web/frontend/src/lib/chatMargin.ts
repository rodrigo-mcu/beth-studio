// Estilo "Margem" do chat: a coluna tem só o pedido e a resposta; o registro (hora, trabalho, avisos internos)
// vai para a margem. Os turnos são os do Fluido (chatFluid.ts). Testado em tests/chatMargin.test.ts.
import { actionCount, fmtSpan, isInterrupt, type FluidRow, type WorkSummary } from "./chatFluid.ts";
import type { ChatRow } from "./chatView.ts";

export type NoteRow = Extract<ChatRow, { type: "note" }>;

export interface MarginItem {
  row: FluidRow;
  /** avisos internos que provocaram este turno */
  notes: NoteRow[];
}

/** O aviso que veio logo antes de um turno entra na margem dele; os outros ficam na própria linha. */
export function marginRows(rows: FluidRow[]): MarginItem[] {
  const out: MarginItem[] = [];
  let held: NoteRow[] = [];
  const flush = () => {
    for (const row of held) out.push({ row, notes: [] });
    held = [];
  };
  for (const row of rows) {
    if (row.type === "note" && !isInterrupt(row)) {
      held.push(row);
      continue;
    }
    if (row.type === "turn") {
      out.push({ row, notes: held });
      held = [];
      continue;
    }
    flush();
    out.push({ row, notes: [] });
  }
  flush();
  return out;
}

export interface WorkParts {
  head: string;
  count: string;
  errors: string;
}

/** O resumo do trabalho em linhas curtas; vazio = nada a dizer. Os arquivos alterados já estão na lista sob a resposta. */
export function workParts(w: WorkSummary, live: boolean): WorkParts {
  return {
    head: live ? "Trabalhando" : w.ms === null ? "Trabalhou" : `Trabalhou ${fmtSpan(w.ms)}`,
    count: actionCount(w),
    errors: w.errors > 0 ? `${w.errors} com erro` : "",
  };
}

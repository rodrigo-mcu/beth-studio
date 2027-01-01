// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/ndjson.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

/** Separa linhas NDJSON completas; o resto fica para o proximo pedaco. */
export function parseNDJSON(buffer: string): { events: Record<string, unknown>[]; rest: string } {
  const lines = buffer.split("\n");
  const rest = lines.pop() ?? "";
  const events: Record<string, unknown>[] = [];
  for (const l of lines) {
    const t = l.trim();
    if (!t) continue;
    try {
      events.push(JSON.parse(t) as Record<string, unknown>);
    } catch {
      /* linha quebrada: ignora */
    }
  }
  return { events, rest };
}

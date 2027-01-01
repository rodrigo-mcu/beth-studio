// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/chatPatch.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Edições gravadas como diff (Codex e OpenCode). Puras, testadas em tests/chatFiles.test.ts.

export interface EditLine {
  kind: "ctx" | "add" | "del";
  text: string;
}

/** As linhas de um diff de um arquivo só (Codex e OpenCode gravam a edição assim). */
export function patchLines(patch: string): EditLine[] {
  if (!patch) return [];
  const ls = patch.replace(/\n$/, "").split("\n").map((l) => l.replace(/\r$/, ""));
  const from = ls.findIndex((l, i) => l.startsWith("--- ") && !!ls[i + 1]?.startsWith("+++ ") && !ls.slice(0, i).some((x) => x.startsWith("@@")));
  const out: EditLine[] = [];
  for (const l of from >= 0 ? ls.slice(from + 2) : ls) {
    if (l.startsWith("@@") || l.startsWith("*** ") || l.startsWith("\\ ")) continue;
    if (l[0] === "+") out.push({ kind: "add", text: l.slice(1) });
    else if (l[0] === "-") out.push({ kind: "del", text: l.slice(1) });
    else out.push({ kind: "ctx", text: l.slice(1) });
  }
  return out;
}

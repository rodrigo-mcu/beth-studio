import type { PaneInfo } from "@/shared/paneInfo";
import { buildView, paneName, startFragment, terminalHref, terminalRoute } from "../rows";

function pane(id: number, extra: Partial<PaneInfo> = {}): PaneInfo {
  return {
    window_id: 1,
    tab_id: id,
    pane_id: id,
    workspace: "default",
    size: { rows: 24, cols: 80 },
    title: `term ${id}`,
    cwd: "",
    cursor_x: 0,
    cursor_y: 0,
    tab_title: "",
    window_title: "",
    is_active: false,
    is_zoomed: false,
    ...extra,
  };
}

const base = { agents: {}, names: null, recent: {}, query: "", kind: "all" as const, now: 10 * 60_000 };

describe("lista nativa: o que aparece", () => {
  it("antes da lista chegar: nada e total null", () => {
    const v = buildView({ ...base, panes: null });
    expect(v.total).toBeNull();
    expect(v.sections).toEqual([]);
  });

  it("agentes esperando no topo, com o tempo; o resto depois, com título só quando há os dois grupos", () => {
    const panes = [pane(1, { title: "beta" }), pane(2, { title: "alfa" }), pane(3, { title: "Ajustar o build", agent_name: "claude" })];
    const v = buildView({ ...base, panes, agents: { 3: { pane: 3, reason: "bell", detail: "", since: 6 * 60_000 } } });
    expect(v.sections.map((s) => s.title)).toEqual(["Esperando você", "Outros terminais"]);
    expect(v.sections[0]?.data[0]).toMatchObject({ id: 3, name: "Ajustar o build", waiting: true, when: "há 4 min" });
    expect(v.sections[0]?.data[0]?.agent?.label).toBe("Claude");
    expect(v.sections[1]?.data.map((r) => r.name)).toEqual(["alfa", "beta"]);
    const only = buildView({ ...base, panes: [pane(1)] });
    expect(only.sections).toHaveLength(1);
    expect(only.sections[0]?.title).toBeNull();
  });

  it("aberto por último no celular vai para o topo dos outros", () => {
    const panes = [pane(1, { title: "a" }), pane(2, { title: "b" }), pane(3, { title: "c" })];
    const v = buildView({ ...base, panes, recent: { 3: 500, 2: 100 } });
    expect(v.sections[0]?.data.map((r) => r.id)).toEqual([3, 2, 1]);
  });

  it("nome dado à aba no Studio vence o título; o símbolo do agente sai do título", () => {
    expect(paneName(pane(1, { title: "✳ Ajustar build" }), null)).toBe("Ajustar build");
    expect(paneName(pane(1, { title: "x" }), { "1": " Servidor " })).toBe("Servidor");
  });

  it("tipo e pasta na segunda linha", () => {
    const v = buildView({ ...base, panes: [pane(1, { kind: "wsl", kind_label: "WSL · Ubuntu", cwd: "file://pc/home/rodrigo/repo/app" })] });
    expect(v.sections[0]?.data[0]?.meta).toBe("WSL · Ubuntu · ~/repo/app");
    const unknown = buildView({ ...base, panes: [pane(2, { kind_label: "Desconhecido" })] });
    expect(unknown.sections[0]?.data[0]?.meta).toBe("Terminal");
  });

  it("busca e tipos: filtra, conta e volta para Todos se o tipo sumiu", () => {
    const panes = [pane(1, { title: "api", kind: "wsl" }), pane(2, { title: "web", kind: "powershell" }), pane(3, { title: "api docs", kind: "cmd" })];
    const v = buildView({ ...base, panes, query: "api" });
    expect(v.shown).toBe(2);
    expect(v.filtering).toBe(true);
    expect(v.chips).toEqual(["all", "wsl", "powershell", "cmd"]);
    const byKind = buildView({ ...base, panes, kind: "powershell" });
    expect(byKind.sections[0]?.data.map((r) => r.id)).toEqual([2]);
    const gone = buildView({ ...base, panes, kind: "ssh" });
    expect(gone.kind).toBe("all");
    expect(gone.shown).toBe(3);
  });

  it("terminal repetido na lista aparece uma vez só", () => {
    const v = buildView({ ...base, panes: [pane(1), pane(1)] });
    expect(v.total).toBe(1);
  });
});

describe("navegação da lista para a tela do terminal", () => {
  it("cada terminal abre /terminal/<id>", () => {
    expect(terminalHref(12)).toBe("/terminal/12");
  });

  it("chat nativo ligado: só o agente com conversa abre a tela nativa; desligado, nada muda", () => {
    const panes = [pane(1, { agent_name: "claude", agent: true }), pane(2), pane(3, { agent_name: "grok", agent: true }), pane(4, { title: "✳ Claude", agent: true })];
    const go = (id: number, on: boolean) => terminalRoute(id, panes, on);
    expect([1, 2, 3, 4].map((id) => go(id, false))).toEqual(["/terminal/1", "/terminal/2", "/terminal/3", "/terminal/4"]);
    expect([1, 2, 3, 4].map((id) => go(id, true))).toEqual(["/terminal/1", "/terminal/2?pagina=1", "/terminal/3?pagina=1", "/terminal/4"]);
  });

  it("a rota diz o que a página abre primeiro", () => {
    expect(startFragment("12")).toBe("pane=12");
    expect(startFragment("novo")).toBe("launch");
    expect(startFragment("grade")).toBe("grid");
    expect(startFragment("painel")).toBe("painel");
    expect(startFragment("")).toBeNull();
    expect(startFragment("12;alert(1)")).toBeNull();
    expect(startFragment("../x")).toBeNull();
    expect(startFragment("1234567890")).toBeNull();
  });
});

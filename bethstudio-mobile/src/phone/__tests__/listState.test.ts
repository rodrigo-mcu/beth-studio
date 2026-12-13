import { applyServerMessage, EMPTY_LIST, onSocketOpen } from "../listState";

const pane = (id: number, extra: Record<string, unknown> = {}) => ({ pane_id: id, window_id: 1, tab_id: id, title: `t${id}`, cwd: "", ...extra });
const msg = (o: unknown) => JSON.stringify(o);

describe("estado da lista nativa (eventos do /ws)", () => {
  it("list traz os terminais e junta o agente de cada um (pane_agents)", () => {
    let st = applyServerMessage(EMPTY_LIST, msg({ ev: "pane_agents", agents: { "2": "claude" }, admin: [3] }), 0);
    st = applyServerMessage(st, msg({ ev: "list", panes: [pane(1), pane(2), pane(3)] }), 0);
    expect(st.panes?.map((p) => p.pane_id)).toEqual([1, 2, 3]);
    expect(st.panes?.[1]?.agent_name).toBe("claude");
    expect(st.panes?.[2]?.admin).toBe(true);
  });

  it("agent marca e desmarca quem espera, mantendo o 'desde'", () => {
    let st = applyServerMessage(EMPTY_LIST, msg({ ev: "agent", pane_id: 5, waiting: true, reason: "bell" }), 1000);
    st = applyServerMessage(st, msg({ ev: "agent", pane_id: 5, waiting: true, reason: "toast" }), 9000);
    expect(st.agents[5]).toEqual({ pane: 5, reason: "toast", detail: "", since: 1000 });
    st = applyServerMessage(st, msg({ ev: "agent", pane_id: 5, waiting: false, reason: "dismissed" }), 9500);
    expect(st.agents[5]).toBeUndefined();
  });

  it("pane_gone tira o terminal e o aviso dele", () => {
    let st = applyServerMessage(EMPTY_LIST, msg({ ev: "list", panes: [pane(1), pane(2)] }), 0);
    st = applyServerMessage(st, msg({ ev: "agent", pane_id: 2, waiting: true, reason: "bell" }), 0);
    st = applyServerMessage(st, msg({ ev: "pane_gone", pane_id: 2 }), 0);
    expect(st.panes?.map((p) => p.pane_id)).toEqual([1]);
    expect(st.agents[2]).toBeUndefined();
  });

  it("settings traz os nomes das abas; outros eventos e lixo não mudam nada", () => {
    const st = applyServerMessage(EMPTY_LIST, msg({ ev: "settings", pane_names: { "1": "Build", "2": 3 } }), 0);
    expect(st.names).toEqual({ "1": "Build" });
    expect(applyServerMessage(st, msg({ ev: "screen", pane_id: 1, text: "x" }), 0)).toBe(st);
    expect(applyServerMessage(st, "não é json", 0)).toBe(st);
    expect(applyServerMessage(st, msg({ ev: "list", panes: "x" }), 0)).toBe(st);
    expect(applyServerMessage(st, msg({ ev: "settings" }), 0)).toBe(st);
  });

  it("list ignora itens sem pane_id e completa título e pasta", () => {
    const st = applyServerMessage(EMPTY_LIST, msg({ ev: "list", panes: [{ title: "sem id" }, { pane_id: 7 }] }), 0);
    expect(st.panes).toHaveLength(1);
    expect(st.panes?.[0]).toMatchObject({ pane_id: 7, title: "", cwd: "" });
  });

  it("socket novo zera quem espera (o PC reenvia) e mantém a lista", () => {
    let st = applyServerMessage(EMPTY_LIST, msg({ ev: "list", panes: [pane(1)] }), 0);
    st = applyServerMessage(st, msg({ ev: "agent", pane_id: 1, waiting: true, reason: "bell" }), 0);
    const next = onSocketOpen(st);
    expect(next.agents).toEqual({});
    expect(next.panes).toBe(st.panes);
  });
});

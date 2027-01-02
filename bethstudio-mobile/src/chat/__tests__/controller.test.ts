import { ASK_CHOICE, ASK_PERMISSION, LEFT, LINGER_MS, NO_AGENT, READ_ONLY, STOP_LOCK_MS } from "../controller";
import { agent, flush, permission, poll, setup, T0, user } from "./fakes";

const write = (t: ReturnType<typeof setup>, text: string, voice = false) => t.drafts.set(7, { text, voice, raw: null });
const states = (t: ReturnType<typeof setup>) => t.outbox.list(7).map((m) => `${m.body}:${m.state}`);

describe("conversa", () => {
  it("abre: observa só este terminal, lê a conversa e mostra o nome da aba", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open();
    expect(ws.ops("watch")).toEqual([{ op: "watch", pane_ids: [7] }]);
    const s = t.chat.getSnapshot();
    expect(s.decision).toBe("native");
    expect(s.model.items.map((i) => i.id)).toEqual(["u1", "a2"]);
    expect(s.name).toBe("Build");
    expect(s.conn).toBe("open");
  });

  it("shell comum e agente sem conversa vão para a página; terminal fechado avisa", async () => {
    const shell = setup({ agent: "" });
    shell.chat.start();
    await shell.open();
    expect(shell.chat.getSnapshot().decision).toBe("page");

    const fresh = setup();
    fresh.pc.poll = poll([], { state: "sem_arquivo" });
    fresh.chat.start();
    await fresh.open();
    expect(fresh.chat.getSnapshot().decision).toBe("page");

    const gone = setup();
    gone.chat.start();
    const ws = await gone.open();
    ws.receive({ ev: "pane_gone", pane_id: 7 });
    expect(gone.chat.getSnapshot().decision).toBe("gone");
  });

  it("conversa já aberta que some (/clear) não joga a pessoa para a página", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    t.pc.poll = poll([], { state: "sem_arquivo" });
    await t.clock.advance(2500);
    expect(t.chat.getSnapshot().model.state).toBe("sem_arquivo");
    expect(t.chat.getSnapshot().decision).toBe("native");
  });

  it("segundo plano: socket, prazos e leitura param; a volta abre socket novo e observa de novo", async () => {
    const t = setup();
    t.chat.start();
    const first = await t.open();
    t.chat.pause();
    expect(first.closed).toBe(true);
    expect(t.clock.items.size).toBe(0);
    const before = t.calls.length;
    await t.clock.advance(10 * 60_000);
    expect(t.calls.length).toBe(before);
    expect(t.count("/api/phone/chat/close")).toBe(0);

    t.pc.poll = poll([user(1, "oi"), agent(2, "olá"), agent(3, "terminei")]);
    t.chat.start();
    const second = await t.open();
    expect(second).not.toBe(first);
    expect(second.ops("watch")).toHaveLength(1);
    expect(t.chat.getSnapshot().model.items).toHaveLength(3);
  });

  it("sair da tela: tudo para e o PC é avisado uma vez, também depois do segundo plano", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    t.chat.pause();
    t.chat.leave();
    t.chat.leave();
    await flush();
    expect(t.clock.items.size).toBe(0);
    expect(t.count("/api/phone/chat/close")).toBe(1);
  });

  it("troca de terminal durante um pedido: a resposta atrasada do primeiro não aparece em nenhum", async () => {
    const t = setup();
    let answer: (v: { status: number; body: unknown }) => void = () => undefined;
    t.pc.on["/api/phone/chat/poll"] = (c) => (c.body.pane === 7 ? new Promise((r) => (answer = r)) : undefined);
    t.chat.start();
    await t.open();
    t.chat.leave();
    const other = t.make(8);
    other.start();
    await t.open();
    answer({ status: 200, body: poll([user(1, "do terminal 7")]) });
    await flush();
    expect(t.chat.getSnapshot().model.items).toEqual([]);
    expect(other.getSnapshot().model.items.map((i) => i.text)).toEqual(["oi", undefined]);
    other.leave();
  });

  it("conexão caiu: reconecta, observa de novo e lê na hora", async () => {
    const t = setup();
    t.chat.start();
    const first = await t.open();
    first.onclose?.();
    expect(t.chat.getSnapshot().conn).toBe("connecting");
    await t.clock.advance(600);
    const reads = t.count("/api/phone/chat/poll");
    const second = await t.open();
    expect(second).not.toBe(first);
    expect(second.ops("watch")).toHaveLength(1);
    expect(t.count("/api/phone/chat/poll")).toBe(reads + 1);
  });

  it("PC desligado: avisa, continua tentando e volta sozinho", async () => {
    const t = setup();
    t.pc.off = true;
    t.chat.start();
    await flush();
    expect(t.chat.getSnapshot()).toMatchObject({ conn: "offline", decision: "wait" });
    t.pc.off = false;
    await t.clock.advance(3100);
    await t.open();
    expect(t.chat.getSnapshot()).toMatchObject({ conn: "open", decision: "native" });
  });

  it("401 sem senha guardada: para de pedir e diz o que fazer; Tentar agora volta", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    t.pc.valid = "outro";
    await t.clock.advance(2100);
    expect(t.chat.getSnapshot().conn).toBe("auth");
    expect(t.chat.getSnapshot().message).toMatch(/QR code/);
    const n = t.count("/api/phone/chat/poll");
    await t.clock.advance(15_000);
    expect(t.count("/api/phone/chat/poll")).toBe(n);
    t.pc.valid = "c1";
    t.chat.retryConnection();
    await t.open();
    expect(t.chat.getSnapshot().conn).toBe("auth"); // o aparelho esqueceu a sessão recusada: precisa de outra
  });

  it("401 com senha: entra uma vez só, mesmo com vários pedidos recusados juntos, e segue", async () => {
    const t = setup({ password: "segredo-falso" });
    t.chat.start();
    await t.open();
    t.pc.valid = "outro";
    write(t, "mensagem");
    expect(t.chat.send()).toBeNull();
    await t.clock.advance(2100);
    expect(t.pc.logins).toBe(1);
    expect([...t.pc.typed.values()]).toEqual(["mensagem"]);
    expect(t.chat.getSnapshot().conn).toBe("open");
  });
});

describe("envio", () => {
  it("sai do campo, chega ao PC uma vez, e a fila é gravada antes de o rascunho sair", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    write(t, "  rode os testes\n");
    expect(t.chat.send()).toBeNull();
    expect(t.drafts.get(7).text).toBe("");
    expect(t.chat.send()).toBeNull(); // segundo toque: nada no campo
    await flush();
    expect(t.messages()).toHaveLength(1);
    expect(t.messages()[0]!.body).toMatchObject({ pane_id: 7, text: "  rode os testes", kind: "" });
    expect(states(t)).toEqual(["  rode os testes:delivered"]);
    // gravada antes de o rascunho sair
    await t.writer.flush();
    expect(t.kv.log.lastIndexOf("drafts")).toBeGreaterThan(t.kv.log.indexOf("out"));
  });

  it("ditado vai com o aviso de voz do PC", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    write(t, "ditado", true);
    t.chat.send();
    await flush();
    expect(t.messages()[0]!.body.text).toBe("[voz]\nditado");
  });

  it("resposta perdida: repete com o mesmo id e o PC digita uma vez só", async () => {
    const t = setup();
    let lost = 0;
    t.pc.on["/api/phone/message"] = (c) => {
      if (lost++) return undefined;
      t.pc.typed.set(String(c.body.id), String(c.body.text)); // digitou, mas a resposta não voltou
      return new TypeError("rede");
    };
    t.chat.start();
    await t.open();
    write(t, "uma vez");
    t.chat.send();
    await t.clock.advance(2500);
    expect(new Set(t.messages().map((c) => c.body.id)).size).toBe(1);
    expect(t.messages()).toHaveLength(2);
    expect(t.pc.typed.size).toBe(1);
    expect(states(t)).toEqual(["uma vez:delivered"]);
  });

  it("sem conexão: vira Não enviada, com o texto guardado; Tentar de novo entrega", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open();
    t.pc.off = true;
    ws.onclose?.();
    write(t, "guarda");
    t.chat.send();
    await t.clock.advance(60_000);
    expect(states(t)).toEqual(["guarda:failed"]);
    expect(t.pc.typed.size).toBe(0);
    t.pc.off = false;
    await t.clock.advance(3100);
    await t.open();
    t.chat.retry(t.outbox.list(7)[0]!.id);
    await flush();
    expect([...t.pc.typed.values()]).toEqual(["guarda"]);
  });

  it("segundo plano no meio do envio: a repetição só sai depois de voltar e conferir a tela", async () => {
    const t = setup();
    let n = 0;
    t.pc.on["/api/phone/message"] = () => (n++ ? undefined : new TypeError("rede"));
    t.chat.start();
    await t.open();
    write(t, "volto já");
    t.chat.send();
    await flush();
    t.chat.pause();
    await t.clock.advance(2100);
    expect(t.messages()).toHaveLength(1);
    t.chat.start();
    await t.open();
    await t.clock.advance(4100);
    expect([...t.pc.typed.values()]).toEqual(["volto já"]);
  });

  it("enviou e voltou para a lista: a mensagem termina de sair, e só então o socket fecha", async () => {
    const t = setup();
    let n = 0;
    t.pc.on["/api/phone/message"] = () => (n++ ? undefined : new TypeError("rede"));
    t.chat.start();
    const ws = await t.open();
    write(t, "x ".repeat(600)); // longa: dois pedidos
    t.chat.send();
    t.chat.leave();
    await flush();
    expect(ws.closed).toBe(false);
    const reads = t.count("/api/phone/chat/poll");
    await t.clock.advance(2100);
    expect(t.pc.typed.size).toBe(1);
    expect(t.outbox.list(7)[0]!.state).toBe("delivered");
    expect(ws.closed).toBe(true);
    expect(t.clock.items.size).toBe(0);
    expect(t.count("/api/phone/chat/poll")).toBe(reads);
  });

  it("voltou à tela com o envio em andamento: segue no mesmo socket", async () => {
    const t = setup();
    let n = 0;
    t.pc.on["/api/phone/message"] = () => (n++ ? undefined : new TypeError("rede"));
    t.chat.start();
    const ws = await t.open();
    write(t, "x");
    t.chat.send();
    t.chat.leave();
    await flush();
    t.chat.start();
    await t.clock.advance(2100);
    expect(t.pc.typed.size).toBe(1);
    expect(ws.closed).toBe(false);
    expect(t.sockets).toHaveLength(1);
  });

  it("fora da tela há tempo demais: o socket fecha mesmo com o envio sem resposta, e o texto fica guardado", async () => {
    const t = setup();
    let end: (e: Error) => void = () => undefined;
    t.pc.on["/api/phone/message"] = () => new Promise((_, reject) => (end = reject)); // o PC não responde
    t.chat.start();
    const ws = await t.open();
    write(t, "x");
    t.chat.send();
    await flush();
    t.chat.leave();
    await t.clock.advance(LINGER_MS);
    expect(ws.closed).toBe(true);
    end(new TypeError("rede"));
    await t.clock.advance(2100);
    expect(t.messages()).toHaveLength(1);
    expect(t.outbox.list(7)[0]).toMatchObject({ state: "failed", error: LEFT, edit: "x" });
  });

  it("parado fora da tela, um envio falha com o motivo em vez de ir", async () => {
    const t = setup();
    t.chat.start();
    await t.open();
    t.chat.leave();
    write(t, "y");
    t.chat.send();
    await flush();
    expect(t.messages()).toHaveLength(0);
    expect(t.outbox.list(7)[0]).toMatchObject({ state: "failed", error: LEFT, edit: "y" });
  });

  it("Editar devolve o texto ao campo, depois do que já estava escrito", async () => {
    const t = setup();
    t.pc.on["/api/phone/message"] = () => ({ status: 410, body: { error: "Este terminal não está mais aberto no PC." } });
    t.chat.start();
    await t.open();
    write(t, "volta");
    t.chat.send();
    await flush();
    write(t, "novo");
    expect(t.chat.edit(t.outbox.list(7)[0]!.id)).toBe(true);
    expect(t.drafts.get(7).text).toBe("novo\nvolta");
    expect(t.outbox.list(7)).toEqual([]);
  });

  it("PC antigo, sem a rota: cola e manda o Enter pelo WebSocket", async () => {
    const t = setup();
    t.pc.on["/api/phone/message"] = () => ({ status: 404 });
    t.chat.start();
    const ws = await t.open();
    write(t, "antigo");
    t.chat.send();
    await t.clock.advance(1000);
    expect(ws.ops("paste")).toEqual([{ op: "paste", pane_id: 7, data: "antigo" }]);
    expect(ws.ops("send")).toEqual([{ op: "send", pane_id: 7, data: "\r" }]);
  });

  it("somente leitura e agente fechado não enviam", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open();
    write(t, "x");
    ws.receive({ ev: "status", state: "up", read_only: true });
    expect(t.chat.send()).toBe(READ_ONLY);
    ws.receive({ ev: "status", state: "up", read_only: false });
    ws.receive({ ev: "pane_agents", agents: { "99": "claude" }, admin: [] });
    expect(t.chat.send()).toBe(NO_AGENT);
    expect(t.drafts.get(7).text).toBe("x");
    expect(t.messages()).toHaveLength(0);
  });
});

describe("pedido de permissão", () => {
  it("responde uma vez, com o id do pedido", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open(permission("p1"));
    expect(t.chat.getSnapshot().permission?.body).toBe("npm test");
    expect(t.chat.answer("allow", "p1")).toBe(false); // cartão recém-chegado
    await t.clock.advance(700);
    expect(t.chat.getSnapshot().canAnswer).toBe(true);
    expect(t.chat.answer("allow", "p1")).toBe(true);
    expect(t.chat.answer("deny", "p1")).toBe(false);
    expect(ws.ops("menu_pick")).toEqual([{ op: "menu_pick", pane_id: 7, kind: "allow", id: "p1", data: "" }]);
    ws.receive({ ev: "menu_pick", pane_id: 7, ok: true, id: "p1", done: true });
    expect(t.chat.getSnapshot().perm.phase).toBe("sent");
    expect(t.chat.answer("allow", "p1")).toBe(false);
  });

  it("o pedido mudou de id entre o desenho e o toque: nada é respondido", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open(permission("p1"));
    await t.clock.advance(700);
    ws.receive({ ev: "agent_menu", pane_id: 7, menu: permission("p2") });
    expect(t.chat.answer("allow", "p1")).toBe(false);
    expect(t.chat.answer("allow", "p2")).toBe(false); // ainda nos 600 ms
    expect(ws.ops("menu_pick")).toEqual([]);
    await t.clock.advance(700);
    expect(t.chat.answer("deny", "p2")).toBe(true);
    // resposta atrasada do pedido anterior não mexe neste
    ws.receive({ ev: "menu_pick", pane_id: 7, ok: true, id: "p1", done: true });
    expect(t.chat.getSnapshot().perm).toMatchObject({ id: "p2", phase: "sending" });
  });

  it("mensagem com o pedido aberto não vai ao terminal, e o texto continua no campo", async () => {
    const t = setup();
    t.chat.start();
    await t.open(permission("p1"));
    write(t, "sim");
    expect(t.chat.send()).toBe(ASK_PERMISSION);
    await flush();
    expect(t.drafts.get(7).text).toBe("sim");
    expect(t.messages()).toHaveLength(0);
  });

  it("o pedido abriu entre duas tentativas, ou antes de Tentar de novo: a mensagem também não vai", async () => {
    const t = setup();
    t.pc.on["/api/phone/message"] = () => new TypeError("rede");
    t.chat.start();
    const ws = await t.open();
    write(t, "x");
    t.chat.send();
    await flush();
    ws.receive({ ev: "agent_menu", pane_id: 7, menu: permission("p1") });
    await t.clock.advance(2100);
    expect(t.messages()).toHaveLength(1);
    expect(t.outbox.list(7)[0]).toMatchObject({ state: "failed", error: ASK_PERMISSION });
    t.chat.retry(t.outbox.list(7)[0]!.id);
    await flush();
    expect(t.messages()).toHaveLength(1);
  });

  it("logo depois de abrir, espera o PC dizer se há pedido na tela", async () => {
    const t = setup();
    t.chat.start();
    await flush();
    write(t, "x");
    expect(t.chat.send()).toBeNull();
    await flush();
    expect(t.messages()).toHaveLength(0);
    await t.open(permission("p1"));
    expect(t.messages()).toHaveLength(0);
    expect(t.outbox.list(7)[0]).toMatchObject({ state: "failed", error: ASK_PERMISSION });
  });

  it("caiu com a resposta a caminho: libera para conferir; se já foi respondido, trava", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open(permission("p1"));
    await t.clock.advance(700);
    t.chat.answer("allow", "p1");
    ws.onclose?.();
    expect(t.chat.getSnapshot().perm.phase).toBe("ready");
    expect(t.chat.getSnapshot().canAnswer).toBe(false); // sem conexão
    await t.clock.advance(600);
    await t.open(permission("p1", { answered: true }));
    expect(t.chat.getSnapshot().canAnswer).toBe(false);
    expect(t.chat.answer("allow", "p1")).toBe(false);
  });

  it("o PC não respondeu em 8 s: libera e confere a conexão", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open(permission("p1"));
    await t.clock.advance(700);
    t.chat.answer("allow", "p1");
    const lists = ws.ops("list").length;
    await t.clock.advance(8000);
    expect(t.chat.getSnapshot().perm).toMatchObject({ phase: "ready", note: expect.stringMatching(/não respondeu/) });
    expect(ws.ops("list").length).toBeGreaterThan(lists);
  });

  it("pedido não reconhecido e menu comum: sem botões, aviso com atalho, e nada é enviado", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open(permission("p1", { perm: { safe: false, allow: -1, deny: -1 } }));
    expect(t.chat.getSnapshot()).toMatchObject({ permission: null, needsPage: true, blocked: ASK_PERMISSION });
    ws.receive({ ev: "agent_menu", pane_id: 7, menu: { kind: "menu", title: "Modelo", options: [{ label: "Opus" }], selected: 0 } });
    expect(t.chat.getSnapshot()).toMatchObject({ needsPage: true, blocked: ASK_CHOICE });
  });

  it("Codex (sem detector): o pedido na tela também segura a mensagem", async () => {
    const t = setup({ agent: "codex" });
    t.chat.start();
    const ws = await t.open();
    write(t, "x");
    ws.receive({ ev: "screen", pane_id: 7, text: "Would you like to run the following command?" });
    expect(t.chat.send()).toBe(ASK_CHOICE);
    ws.receive({ ev: "screen", pane_id: 7, text: "pronto" });
    expect(t.chat.send()).toBeNull();
  });
});

describe("parar o agente", () => {
  it("manda um Esc só com o agente trabalhando, e não aceita o segundo toque logo depois", async () => {
    const t = setup();
    t.chat.start();
    const ws = await t.open();
    expect(t.chat.stopAgent()).toBe(false); // parado
    t.pc.poll = poll([user(1, "oi")], { phase: "busy", rev: 9 });
    await t.clock.advance(2100);
    expect(t.chat.getSnapshot().canStop).toBe(true);
    expect(t.chat.stopAgent()).toBe(true);
    expect(t.chat.stopAgent()).toBe(false);
    expect(ws.ops("send")).toEqual([{ op: "send", pane_id: 7, data: "\x1b" }]);
    await t.clock.advance(STOP_LOCK_MS);
    expect(t.chat.getSnapshot().canStop).toBe(true);
  });

  it("com um pedido aberto não: o Esc o recusaria", async () => {
    const t = setup();
    t.pc.poll = poll([user(1, "oi")], { phase: "busy" });
    t.chat.start();
    const ws = await t.open(permission("p1"));
    expect(t.chat.stopAgent()).toBe(false);
    expect(ws.ops("send")).toEqual([]);
  });

  it("OpenCode: Esc duas vezes", async () => {
    const t = setup({ agent: "opencode" });
    t.pc.poll = poll([user(1, "oi")], { phase: "busy", agent: "opencode" });
    t.chat.start();
    const ws = await t.open();
    expect(t.chat.stopAgent()).toBe(true);
    await t.clock.advance(200);
    expect(ws.ops("send")).toHaveLength(2);
  });
});

it("o relógio falso começa em T0", () => expect(setup().clock.t).toBe(T0));

describe("escondida atrás do Terminal", () => {
  it("um envio em curso termina antes de dormir, e a volta abre de novo", async () => {
    const t = setup();
    let deliver: (v: undefined) => void = () => undefined;
    t.pc.on["/api/phone/message"] = () => new Promise<undefined>((r) => (deliver = r));
    t.chat.start();
    const first = await t.open();
    write(t, "rode os testes");
    expect(t.chat.send()).toBeNull();
    await t.clock.advance(100);
    t.chat.hide();
    expect(first.closed).toBe(false);
    delete t.pc.on["/api/phone/message"];
    deliver(undefined);
    await t.clock.advance(100);
    expect([...t.pc.typed.values()]).toEqual(["rode os testes"]);
    expect(first.closed).toBe(true);
    t.chat.start();
    const second = await t.open();
    expect(second).not.toBe(first);
    expect(t.chat.getSnapshot().model.items).toHaveLength(2);
    t.chat.leave();
  });

  it("\"Tentar de novo\" não espera a leitura pendurada", async () => {
    const t = setup();
    t.pc.on["/api/phone/chat/poll"] = () => new Promise<undefined>(() => undefined);
    t.chat.start();
    await t.open();
    expect(t.chat.getSnapshot().model.state).toBe("");
    delete t.pc.on["/api/phone/chat/poll"];
    t.chat.retryConnection();
    await flush();
    expect(t.chat.getSnapshot().model.state).toBe("ok");
    t.chat.leave();
  });
});

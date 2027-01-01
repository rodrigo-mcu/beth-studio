import { mergeServers, parsePcList, type OwnServer, type PcServer } from "../servers";

const SHA = `SHA256:${"a".repeat(43)}`;
const pc = (over: Partial<PcServer> = {}): PcServer => ({ nome: "web", endereco: "web.exemplo.com", porta: 22, usuario: "deploy", ...over });
const own = (over: Partial<OwnServer> = {}): OwnServer => ({ id: "m1", nome: "meu web", endereco: "web.exemplo.com", porta: 22, usuario: "deploy", ...over });

describe("resposta do PC", () => {
  it("lê o contrato e joga fora o que não faz parte dele", () => {
    const got = parsePcList({
      versao: 1,
      servidores: [
        { ...pc({ grupo: "Produção", cor: "#2B6CB0", nao_suportado: true }), impressoes: [{ tipo: "ssh-ed25519", sha256: SHA, linha: "x" }, { sha256: "SHA256:curta" }, null], senha: "segredo", key_path: "/x/id" },
        pc({ endereco: "b.exemplo.com", nome: "", usuario: undefined, cor: "azul" }),
      ],
    });
    expect(got).toEqual([
      { ...pc({ grupo: "Produção", cor: "#2B6CB0", nao_suportado: true }), impressoes: [{ tipo: "ssh-ed25519", sha256: SHA }] },
      { nome: "b.exemplo.com", endereco: "b.exemplo.com", porta: 22, usuario: "" },
    ]);
  });

  it("pula entradas que não servem para conectar", () => {
    const bad = [null, 7, pc({ endereco: "" }), pc({ endereco: "a b" }), pc({ endereco: "root:s@a.b" }), pc({ porta: 0 }), pc({ porta: 70000 }), { ...pc(), porta: "22" }];
    expect(parsePcList({ versao: 1, servidores: bad })).toEqual([]);
  });

  it("outro formato não é adivinhado", () => {
    expect(parsePcList({ versao: 2, servidores: [pc()] })).toBe("newer");
    for (const x of [null, "x", [], {}, { versao: 1 }, { servidores: [] }]) expect(parsePcList(x)).toBeNull();
  });
});

describe("junção", () => {
  it("o do celular vence, sem repetir, e ganha só a impressão que o PC conhece", () => {
    const k = [{ tipo: "ssh-ed25519", sha256: SHA }];
    const got = mergeServers([own()], [pc({ endereco: "WEB.exemplo.com.", impressoes: k, cor: "#000000" }), pc({ usuario: "root" })]);
    expect(got).toEqual([
      { ...own(), origem: "celular", tambemNoPc: true, impressoes: k },
      { ...pc({ usuario: "root" }), id: "pc:root@web.exemplo.com 22", origem: "pc" },
    ]);
  });

  it("sem usuário vale o endereço; outra porta é outro servidor", () => {
    expect(mergeServers([own()], [pc({ usuario: "" })])).toHaveLength(1);
    expect(mergeServers([own()], [pc({ porta: 2222 })])).toHaveLength(2);
  });

  it("repetidos do PC aparecem uma vez", () => {
    expect(mergeServers([], [pc(), pc({ nome: "cópia" })]).map((s) => s.nome)).toEqual(["web"]);
  });

  it("o que saiu do PC some; os do celular ficam, sem mudar a lista recebida", () => {
    const mine = [own({ id: "m2", endereco: "casa.exemplo.com" })];
    const before = JSON.stringify(mine);
    expect(mergeServers(mine, [pc()])).toHaveLength(2);
    expect(mergeServers(mine, [])).toEqual([{ ...mine[0], origem: "celular" }]);
    expect(JSON.stringify(mine)).toBe(before);
  });
});

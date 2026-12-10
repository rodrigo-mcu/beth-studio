import { parsePairLink } from "../pairLink";

const TOK = "Abc_def-0123456789xyzABCDEFGHIJKLMNOPQRSTU"; // 43 letras, como o Studio gera

describe("parsePairLink", () => {
  it("lê o link do app (bethstudio://pair)", () => {
    expect(parsePairLink(`bethstudio://pair?domain=phone.bethstudio.dev&token=${TOK}`)).toEqual({ ok: true, host: "phone.bethstudio.dev", token: TOK });
  });

  it("aceita a ordem trocada, espaço em volta e domínio com porta e maiúsculas", () => {
    expect(parsePairLink(`  bethstudio://pair?token=${TOK}&domain=Beth.Exemplo.com.br:8443 \n`)).toEqual({
      ok: true,
      host: "beth.exemplo.com.br:8443",
      token: TOK,
    });
  });

  it("aceita o domínio codificado na query (como o Go escreve)", () => {
    expect(parsePairLink(`bethstudio://pair?domain=beth.exemplo.com%3A8443&token=${TOK}`)).toMatchObject({ ok: true, host: "beth.exemplo.com:8443" });
  });

  it("lê o link do navegador (https://domínio/#pair=)", () => {
    expect(parsePairLink(`https://phone.bethstudio.dev/#pair=${TOK}`)).toEqual({ ok: true, host: "phone.bethstudio.dev", token: TOK });
    expect(parsePairLink(`https://phone.bethstudio.dev#pair=${TOK}`)).toMatchObject({ ok: true });
  });

  it("recusa http, IP e esquema no domínio", () => {
    expect(parsePairLink(`http://phone.bethstudio.dev/#pair=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=192.168.0.10&token=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=http://beth.exemplo.com&token=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=javascript:alert(1)&token=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=localhost&token=${TOK}`)).toMatchObject({ ok: false });
  });

  it("recusa domínio com caminho, usuário ou espaço (não deixa trocar de site)", () => {
    expect(parsePairLink(`bethstudio://pair?domain=beth.exemplo.com/x&token=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=ana@mal.com&token=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`https://ana@mal.exemplo.com/#pair=${TOK}`)).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=beth%20exemplo.com&token=${TOK}`)).toMatchObject({ ok: false });
  });

  it("recusa token ausente, curto ou com letras fora do formato", () => {
    expect(parsePairLink("bethstudio://pair?domain=beth.exemplo.com")).toMatchObject({ ok: false });
    expect(parsePairLink("bethstudio://pair?domain=beth.exemplo.com&token=curto")).toMatchObject({ ok: false });
    expect(parsePairLink(`bethstudio://pair?domain=beth.exemplo.com&token=${TOK}%22%3E`)).toMatchObject({ ok: false });
    expect(parsePairLink("https://beth.exemplo.com/#pair=")).toMatchObject({ ok: false });
  });

  it("recusa QR que não é do Beth Studio", () => {
    for (const s of ["", "olá", "https://google.com", "https://beth.exemplo.com/?pair=" + TOK, "otpauth://totp/x?secret=ABC", "bethstudio://link?domain=x.com", "WIFI:S:casa;T:WPA;P:123;;"]) {
      const r = parsePairLink(s);
      expect(r.ok).toBe(false);
    }
  });

  it("nunca aceita senha no lugar do token", () => {
    expect(parsePairLink("bethstudio://pair?domain=beth.exemplo.com&password=segredo123")).toMatchObject({ ok: false });
  });
});

# Servidores SSH do PC no celular: API v1

`phone_ssh.go`. O celular não abre, edita, testa nem navega arquivos por SSH neste PC: `phone_gate.go` só serve
rotas listadas e `phoneOpAllowed` não tem `spawn_tool`. Esta lista, só de leitura, é a única exceção.

| Rota | Quem | Função |
| --- | --- | --- |
| `GET /api/phone/ssh/servidores` | sessão do celular | a lista, com `Cache-Control: no-store` |
| `GET`/`POST /api/phone/ssh` | só no PC | `{ligado, servidores}` (quantos iriam); `POST {ligado}` |

```json
{
  "versao": 1,
  "servidores": [
    {
      "nome": "web-1", "endereco": "web1.exemplo.com", "porta": 22, "usuario": "deploy",
      "grupo": "Produção", "cor": "#2b6cb0",
      "impressoes": [{ "tipo": "ssh-ed25519", "sha256": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" }]
    },
    { "nome": "banco", "endereco": "10.0.0.5", "porta": 22, "usuario": "", "nao_suportado": true }
  ]
}
```

- `usuario` vazio: o app pergunta. `grupo`, `cor`, `impressoes` e `nao_suportado` podem faltar.
- `impressoes`: chaves que a pessoa já aceitou neste PC para aquele endereço e porta. Não é prova para aceitar sozinho.
- `nao_suportado`: o servidor exige salto (`ProxyJump` ou `ProxyCommand` no `~/.ssh/config`) ou é um IPv6 preso a uma
  interface deste PC. O motivo não vai. `Include` e `Match` do arquivo não são lidos.
- Recusas: 401 sem sessão ou celular revogado; 403 `{codigo: "desligado"}`; 500 `{codigo: "leitura"}`; 404 num Studio
  antigo. No 401 e no `desligado` o app apaga a cópia dele.
- Campo opcional novo não muda a `versao`. Mudança de sentido muda.

## O que nunca sai

Senha, frase secreta, chave, caminho da chave, tipo de login, etiqueta, notas, pasta inicial, datas e o id interno. A
resposta é montada campo a campo e o cofre nem é aberto. Campo novo em `SSHSavedHost` faz
`TestPhoneSSHEveryFieldIsDecided` falhar até alguém decidir.

Segredo posto no campo errado:

- endereço `ssh://usuario:senha@host:porta`: ficam usuário, host e porta. O que não dá para separar com certeza
  (`host:algo`, barra no meio) tira o servidor da lista;
- usuário `nome:senha`: fica `nome`. Com formato de token: vazio;
- nome ou grupo com `usuario:senha@`, `senha=…`, chave, caminho de chave ou comando `ssh -…`: não vai nem um pedaço, e o
  nome vira o endereço.

Limite: uma senha escrita sozinha no nome ("Banco abc123") não tem como ser reconhecida.

## Por que ligada por padrão

O pedido é que os servidores "já apareçam prontos". O celular conectado já digita nos terminais deste PC, o que é mais
do que ler esta lista, e nenhuma credencial vai junto. A chave fica aberta em Configurações > Celular, com a contagem e
o que é enviado. Contra: a cópia fica no celular até ele falar com o PC de novo.

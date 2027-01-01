# Conversa com IA no celular: API v1

Rotas do Studio do PC usadas pelo app (`phone_ia.go`; motor em `internal/iachat`). Todas exigem a sessão do
celular. Fora do `GET`, o pedido leva `Origin: https://<domínio>` e `Content-Type: application/json`.

| Rota | Função |
| --- | --- |
| `GET /api/phone/ia/catalogo` | `versao`, `ligado`, provedores e modelos que podem ser usados, preços com data, consentimento deste aparelho, gasto e limite do mês, `indisponiveis` (têm chave que não serve, ou o PC bloqueou) com o motivo, `aceitos` (nomes de quem serve com chave) |
| `POST /api/phone/ia/consentimento` | `{provedor, aceito, versao}`; `versao` é o `consentimento_versao` **do provedor** no catálogo (1 se ausente) |
| `GET /api/phone/ia/conversas?antes=<atualizada>` | `{conversas, mais, apagadas}`, 50 por vez, a mais nova primeiro |
| `GET /api/phone/ia/conversas/{id}?tenho=<marca>` | a conversa com `marca`, ou `{igual: true}` |
| `PATCH /api/phone/ia/conversas/{id}` | `{titulo}` |
| `DELETE /api/phone/ia/conversas/{id}` | apaga do PC e para a resposta |
| `POST /api/phone/ia/conversas/{id}/mensagens` | `{id, revisao, texto, provedor, modelo}` ou, para gerar de novo, `{id, revisao, refazer, provedor, modelo}` → `{resposta_id, revisao, titulo}` |
| `GET /api/phone/ia/respostas/{id}/eventos?depois=N` | próximos eventos; espera até 20 s |
| `POST /api/phone/ia/respostas/{id}/parar` | para a resposta |

- O `id` da conversa e o do envio nascem no celular (`[A-Za-z0-9_-]{8,64}`). Repetir o envio com o mesmo `id`
  devolve a mesma resposta; com outro conteúdo, 409 `id_usado`. A resposta traz o `envio` que a pediu.
- `revisao` 0 cria a conversa. Valor velho: 409 `revisao`.
- Evento: `{n, tipo: "texto", texto}` ou `{n, tipo: "fim", resposta}`. `reinicio: true` diz que a numeração não
  vale mais: troque o texto por `resposta` e continue de `ultimo`.
- Situação: `aceita → chamando → recebendo → pronta | parada | falhou | interrompida`.
- Erro: `{error, codigo}`. Códigos: `desligado`, `provedor`, `modelo`, `consentimento`, `consentimento_versao`,
  `limite` (402, com `gasto` e `maximo_usd`), `ocupada`, `muitas`, `revisao`, `id_usado`, `texto_grande`,
  `conversa_longa`, `apagada` (410), `nao_encontrada`, `disco`, `gasto_ilegivel`, `login`, `pedido`.
- Consentimento: a versão 2 obriga a mostrar os `avisos` do provedor (país, treino, idade). O app que só conhece a 1
  recebe 409 `consentimento_versao` ao aceitar. O que já foi aceito de Anthropic e OpenAI (versão 1) continua valendo.
- 404 sem `codigo` no catálogo: Studio antigo.
- No PC: `GET`/`POST /api/ia-chat` (`{ligado, limite_usd, liberados}`) e `POST /api/ia-chat/apagar`.

## Arquivos em `<dados>/conversas-ia/`

`c-<id>.json` (uma conversa), `gasto.json` (gasto por mês e reservas), `config.json`, `consentimentos.json` e
`apagadas.json` (só os ids). Nada disso entra nas cópias das configurações. Sem cifra própria.

## Gasto

Antes de chamar, o PC reserva o máximo que o pedido pode custar: um token por byte do histórico, 1.000 de folga e mais 16.000
tokens de saída. Gasto do mês + reservas + este máximo acima do limite: recusa. No fim vale o que o provedor
informou. Sem essa informação: conexão cortada, erro do servidor ou Studio fechado no meio contam a reserva
inteira; **Parar** conta uma estimativa por cima (400 tokens por segundo). É estimativa; quem manda é a fatura.

Repete sozinho só o que não pode ter sido cobrado: conexão que não abriu (até 2 vezes) e 429 com `Retry-After`
de até 30 s (1 vez).

## Modelos, preços e credenciais

Provedores, termos, preços e chaves: [phone-ia-provedores.md](phone-ia-provedores.md).

Lista fixa em `internal/iachat/catalog.go`, com a data da conferência (`PricesCheckedAt`) e as páginas usadas.
Para mudar: conferir na documentação oficial, trocar a data e rodar os testes. Endereço e modelo não são
configuráveis. Cada provedor aceita só o formato de chave dele, e só a do cofre: variável de
ambiente, login do Claude (`sk-ant-oat…`) e token do ChatGPT são recusados antes de qualquer chamada.

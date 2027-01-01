// Package bethssh é o núcleo SSH do app do celular, feito para o gomobile.
//
// Regras da fronteira com o Swift (e, no futuro, com o Kotlin):
//
//   - Só atravessam números, string, bool, []byte, ponteiros para struct e interfaces.
//   - O Go nunca espera dentro de uma função do app: uma pergunta (chave do
//     servidor, senha, assinatura) chega como um pedido e a resposta volta por
//     um método desse pedido. Assim, fechar a sessão sempre funciona, mesmo com
//     um Face ID ou uma caixa de diálogo aberta.
//   - Um []byte que atravessa a fronteira só vale durante a chamada: quem o
//     guarda copia antes. Este pacote faz isso com tudo o que recebe.
//   - As mensagens de erro são técnicas e em inglês; o app escolhe o texto pelo
//     código (Result.Code). Nenhuma leva senha, chave, comando ou saída.
package bethssh

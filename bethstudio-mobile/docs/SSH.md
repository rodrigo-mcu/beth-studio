# Cliente SSH no app (etapa 0: prova técnica, 2027-01-01)

Resultado: **a arquitetura funciona**. O núcleo em Go passa pelo `gomobile` no Xcode 27.2, conversa com um
OpenSSH de verdade com a chave no Secure Enclave (provado no Mac) e o app inteiro compila e liga para iPhone
com ele e o SwiftTerm. Falta o que só um iPhone mostra (seção "Só no aparelho"). O plano B (`russh`) não foi
preciso e não foi testado.

O app atual não muda: o módulo está fora do build normal.

## Peças

```
modules/beth-ssh/go/            núcleo (x/crypto/ssh) e testes com servidor falso em processo
modules/beth-ssh/ios/           SshConnection (ponte), KeyVault (Keychain e Enclave), BethTerminalView (SwiftTerm), módulo Expo
modules/beth-ssh/ios/SwiftTerm/ podspec do SwiftTerm; as fontes vêm do script
modules/beth-ssh/scripts/build-core.sh   gera o xcframework e traz o SwiftTerm no commit travado (fora do Git)
modules/beth-ssh/prova/         prova no Mac: sshd próprio em 127.0.0.1 + Secure Enclave do Mac
scripts/ios-ssh-prova.sh        app inteiro para aparelho, sem assinatura, com e sem SSH
src/ssh/                        servidores que vêm do PC: leitura, guarda local e junção
app/ssh-dev.tsx, src/ui/SshDev.tsx   tela de desenvolvimento (bethstudio://ssh-dev)
```

Os bytes do terminal vão do Go ao SwiftTerm na thread do Go, sem passar pelo JavaScript. Senha, 2FA e chave do
servidor são perguntados em caixas nativas: o JavaScript só vê servidor, porta, usuário, comando e o estado.

**Desligado por padrão, com três travas:** `package.json` › `expo.autolinking.exclude` tira o módulo do build;
sem o módulo a rota volta à tela inicial; e mesmo com ele a tela só abre se o `Info.plist` tiver
`BethSshDevScreen`, que só o script de prova põe. `modules/beth-ssh/__tests__/off.test.ts` confere. O que entra
no app normal é só o JavaScript da tela, que não abre.

### Regras da fronteira Go e Swift

- O Go nunca espera dentro de uma função do Swift. Pergunta vai por `On...` e volta por `Reply`/`Accept`/`Cancel`
  do próprio pedido: fechar funciona mesmo com o Face ID aberto.
- `[]byte` só vale durante a chamada (o `gomobile` passa o ponteiro sem copiar). Quem guarda, copia.
- A saída para com 512 KB sem `Ack`: a tela lenta segura o servidor, e a memória não cresce.
- O Go segura o `SshConnection` e ele segura a sessão. O laço se desfaz em `onClose`, que sempre chega.
- Chave do servidor trocada: recusa sempre, qualquer que seja a resposta do app. A senha não sai antes de a chave
  ser aceita. Um servidor que só tem outro tipo de chave também conta como "mudou".
- O Face ID só é pedido se o servidor aceitar a chave pública.

## Servidores que vêm do PC

O app busca em `GET /api/phone/ssh/servidores` os servidores já salvos no Beth Studio do PC. Contrato e regras do que
sai do PC: `bethstudio-web/docs/phone-ssh-api.md`. Nenhuma senha, chave, caminho de chave ou comando vem junto.

- `src/ssh/servers.ts` lê a resposta campo a campo e junta com os servidores do celular. O do celular vence e nunca é
  mudado nem apagado pelo PC. O mesmo servidor (endereço, porta e usuário) aparece uma vez. O que sai do PC some.
- `src/ssh/pcServers.ts` guarda a última lista por PC, sem cifra própria, para abrir sem rede. Ela é apagada quando a
  opção é desligada no PC, o celular é revogado ou se troca de servidor.
- **A impressão digital do PC só serve para comparar na tela** ("igual à que o seu PC conhece"). Não a ponha em
  `Config.KnownHosts` nem aceite a chave sozinho por causa dela: quem aceita é a pessoa.
- `nao_suportado`: o servidor pede algo que o app não faz (um salto). Mostre, mas não tente conectar.
- Hoje só a tela de desenvolvimento mostra a lista; tocar preenche os campos.

Falta para a etapa 1: o cadastro de servidores do próprio celular (passe-o a `mergeServers`), a tela definitiva, a
credencial de cada servidor no cofre do aparelho e a impressão do PC na caixa nativa de confirmação. O PC não manda
um id: a credencial fica ligada a endereço, porta e usuário, e mudar um deles no PC pede a credencial de novo.

## Medidas

| O quê | Resultado |
| --- | --- |
| `gomobile bind` (Go 1.27.4, Xcode 27.2) | funciona sem correção; 13 s |
| Arquiteturas | aparelho arm64; simulador arm64 e x86_64; mínimo iOS 16.4; biblioteca estática (6,2 MB no aparelho) |
| Bitcode | nenhum no app final |
| Avisos | um, de nulabilidade num cabeçalho gerado pelo `gomobile`; sem efeito |
| App para aparelho, Release, sem assinatura | compila e liga, com e sem SSH |
| Executável sem símbolos | 10,74 MB → 17,97 MB: **+7,2 MB** (+3,0 MB comprimido). Inclui Go, SwiftTerm e o módulo |
| Vazão do núcleo sozinho (servidor falso, M4) | 2,5 GB/s; tecla ida e volta 20 µs |
| 200 MB de um sshd real até o parser do SwiftTerm (M4) | 67 MB/s, igual sem o parser: o limite é o PTY do servidor |
| Memória no Mac (processo de prova) | 4,4 MB ao abrir; 20 MB depois de 400 MB de saída; 38,5 MB com 3 sessões de 5.000 linhas |
| 400 conexões abertas e fechadas | 38,9 MB na 200ª, 39,0 MB na 400ª: sem vazamento visível |

A memória e a vazão são do Mac. O desenho na tela não foi medido: não há simulador instalado no Mac.

`go test -race`: passa, 95,9% das linhas, 6 rodadas seguidas. Cobre chave trocada, queda, rede que some, servidor
mudo, saída enorme, tela que não desenha, cancelamento em qualquer ponto, 2FA, chaves com e sem frase, assinatura
externa e goroutines. `govulncheck` 1.11.0: nenhuma falha alcançada pelo código. Ele lista 6 na biblioteca padrão
do Go 1.27.4, não usadas aqui e corrigidas no **1.27.5**: atualizar o Go do Mac antes de publicar.

## Como repetir

No Mac, numa cópia do app dentro de uma pasta de trabalho:

```bash
cd modules/beth-ssh/go && go test -race ./...
TARGETS=ios,macos modules/beth-ssh/scripts/build-core.sh $PROVA/work && modules/beth-ssh/prova/run.sh $PROVA/work
modules/beth-ssh/scripts/build-core.sh $PROVA/work      # de novo, só iOS, antes do app
PROVA=$PROVA scripts/ios-ssh-prova.sh com               # e depois: sem
```

Disco: o `pod install` do zero passa de 2,5 GB na pasta. Com o cache do CocoaPods fora, os binários de Debug do
React Native fora e `OPENIAP_APPLE_PATH` apontando para uma cópia local, a compilação fica em 2,4 GB.

**SwiftTerm como pod local, e não Swift Package.** O pacote usa um plugin de build, que no `xcodebuild` pede
`-skipPackagePluginValidation`, e resolve três pacotes que o iPhone não usa. O script copia as fontes sem mudança e
roda o gerador do próprio SwiftTerm. O caminho pelo `spm_dependency` não foi testado. A versão 1.99.8 (prévia
da 2.0) compilou; a 1.21.0 fica de reserva.

## Licenças

| Dependência | Licença | Onde |
| --- | --- | --- |
| `golang.org/x/crypto` v0.62.0 | BSD 3 cláusulas | no app |
| `golang.org/x/mobile` 2026-12-10 (código de ligação) | BSD 3 cláusulas | no app e ferramenta |
| Go (runtime e biblioteca padrão) | BSD 3 cláusulas | no app |
| SwiftTerm v1.99.8 | MIT (inclui avisos de xterm.js e outros) | no app |
| `golang.org/x/mod`, `sync`, `tools`, `sys` | BSD 3 cláusulas | só ferramenta |
| `golang.org/x/vuln` v1.11.0 | BSD 3 cláusulas | só verificação |

Todas pedem o aviso na tela "Licenças" do app, que ainda não existe.

## Só no aparelho

- Face ID e a chave no Secure Enclave pelo Keychain do iPhone. No Mac a prova usou o CryptoKit: o formato da
  assinatura e o login estão provados; o `KeyVault.swift` só foi compilado.
- Segundo plano: quanto tempo a conexão dura e se `probe()` percebe a queda na volta.
- Teclado, ditado, teclado físico, rolagem, seleção e cópia, inclusive dentro de tmux e agentes.
- Fluidez com saída grande, atraso ao digitar, consumo de bateria e memória.
- Permissão de rede local e a primeira tentativa, que o iOS pode recusar antes da resposta.
- Rede só IPv6: nome de servidor deve funcionar; **IPv4 digitado direto pode falhar**, porque o Go não o traduz
  (NAT64) como as bibliotecas da Apple fazem. Tratar na etapa 1.
- Build de loja assinado, com o TestFlight aceitando o binário.

## Antes do primeiro build com SSH (nada disso foi mudado)

- **`ITSAppUsesNonExemptEncryption`.** Hoje é `false`, certo para o app atual. Com o SSH o app passa a levar
  criptografia própria, fora do sistema da Apple: refaça a declaração no App Store Connect
  ([tabela da Apple](https://developer.apple.com/help/app-store-connect/reference/app-information/export-compliance-documentation-for-encryption/)).
- **`NSLocalNetworkUsageDescription`.** Necessária para servidor na rede de casa
  ([TN3179](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy)).
- **`NSFaceIDUsageDescription`.** O `expo-secure-store` já põe um texto genérico em inglês.

## Android

O mesmo núcleo serve: o `gomobile` gera um `.aar` do mesmo pacote, e a assinatura externa aceita a chave P-256 do
Android Keystore. Não foi compilado. O SwiftTerm não tem tela para Android. Opções:

- **`connectbot/termlib`** (Apache-2.0, sobre libvterm, MIT): recomendado para começar. É do ConnectBot, um
  cliente SSH, e não depende de processo local. É em Compose, e colar ainda consta como planejado.
- **`terminal-view` e `terminal-emulator` do Termux** (Apache-2.0): mais antigos e muito usados, mas presos a um
  processo local; seria preciso adaptar. Atenção: o resto do Termux é GPLv3 e não pode entrar.

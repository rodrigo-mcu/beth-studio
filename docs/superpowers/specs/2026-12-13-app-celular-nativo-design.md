# App do celular em telas nativas (React Native), aos poucos

Data: 2026-12-13. Decisão do Rodrigo: o app do celular (`bethstudio-mobile`,
Expo + React Native + TypeScript) deixa de ser só uma WebView com a página do
celular e passa a ter telas nativas, uma etapa por vez, para ficar fluido. A
página do celular (`bethstudio-web/frontend`, `phone.html`) continua existindo
para quem usa o navegador, sem mudar de comportamento.

Este documento registra o que existe hoje (lido no código em 2026-12-13), a
arquitetura alvo, as decisões e as 3 fases. A fase 1 foi implementada junto
com este documento.

## 1. O que existe hoje

### 1.1 Como o app carrega a página

- `app/index.tsx` decide a tela: sem domínio e senha (ou sessão do QR code) no
  cofre, `Setup`; no iOS sem assinatura (e fora da versão de teste),
  `Paywall`; senão, até a fase 1, `Shell`.
- `src/ui/Shell.tsx` abre `https://<domínio>/` num `react-native-webview`
  (`originWhitelist` só o domínio, `isAllowedNavigation` só HTTPS no mesmo
  host; links externos abrem no navegador). Antes de a página carregar,
  injeta `appBootScript()` (`window.__bethAppMic = true`,
  `window.__bethAppMenu = true`). Se a página não carrega, mostra uma tela
  nativa de erro e tenta de novo em 2, 4, 8, 15, 30 s; ao voltar ao app ou à
  rede, acorda o vigia de conexão da página (`wakeScript`).
- A página servida pelo PC é a build `dist/phone` (`phone.html`,
  `src/phone/main.tsx` → `PhoneApp` → `Studio` → `AgentList` / `AgentChat`).
  `servePhoneStatic` (`bethstudio-web/phone_gate.go`) serve os arquivos sem
  senha; `/api` e `/ws` exigem sessão.
- Demonstração (revisor da Apple): `app/demo.tsx` → `src/ui/DemoShell.tsx`
  abre a própria página empacotada (`src/demo/demoPage.generated.ts`, gerado
  por `pnpm build:phone-demo`) com um servidor de mentira dentro da página
  (`frontend/src/phone/demo`). Sem rede.

### 1.2 Como autentica

- Senha: `POST /api/phone/login` com `Origin: https://<domínio>` (o Go exige
  Origin em POST e no `/ws`: `remoteOriginOK`). Volta o cookie HttpOnly
  `bethstudio_phone` (90 dias, renovado em `/api/phone/me`). Cada login cria
  um "aparelho" no PC (`addDeviceLocked`).
- QR code: `bethstudio://pair?domain=&token=` → `POST /api/phone/pair` → o
  app guarda no cofre o valor do cookie (a sessão do aparelho) no lugar da
  senha (`src/storage/secrets.ts`, `expo-secure-store`,
  `AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY`).
- Dentro da WebView o cookie precisa nascer numa resposta do servidor: depois
  de carregar, o app injeta `loginScript(senha)` ou `resumeScript(sessão)`
  (`POST /api/phone/resume`), que só agem se `/api/phone/me` der 401.
- Pedidos nativos (voz): `src/voice/api.ts` manda o cookie explícito no
  cabeçalho `Cookie` (`credentials: "omit"`), com `Origin`.

### 1.3 Mensagens entre o app e a página

Página → app (`window.ReactNativeWebView.postMessage`, só formatos fixos;
`parsePageMessage` e `parseAck` em `src/web/inject.ts`):

| Mensagem | Quando | O app faz |
| --- | --- | --- |
| `{beth:"mic-ready"}` | página nova carregou | tira o microfone da barra de cima |
| `{beth:"mic"}` | toque no microfone da página | grava / para pelo app |
| `{beth:"caps", menu, bg}` | cada tela da página | esconde ou mostra a barra nativa; pinta a faixa do relógio com `bg` |
| `{beth:"takes"}` / `{beth:"server"}` | itens do ⋮ da página | abre Áudios e textos / Trocar servidor (com confirmação) |
| `{beth:"ack", id, ok}` | resposta ao texto ditado | apaga o áudio da fila (ok) ou avisa |

App → página (scripts injetados): `__bethAppMic`, `__bethAppMenu`,
`__bethAppRec` + evento `bethapp:rec`, `__bethAppQueue` + evento
`bethapp:queue`, `deliverTextScript` (põe o texto no campo "Mensagem para o
terminal"), `wakeScript`. Lado web: `frontend/src/lib/phoneNative.ts`.

### 1.4 Protocolo que a página usa com o PC

Um WebSocket `wss://<domínio>/ws` (`frontend/src/lib/connection.ts`), mais
rotas `/api/phone/*`. O celular só pode mandar `list`, `watch`, `scroll`,
`send` e `paste` (`phoneOpAllowed`). Eventos que a lista usa: `list`,
`pane_agents`, `agent`, `pane_gone`, `settings` (`pane_names`). Telas
(`screen`) só chegam para terminais observados (`watch`). Nomes das abas:
`GET /api/phone/names`. Não há rota HTTP só de lista: a lista vem pelo
WebSocket.

### 1.5 O que não foi achado no código

- Nenhum teste de interface (render) no app: `jest` cobre só lógica pura;
  `@testing-library/react-native` não está instalado.
- Nenhuma medida de tempo de abertura ou de fluidez no aparelho.
- Nenhum endpoint de push (notificações seguem como "fase 2" do
  `ARQUITETURA.md`, sem relação com estas fases).
- `app.json` tem `userInterfaceStyle: "dark"`: dentro do app, o sistema diz
  sempre "escuro". Por isso o tema **Automático** da página, dentro do app,
  já é sempre escuro hoje; a lista nativa faz igual.

## 2. Arquitetura alvo

```
app/_layout.tsx            Stack do expo-router (sem cabeçalho)
app/index.tsx              Setup | Paywall | lista nativa
app/terminal/[id].tsx      tela de um terminal
                             fase 1: página em WebView já no terminal
                             fase 2: chat e campo de texto nativos; terminal (xterm) ainda na WebView
                             fase 3: terminal nativo ou WebView só com o xterm
app/demo.tsx, app/pair.tsx como hoje

src/phone/                 lógica nativa do celular (pura, testada)
  session.ts               sessão (cookie bethstudio_phone) e estado do PC
  listClient.ts            WebSocket /ws só com a lista (reconexão, sonda)
  listState.ts             eventos do PC -> estado
  rows.ts                  o que a lista mostra; rota de cada terminal
  prefs.ts                 tema, tamanho do texto, "aberto por último"
src/shared/                CÓPIA de bethstudio-web/frontend/src/shared (npm run sync:shared)
src/ui/TerminalList.tsx    a lista nativa
src/ui/Shell.tsx           a WebView (com `start`, `onList`, `theme`)
```

Um só caminho de rede: o mesmo domínio, o mesmo `bethstudio-proxy`, o mesmo
cookie. Nada de rota nova no Go para a fase 1.

## 3. Código compartilhado entre a página e o app

**Decisão:** o código puro que os dois usam mora em
`bethstudio-web/frontend/src/shared/` (fonte única) e o app leva uma **cópia
gerada** em `bethstudio-mobile/src/shared/` (`npm run sync:shared`,
`scripts/sync-shared.js`). Um teste do app
(`src/shared/__tests__/sync.test.ts`) falha se a cópia ficar diferente da
fonte.

Por que cópia e não import direto do frontend:

- o build do iOS roda no Mac (`scripts/ios-testflight.sh`) e o `eas.json`
  existe: o EAS manda só a pasta do app. Importar de fora da pasta exigiria
  `watchFolders` no Metro, `paths` no tsc, `moduleNameMapper` no jest e
  quebraria o EAS. É o mesmo motivo de a demonstração ser um arquivo gerado e
  commitado;
- a cópia troca só os imports `./x.ts` por `./x` (o frontend usa
  `allowImportingTsExtensions`; o app não).

Regras do `src/shared` (no frontend): sem import de fora da pasta, sem DOM,
sem React, sem `localStorage`. O que entrou na fase 1 (movido, com os
arquivos antigos reexportando, então nada mudou para quem importava):

| Arquivo | Veio de |
| --- | --- |
| `paneInfo.ts` | `PaneInfo`/`PaneSize` de `lib/types.ts` |
| `agentState.ts` | `AgentEvent`, `applyAgent`, `waitingList` de `lib/agents.ts` |
| `agentNames.ts` | `lib/agentNames.ts` |
| `paneIdentity.ts` | `lib/paneIdentity.ts` |
| `paneText.ts` | `shortCwd`, `cwdPath`, `isShellExeTitle`, `paneLabel` de `lib/panes.ts` |
| `phoneOrder.ts` | `orderPhonePanes` de `lib/phoneScreen.ts` (agora genérico) |
| `phoneText.ts` | `phone/text.ts` |
| `phoneThemes.ts` | `phone/themes.ts` |

A classe `Connection` da página **não** foi compartilhada: ela depende de
`window`, `document`, `localStorage` e de quase 40 eventos do Studio. O app
tem um cliente próprio e pequeno (`listClient.ts`) com as mesmas regras de
reconexão. Na fase 2, o que for preciso do protocolo do chat
(`lib/phoneChat.ts`, `lib/chatView.ts`) entra em `src/shared` do mesmo jeito.

## 4. Navegação: expo-router

**Decisão: expo-router** (já em uso, `~57.0.28`), com o `Stack` nativo.

- Já está no app: `app/index.tsx`, `app/pair.tsx`, `app/demo.tsx` e o link
  `bethstudio://pair` dependem dele. Trocar por `react-navigation` puro seria
  refazer o que funciona sem ganho: o expo-router usa o próprio
  react-navigation (native-stack, `react-native-screens`) por baixo.
- Rotas por arquivo dão link direto de graça (`bethstudio://terminal/12`),
  útil para notificações no futuro.
- O gesto de voltar do iPhone e o Voltar do Android vêm do native-stack. A
  lista fica montada por baixo da tela do terminal (o Stack não desmonta a
  tela anterior), então voltar é instantâneo e a lista não recarrega.

## 5. Lista: SectionList (família FlatList), não FlashList

**Decisão:** `SectionList` do React Native.

- A lista tem dezenas de itens (terminais abertos num PC), não milhares. A
  `SectionList` virtualiza e já separa "Esperando você" e "Outros terminais",
  como a página.
- `@shopify/flash-list` é módulo nativo novo: exigiria um build novo do iOS
  validado com React Native 0.86 e a nova arquitetura, sem ganho medido para
  esse tamanho. Fica como opção se a lista do chat (fase 2), que pode ter
  centenas de balões, mostrar engasgos no aparelho.

## 6. Como as telas nativas e a WebView convivem

Fase 1:

1. A lista nativa abre o próprio WebSocket (`wss://<domínio>/ws`, cabeçalhos
   `Origin` e `Cookie`; o WebSocket do React Native aceita cabeçalhos no iOS
   e no Android) e pede só `{op:"list"}`. Antes de abrir, confere a sessão
   (`GET /api/phone/me`), porque o WebSocket não diz se a recusa foi senha ou
   PC desligado.
2. Quem entrou com senha faz login uma vez; o cookie fica no cofre
   (`bethstudio_pw_cookie`), para não criar um aparelho novo no PC a cada
   abertura. Quem entrou pelo QR code usa a sessão do cofre.
3. Tocar num terminal abre `/terminal/<id>`: o `Shell` carrega
   `https://<domínio>/#pane=<id>` e injeta também `window.__bethAppList =
   true` e o tema do app. `/terminal/novo` carrega `#launch` (Abrir agente) e
   `/terminal/grade`, `#grid` (grade).
4. A página (`lib/phoneNative.ts`, `appStart`) só lê o `#` dentro do app
   (`window.ReactNativeWebView` existe); no navegador o `#` é ignorado e nada
   muda. Ela abre direto o terminal (com "Abrindo o terminal…" enquanto a
   lista dela não chega, em vez de piscar a lista).
5. O Voltar da página num terminal aberto pela lista nativa manda
   `{beth:"list"}`; o app volta para a lista. Se a página foi aberta em
   `#launch` ou `#grid`, a lista da página ganha uma seta de voltar no lugar da
   marca. App antigo (sem `__bethAppList`): a página volta para a lista dela.
   O `#` fica na URL: recarregar (puxar a página, voltar da falha de rede)
   abre o mesmo terminal.
6. Tema: o app guarda a escolha (`bethapp.theme`) e a põe no `localStorage`
   da página antes de ela carregar. A página manda o tema dela no `caps`
   (`theme`); o app só adota quando ele muda depois da primeira mensagem da
   carga (a pessoa trocou no menu da página), para um script que chegou
   tarde no Android não desfazer a escolha do app.
7. A fila de voz (gravação, envio, Áudios e textos) é ligada pela lista
   nativa, que fica montada; o `Shell` do terminal não liga nem desliga a
   fila (`ownsVoice={false}`). O texto pronto continua indo para o campo da
   página aberta.
8. A demonstração continua inteira na WebView (sem mudança nesta fase).

Fases 2 e 3 seguem o mesmo desenho: cada tela nativa nova ocupa a rota
`/terminal/<id>` e a WebView fica só no que ainda não migrou.

## 7. Visual

Mesma identidade, não é redesenho: as cores são as do `phone.css` (Escuro e
Claro) e de `phoneThemes.ts` (os 6 temas extras), lidas do mesmo lugar;
medidas da `.p-top`, `.p-item`, `.p-search`, `.p-chip`, `.p-group`; a marca é
o mesmo ícone do app; a etiqueta do agente usa as cores de `agentNames.ts`;
ícones Ionicons (o app já usava) no lugar dos lucide da página, com o mesmo
significado (grade, +, ⋮, busca). Textos iguais aos da página.

## 8. Testes

- `npm run verify` (tsc + eslint sem aviso + jest) no app. Novos testes de
  lógica pura: `src/phone/__tests__/` (estado da lista, linhas e rotas da
  navegação, sessão, cliente WebSocket com socket e relógio de mentira,
  preferências e cores) e `src/shared/__tests__/sync.test.ts` (cópia igual à
  fonte); `src/web/__tests__/web.test.ts` cobre o script de antes da página
  com a lista e o tema e as mensagens `list` e `caps.theme`.
- Página: `pnpm build`, `pnpm test` (`tests/phoneNative.test.ts`: o `#` só vale
  no app, `{beth:"list"}` só com lista nativa, tema no `caps`) e
  `go test ./...` em `bethstudio-web`.
- Não há teste de render nem de aparelho. Antes de cada TestFlight, conferir
  no aparelho (checklist em `bethstudio-mobile/docs/PUBLICACAO.md`): abrir
  com senha e com QR code, PC desligado, puxar para atualizar, tocar num
  terminal e voltar (botão da página, gesto, Voltar do Android), Abrir agente,
  grade, tema claro/escuro/extra, gravação com a lista e no terminal,
  assinatura e versão de teste, demonstração.

## 9. Riscos

| Risco | O que foi feito / o que falta |
| --- | --- |
| **Revisão da Apple 4.2 (funcionalidade mínima)**: app que é "só um site embrulhado" pode ser recusado. | Cada fase deixa mais tela nativa (lista nativa já na fase 1; chat e teclado na 2). Hoje o app já tem gravação nativa com fila, cofre, QR code, assinatura. **A demonstração, que é o que o revisor vê, ainda é a página na WebView nesta fase**: levar a demonstração para a lista nativa (com o servidor de mentira atrás do `listClient`) é o primeiro item depois da fase 1, antes de mandar para revisão. |
| WebSocket com cabeçalhos no RN | Suportado no iOS e Android (tipos do RN 0.86 têm `options.headers`). Não testado no aparelho. Se o proxy recusar, a lista mostra "Conectando ao PC…" e o terminal (WebView) continua funcionando. |
| Dois sockets por aparelho (lista + página no terminal) | A lista só recebe a lista (sem telas). Custo baixo; some na fase 2/3. |
| A página recarrega a cada terminal aberto | Assets com cache imutável, service worker, `wasIn` e cache de tela deixam rápido, mas há um custo (não medido). Alternativa se incomodar: manter uma WebView viva por baixo e trocar o terminal por script. Deixa de importar quando o chat for nativo (fase 2). |
| Aparelhos novos no PC a cada login | Cookie do login com senha guardado no cofre; apagado ao trocar de servidor e no 401. |
| PC que pede código do autenticador no login | A lista não pede código: mostra o erro do PC e **Trocar servidor ou senha**. Igual ao envio de voz hoje. |
| Script de antes da página chega tarde no Android | O `#` da URL (não o script) decide o terminal; o tema da página só é adotado quando muda na mesma carga. |
| Página antiga no PC (sem `appStart`) | O terminal abre na lista da página; tocar de novo abre o terminal. Nada quebra. |
| Tema Automático | Com `userInterfaceStyle: "dark"`, Automático é sempre escuro, como a página dentro do app hoje. Mudar isso é decisão à parte. |

## 10. Fases

Cada fase vira uma versão no TestFlight sem tirar o que funciona.

### Fase 1: lista nativa e navegação (feita em 2026-12-13)

Lista de terminais e agentes nativa (agentes esperando no topo com o tempo,
etiqueta do agente, nome da aba do Studio, tipo e pasta, aberto por último
primeiro, busca, tipos, puxar para atualizar, estados vazio, buscando,
conectando, PC desconectado com a hora vista, sessão recusada), menu ⋮
(Áudios e textos com a contagem, Atualizar a lista, Tamanho do texto, Tema
com os mesmos 9 temas, Trocar servidor ou senha), grade e Abrir agente pela
página, e navegação até a tela atual do terminal (WebView) com o mesmo login.
Assinatura, versão de teste e demonstração como antes.

Falta da fase 1, antes de mandar para revisão: demonstração com a lista
nativa; build e teste no aparelho; número de versão (fica para quem gerar o
build).

### Fase 2: chat e caixa de texto nativos

**Etapa 1 (2026-12-31, falta conferir no aparelho), atrás de "Chat nativo (teste)", desligado por padrão.**
Conversa, campo, envio, microfone, Permitir/Negar e Parar nativos em `/terminal/<id>`; `?pagina=1` abre a
página. Decisões:

- Lógica em `bethstudio-mobile/src/chat/` (sem interface, testada); telas em `src/ui/chat/`. O socket é o
  mesmo `ListClient` da lista, com `watch` de um terminal só.
- `chat`, `chatView`, `chatSystem`, `chatImages`, `chatPatch`, `agentMenu`, `outbox`, `retry`, `permission` (a
  parte pura), `voiceStatus`, `composeText`, `replyText`, `screenPrompt`, `ndjson`, `localPath` e
  `phoneChatApi` foram para `src/shared`; os arquivos antigos da página reexportam.
- Markdown: leitor próprio e pequeno (`src/chat/markdown.ts`), sem dependência nova.
- Lista: `FlatList` invertida, em pedaços pequenos (um balão por linha), com `maintainVisibleContentPosition`
  só enquanto a pessoa lê mais acima.
- Teclado: `KeyboardAvoidingView` do React Native; nada de módulo nativo novo.
- Mais rígido que a página: toda tentativa de envio (a repetição automática também) confere antes se há um
  pedido aberto; menus que não são de permissão também seguram a mensagem, porque o cartão deles ainda não
  existe aqui; e mensagem nenhuma vai a um terminal cujo agente fechou.
- O texto ditado fica com o terminal em que a pessoa parou a gravação.

**Etapa 2 (a fazer):** imagens e arquivos, "/", sugestão do Claude, menus de escolha, Responder, busca, ouvir a
resposta, demonstração com a tela nativa; depois, ligar por padrão.

Plano original da fase:

- Tela `/terminal/<id>` com o chat (`/api/phone/chat/poll|older|close`, hoje
  em `AgentChat`/`ChatBubbles` da página) e o campo de texto nativo
  (`TextInput` com teclado do sistema, `KeyboardAvoidingView` ou
  `react-native-keyboard-controller`), envio por `send`/`paste` no WebSocket
  e `/api/phone/text` para texto longo, teclas rápidas, imagem
  (`/api/phone/image`), sugestão do Claude (`claude_input`), microfone nativo
  direto no campo (sem `deliverTextScript`), correção por IA e prefixo de voz
  como na página.
- `lib/phoneChat.ts`, `lib/chatView.ts` e o que for puro do `Composer` entram
  em `src/shared`.
- O terminal (tela do xterm) continua na WebView, aberto a partir do chat.
- Lista do chat: `FlatList` invertida; FlashList só se o aparelho mostrar
  engasgo.

### Fase 3: terminal

- Opção A: WebView só com o terminal (uma página mínima com o renderizador da
  página e `watch`/`scroll`/`send`), sem a interface em volta.
- Opção B: renderizador nativo do texto da tela (`screen` já vem como texto
  com SGR; `plainScreen` e `screenLines` são puros) em `Text` monoespaçado,
  com rolagem pelo `scroll` do protocolo.
- Escolher depois de medir a fase 2. Ao fim, a WebView só aparece no
  terminal (ou some).

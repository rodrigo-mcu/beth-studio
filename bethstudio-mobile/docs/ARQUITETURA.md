# Arquitetura do app nativo do celular

Decisão registrada em 2026-10-18. **Atualizado em 2026-12-13:** o app passa
a ter telas nativas, aos poucos (decisão do Rodrigo). A fase 1, a lista de
terminais e agentes, já é nativa; o resto continua na WebView até a sua fase.
Desenho e fases: `docs/specs/2026-12-13-app-celular-nativo-design.md`
e a seção "Telas nativas" abaixo.

## Decisão: casca fina (2026-10-18; sendo trocada por telas nativas desde 2026-12-13)

O app nativo **não reimplementa** o celular. Ele abre o web app do celular
(`bethstudio-web/frontend/src/phone/`, servido pelo domínio do servidor da
pessoa) dentro de um `WebView` e acrescenta, em volta, só o que o navegador
não resolve:

| Problema no navegador/PWA | O que o app nativo faz |
| --- | --- |
| iOS pergunta o microfone toda hora | Permissão nativa (`expo-audio`), pedida uma vez; o WebView recebe `mediaCapturePermissionGrantType="grant"` |
| Gravação longa se perde se o app é suspenso ou o envio falha | Gravação direto em arquivo, em trechos fechados, fila persistente com nova tentativa |
| Conexão cai em segundo plano | Ao voltar ao app e quando a rede volta: fila reenviada na hora, página recarregada se falhou, vigia do web app acordado |
| Notificações | Fase 2 (veja abaixo) |

### Por que não o esqueleto anterior

O esqueleto que existia (cliente WebSocket próprio do protocolo + xterm.js em
WebView local, telas de conexões/QR/terminais) foi **removido**. Motivos:

1. Duplicava o protocolo e toda a interface que já existem e já são
   mantidos no web app (lista de agentes, terminal com rolagem, teclas rápidas,
   anexos de imagem, temas, rascunhos). Cada mudança do celular exigiria duas
   implementações.
2. Falava o protocolo do **Studio no PC** (token por URL, `bethstudio cli
   bridge`), não o caminho que roda de verdade: domínio público +
   `bethstudio-proxy` + login por senha + cookie. Para usá-lo seria preciso
   reabrir o PC na rede (a proposta antiga do `REMOTE_ACCESS.md`, que não é o
   que roda).
3. Menos código para manter: a casca tem menos de 2.000 linhas (contando
   telas e estilos), com a lógica pura coberta por cerca de 870 linhas de
   teste.

O esqueleto continua no histórico do repositório (último commit com ele:
`349c55a`). `docs/REMOTE_ACCESS.md` foi mantido só como registro da proposta
antiga.

## Peças

```
app/index.tsx           decide: Setup (sem domínio e senha/sessão), Paywall ou a lista nativa
app/terminal/[id].tsx   tela de um terminal aberta pela lista: chat nativo (se ligado) ou Shell já no terminal (#pane=<id>; novo = Abrir agente, grade, painel)
app/ia/                 conversa com IA: lista e conversa (src/ia, src/ui/ia)
src/ui/TerminalList.tsx lista nativa de terminais e agentes (fase 1)
src/phone/              sessão, WebSocket da lista, estado, linhas, preferências (lógica pura, testada)
src/shared/             CÓPIA de bethstudio-web/frontend/src/shared (npm run sync:shared; não edite aqui)
app/pair.tsx            link bethstudio://pair aberto de fora (câmera do iPhone): confirma e pareia
src/ui/Setup.tsx        QR code do Beth Studio ou domínio + senha; testa antes de guardar
src/ui/Scanner.tsx      câmera (expo-camera) lendo só QR code
src/config/pairLink.ts  valida o QR code (bethstudio://pair ou https://<domínio>/#pair=)
src/ui/Shell.tsx        WebView + barra nativa só quando precisa (gravação, erro, página antiga)
src/ui/TakesPanel.tsx   lista de áudios/textos: Tentar de novo / Baixar / Descartar
src/storage/secrets.ts  domínio e senha (ou sessão do QR code) no cofre (expo-secure-store)
src/config/domain.ts    valida o domínio (só HTTPS)
src/voice/              gravação, fila e envio (veja abaixo)
src/web/inject.ts       scripts injetados no web app + navegação permitida
```

### Fluxo de voz

```
mic (Shell) -> VoiceService.startRecording
   permissão (1x) -> SegmentedRecorder (expo-audio, .m4a mono 16 kHz AAC 32 kbps)
   cada trecho de 2 min: caminho gravado na fila ANTES de gravar; ao fechar, vira áudio completo
parar -> arquivo oco/silêncio é descartado -> Take "pending" na fila (AsyncStorage)
pump -> processTake: para cada trecho, POST /api/voice/transcribe (arquivo do disco)
   falha repetível -> espera 2, 4, 8, 15, 30 s (6 tentativas) -> "failed"
   falha de senha / 4xx -> "failed" na hora
   tudo transcrito -> "ready" com o texto
ready -> deliverTextScript no WebView -> campo "Mensagem para o terminal"
   ack ok -> apaga a fila e os arquivos; ack falso -> fica na lista (Colocar no campo / Copiar)
```

Regras que valem sempre:

- O áudio só é apagado depois que o texto entrou no campo, ou por
  **Descartar**.
- Se o app morrer gravando ou enviando, ao abrir a fila é recarregada
  (`recoverInterrupted`) e o envio recomeça, trecho a trecho (trecho já
  transcrito não é reenviado).
- A política de nova tentativa é a de `bethstudio-web/frontend/src/phone/retry.ts`.

### Por que gravar em trechos de 2 minutos

Um `.m4a` só é um arquivo válido quando o gravador o fecha. Se o app for morto
no meio de uma gravação única, ela se perde por inteiro. Com trechos, só o
trecho em andamento (no máximo 2 min) pode ficar inválido; os anteriores já
estão fechados no disco. O próximo gravador é preparado antes de fechar o
atual, para a troca ser curta. **Isso não foi medido em aparelho**: pode haver
uma pequena falha de áudio (centenas de ms) na troca. Se atrapalhar, aumente
`SEGMENT_MS` em `src/voice/service.ts` (trade-off: perde mais se o app morrer).

### Rede e login

- Login: `POST /api/phone/login` com `Origin: https://<domínio>` (o Go exige
  Origin). O cookie `bethstudio_phone` vem no `Set-Cookie`, é lido pelo app e
  mandado explicitamente no cabeçalho `Cookie` (`credentials: "omit"`), sem
  depender do jar do sistema.
- No WebView, o login é refeito **dentro da página** (script injetado depois do
  carregamento, só se a URL for do domínio configurado e `/api/phone/me` der
  401), porque o cookie HttpOnly precisa nascer no WebView.
- Pareamento por QR code (2026-12-10): o Studio mostra
  `bethstudio://pair?domain=<domínio>&token=<token>` (token de uso único,
  5 minutos; nunca a senha). O app valida o link (`parsePairLink`), faz
  `POST /api/phone/pair` com `Origin` e guarda no cofre o domínio e o valor do
  cookie `bethstudio_phone` que volta (a sessão do aparelho), no lugar da
  senha. Sem senha, o 401 não tem como entrar de novo: o erro pede um novo QR
  code (aparelho revogado no PC). No WebView, em vez do login por senha, o
  script injetado chama `POST /api/phone/resume` com a sessão, que só confere
  uma sessão que já existe e devolve o cookie HttpOnly.
- Transcrição: `POST /api/voice/transcribe`, corpo = arquivo, `Content-Type:
  audio/mp4`, `X-Audio-Ms`. 401 -> entra de novo uma vez.
- O servidor limita 25 MB por envio (~10 min no formato antigo); a 32 kbps o
  limite é de mais de uma hora por trecho, muito acima dos 2 min.

### Segurança

- Senha e domínio só no `expo-secure-store`
  (`AFTER_FIRST_UNLOCK_THIS_DEVICE_ONLY`: lido depois do primeiro desbloqueio,
  para reenviar áudio com a tela bloqueada; não migra para outro aparelho).
  Nenhum log escreve senha.
- Só HTTPS: `normalizeDomain` recusa `http://`, IP e esquemas; o WebView só
  navega dentro do domínio (`isAllowedNavigation`); links externos abrem no
  navegador do sistema.
- A ponte com a página é só por mensagens de formato fixo: `ack` de entrega
  de texto (`parseAck`) e os pedidos de `parsePageMessage` (`mic`,
  `mic-ready`, `caps`, `takes`, `server`). Qualquer outra mensagem é
  ignorada. A cor que vem em `caps` só é usada se for `#rgb`, `#rrggbb` ou
  `rgb()` simples (`safeColor`). "Trocar servidor ou senha" pedido pela
  página sempre passa por uma confirmação nativa. Não há `window.Beth...`
  exposto à página: o app só põe valores (`__bethAppMic`, `__bethAppMenu`,
  `__bethAppRec`, `__bethAppQueue`) e dispara eventos.
- O script de login leva a senha como literal JS escapado (testado com aspas,
  barra invertida, `</script>` e U+2028).

## O que o web app NÃO faz no app nativo (diferenças)

- A **correção por IA** do texto (`/api/voice/correct`, streaming) não é
  chamada: o texto entra como veio da transcrição. O prefixo de voz
  (`prefix_text`) também só é aplicado pelo web quando o texto é marcado como
  ditado; o texto injetado conta como digitado. Para igualar, a solução limpa é
  um gancho pequeno no `Composer.tsx` (evento `beth-native-text` que chama
  `setDraft({ voice: true })`), em vez do campo ser preenchido por injeção.
- **Um microfone só** (2026-12-10). O app injeta `window.__bethAppMic = true`
  antes da página carregar (`appMicScript`). A página do celular então usa o
  seu botão de microfone (embaixo, junto ao campo) para gravar **pelo app**:
  manda `{beth:"mic"}`, e o app devolve o estado pelo evento `bethapp:rec`
  (`recStateScript`), que vira "parar" no botão. Ao carregar, a página manda
  `{beth:"mic-ready"}` e o app tira o microfone da barra de cima (a barra
  continua mostrando a gravação, o tempo, parar e descartar). Página antiga,
  sem `mic-ready`: o microfone fica na barra de cima. App antigo (sem
  `__bethAppMic`): a página esconde o próprio microfone. Lado web:
  `bethstudio-web/frontend/src/lib/phoneNative.ts`.
- **Uma tarja só** (2026-12-10, app 0.2.7). Antes havia duas tarjas: a
  barra nativa ("Beth Studio" + lista) e, logo abaixo, o cabeçalho da
  página. Agora o app injeta também `window.__bethAppMenu = true`
  (`appBootScript`). A página nova então:
  - põe no menu ⋮ da lista (e no menu "Texto e tema" da conversa) os itens
    do app, **Áudios e textos** (com a contagem) e **Trocar servidor ou
    senha**, que mandam `{beth:"takes"}` e `{beth:"server"}`;
  - mostra a fila de envio do app num selo no botão do menu (o app manda
    `window.__bethAppQueue` e o evento `bethapp:queue`, `queueScript`);
  - avisa `{beth:"caps", menu, bg}`: `menu: true` nas telas com o ⋮,
    `menu: false` nas telas sem ele (entrar, PC desconectado, QR code
    recusado); `bg` é a cor do topo da página (tema atual).

  O app decide a barra com `nativeBar`: com `menu: true` ela some e fica só
  a faixa do relógio/notch (`insets.top`), pintada com `bg`, com a cor do
  relógio escolhida pelo brilho dela. A barra volta inteira enquanto grava
  (tempo, nível, descartar, parar), na tela de erro nativa (que também
  ganhou **Trocar servidor ou senha**), nas telas da página sem ⋮ e com uma
  página antiga (que não manda `caps`: 2 s depois de carregar). Durante o
  carregamento a barra não aparece, para não piscar.

  Compatibilidade:

  | Página | App | Resultado |
  | --- | --- | --- |
  | nova | novo (0.2.7+) | uma tarja; menu do app no ⋮; barra só gravando/erro/sem ⋮ |
  | nova | antigo (0.2.6) | sem `__bethAppMenu`: a página não mostra os itens do app; a barra do app fica como antes |
  | antiga | novo | sem `caps`: a barra do app aparece 2 s depois de carregar, com lista e servidor |
  | qualquer | navegador comum | nada muda |

## Fase 2: notificações com o celular bloqueado

Não entrou, por exigir backend novo. Desenho possível, sem servidor próprio:

1. O app pede permissão de notificação e obtém um token de push (Expo Push
   Service/APNs/FCM; exige `expo-notifications`, credenciais APNs e
   `google-services.json`).
2. O token é enviado ao PC por uma rota nova em `phone_gate.go`
   (`POST /api/phone/push`), guardada em `settings`.
3. O Go, quando um agente termina ou pede permissão (os mesmos eventos que o
   Studio já detecta para o alerta de aba), chama a API de push de saída (o PC
   já tem internet).

Sem isso, o que existe hoje é o que o web app já faz com a página aberta.
Notificações locais (app vivo) não resolvem o caso do celular bloqueado e por
isso não foram feitas.

## Telas nativas (fase 1: lista, 2026-12-13)

A tela inicial (conectado) é a lista nativa (`src/ui/TerminalList.tsx`), com o
mesmo visual e as mesmas regras da lista da página: agentes esperando no
topo com o tempo, etiqueta do agente, nome da aba dado no Studio, tipo e
pasta, aberto por último primeiro, busca, tipos, puxar para atualizar, e o
menu ⋮ (Painel, Áudios e textos, Atualizar a lista, Tamanho do texto, Tema, Trocar
servidor ou senha). A grade, "Abrir agente" e o Painel (`/terminal/painel` →
`#painel`) abrem a página.

- **Rede.** `src/phone/listClient.ts` abre o mesmo WebSocket da página
  (`wss://<domínio>/ws`, `Origin` e `Cookie` no cabeçalho) e pede só
  `{op:"list"}` (sem `watch`: nenhuma tela chega à lista). Antes de abrir,
  `src/phone/session.ts` confere `GET /api/phone/me`: 401 com senha entra de
  novo; 401 com QR code pede QR novo; 503 é PC desligado (com a hora vista).
  Reconexão 0,5 s → 5 s, PC desligado de 3 em 3 s, sonda de 20 s com 8 s de
  folga, e `wake` ao voltar ao app ou à rede (as regras de `lib/connection.ts`).
- **Login.** O cookie do login com senha fica no cofre
  (`bethstudio_pw_cookie`), para não criar um aparelho novo no PC a cada
  abertura. Trocar de servidor apaga.
- **Terminal.** Tocar abre `/terminal/<id>`: `Shell` com
  `https://<domínio>/#pane=<id>`, `window.__bethAppList = true` e o tema do app
  no `localStorage` da página (`appBootScript({ list, theme })`). A página abre
  direto o terminal (`appStart`, só dentro do app) e o Voltar dela manda
  `{beth:"list"}` (`parsePageMessage` → `kind: "list"`). O gesto do iPhone e o
  Voltar do Android voltam pelo Stack; a lista ficou montada por baixo.
- **Tema.** `src/phone/prefs.ts` guarda a escolha (mesmos ids da página:
  `auto`, `light`, `dark`, extras). A página manda `theme` no `caps`; o app
  adota só quando muda depois da primeira mensagem da carga (troca pelo menu
  da página). Cores: `src/ui/phoneColors.ts` (as do `phone.css`) e
  `src/shared/phoneThemes.ts`.
- **Voz.** A lista liga a fila (`voice.init`) e o `Shell` do terminal usa
  `ownsVoice={false}`: a fila anda nas duas telas. O texto pronto vai para o
  campo da página aberta; na lista, "Colocar no campo" pede para abrir um
  terminal.
- **Código compartilhado.** `src/shared` é cópia de
  `bethstudio-web/frontend/src/shared` (fonte única, usada também pela
  página). Mudou a fonte? `npm run sync:shared`; o teste
  `src/shared/__tests__/sync.test.ts` falha enquanto a cópia estiver velha.
  Cópia (e não import de fora da pasta) porque o build do iOS e o EAS só
  levam a pasta do app.
- **Compatibilidade.** Página antiga no PC (sem `appStart`): o terminal abre
  na lista da página e o Voltar fica com ela. App antigo com página nova:
  sem `__bethAppList` e sem `#`, nada muda. Navegador: o `#` é ignorado.
- **Demonstração.** Continua inteira na WebView nesta fase.

## Chat nativo (fase 2, etapa 1, 2026-12-31)

O chat nativo é o lado **Chat** do seletor (abaixo). **Abrir agentes no chat** no ⋮ da lista
(`prefs.nativeChat`, ligado por padrão) diz por onde um terminal sem escolha guardada abre.

```
app/terminal/[id].tsx     o seletor e os dois lados: NativeChat e Shell (?pagina=1 pede o Terminal)
src/chat/controller.ts    um terminal: start / pause (segundo plano) / leave (saiu); estado para a tela; envio
src/chat/api.ts           HTTP com a sessão; 401 entra de novo uma vez; erros com `status`, como a página
src/chat/feed.ts          leitura da conversa (poll/older), um pedido por vez, resposta velha ignorada
src/chat/permission.ts    Permitir/Negar: uma resposta por id, 600 ms num cartão novo
src/chat/drafts.ts, kv.ts, store.ts   rascunho e fila de envio no AsyncStorage, por servidor
src/chat/dictation.ts     texto do microfone -> rascunho gravado -> só então apaga o áudio; correção do PC
src/chat/open.ts          há conversa? senão, abre no Terminal
src/chat/side.ts          o lado escolhido em cada terminal (AsyncStorage, por servidor)
src/ui/SideSwitch.tsx     a faixa Chat | Terminal
src/chat/rows.ts, markdown.ts, follow.ts, status.ts   o que a lista desenha
src/ui/chat/              as telas
```

- **Envio.** `src/shared/outbox.ts`, o mesmo da página. Antes de cada tentativa, `guard()` espera (até 3 s) o PC
  dizer se há um pedido na tela e recusa se houver: o Enter da mensagem responderia a ele. Quem
  toca em Enviar e volta para a lista não a deixa para trás: o socket fica até o envio terminar (30 s no
  máximo). Repetir usa o mesmo id, e o PC não digita duas vezes.
- **Ordem no disco.** `KvWriter` grava na ordem dos pedidos: a fila de envio antes de apagar o rascunho, o
  rascunho com o ditado antes de apagar o áudio. Se o app morrer no meio, sobra uma cópia, nunca falta.
- **Ditado.** `Take.pane` guarda o terminal em que a pessoa parou a gravação. Outro terminal nativo não pega
  esse texto sozinho (fica em Áudios e textos); a página, como antes, recebe qualquer texto pronto.
- **Áudio.** Os modos de áudio ficam em `voice/audioMode.ts`, usados por `app/_layout.tsx` e
  `voice/readerNative.ts`; a gravação escolhe o dela em `voice/service.ts`.
- **Altura do balão.** A lista mede os balões com altura livre, e ali um filho que cresce (`flexGrow: 1`) recebe do
  Yoga a altura da conversa inteira. O `ScrollView` horizontal cresce por padrão: em tabela e código ele leva
  `flexGrow: 0` (`styles.wide`). Sem isso, um balão com tabela passa por cima dos vizinhos, a tela fica em branco e
  as mensagens mais novas saem do alcance da rolagem. O texto de um item de lista usa `styles.itemText`, nunca
  `flex: 1`, que deixa um balão só com lista da largura da marca. Medido com o Yoga do React Native 0.86.3.
- **Testes.** `src/chat/__tests__` (PC, socket e relógio falsos) e `src/ui/chat/__tests__` (a tela montada com o
  PC falso). Teclado, rolagem e gravação de verdade só no aparelho: `CHECKLIST.md`.

### Seletor Chat | Terminal (2027-01-01)

- **Montagem.** Cada lado só é montado no primeiro uso. Escondido, o chat chama `ChatController.hide()` (fecha
  socket e leitura; um envio em curso termina antes). A página recebe `bethapp:side` e para de observar a tela
  (`setWatchPaused`). Página de Studio antigo não avisa `side-ok`: é desmontada ao sair do lado.
- **Página no app.** `__bethAppSwitch` (antes de carregar) esconde o botão terminal/conversa dela e a abre no
  terminal; os balões ficam no menu de texto, sem mudar a escolha do navegador. No navegador comum, nada muda.
- **Rascunho.** Um só para os dois lados: o app injeta `__bethAppDraft`, a página devolve `{beth:"draft"}`.
  Anexos não atravessam.
- **Saída.** Sem conversa ao abrir (e sem a pessoa ter escolhido Chat), vai para o Terminal. Erro, ou 6 s sem
  resposta (`OPEN_WAIT_MS`): uma frase, **Abrir o terminal** e **Tentar de novo**.

### Colar, copiar e ouvir (2027-01-01)

```
src/chat/paste.ts, clipboardNative.ts   o que há na área de transferência; imagem vira arquivo no cache
src/ui/chat/PasteButton.tsx, usePaste.ts  o botão e os anexos (POST /api/phone/image)
src/chat/reader.ts                      "Ouvir": uma leitura por vez (speaker.ts e speakText.ts de src/shared)
src/voice/readerNative.ts               expo-speech (voz do aparelho), expo-audio (voz de serviço), sessão de áudio
src/ui/chat/Listen.tsx                  botão da resposta e barra acima do campo
```

- **Colar no iPhone** usa o botão do sistema (`UIPasteControl`), que não abre o alerta "Permitir colar". Ele não
  responde sem nada copiado; aí (e no Android) vale o botão comum, que diz o motivo. Conferir se há algo
  (`hasStringAsync`/`hasImageAsync`) não mostra o alerta.
- **Imagem** sobe como na página e o link vai junto da mensagem. A colada vem em JPEG, sem redução de tamanho. Os
  anexos valem enquanto a tela está aberta. Escolher foto do aparelho continua na página.
- **Ouvir** lê a escolha do PC (`GET /api/voice/tts/choice`) a cada toque; a voz de serviço vem de
  `POST /api/voice/tts`. A velocidade fica no aparelho.
- **Sessão de áudio.** Nada muda antes do toque em Ouvir. Lendo: `READING_MODE` (toca no silencioso, pausa os
  outros apps). No fim, ao parar ou ao sair: `setIsAudioActiveAsync(false)` (avisa os outros apps) e `IDLE_MODE`.
  Pausado, a sessão continua do app. O microfone espera a devolução antes de gravar, e `end()` não mexe no modo
  com uma gravação em andamento.
- **Rapidez.** Cada botão de ouvir assina só o próprio estado, e a barra é quem acompanha a leitura: a lista não é
  redesenhada.

## Conversa com IA (etapa 1, 2027-01-01)

Conversa comum com um modelo, sem terminal. O PC responde pelas contas já logadas nele (Claude Code, Codex), pelos
provedores do Claude Studio (`Provider.tipo`) ou com uma chave de API, guarda a conversa e
controla o gasto; o app mostra. Contrato e regras de dinheiro: `bethstudio-web/docs/phone-ia-api.md`.

Pronta para usar: **Conversar com IA** fica sempre no topo da lista, e no PC vem ligada (dá para desligar em
Configurações → Celular). Sem conta nem chave no PC, o app diz o que fazer; o aviso de cada empresa aparece uma vez.

```
src/ia/api.ts           rotas /api/phone/ia/*; codeOf = código da recusa do PC, unreachable = sem PC
src/ia/conversation.ts  uma conversa: ler, enviar, acompanhar, retomar, parar, gerar de novo
src/ia/directory.ts     lista, catálogo, consentimento; choose = qual modelo usar
src/ia/local.ts         cópia das 50 mais recentes, rascunhos e envio sem confirmação, por servidor
src/ia/texts.ts, report.ts   frases, valores e denúncia
src/ui/ia/              telas
```

- **Envio.** Gravado no aparelho com um id antes de sair. Sem resposta, o app repete o **mesmo id** por uns 7 s e
  para. Depois disso só a pessoa envia: nada sai horas mais tarde sozinho. Ao reabrir, o app procura o id na
  conversa do PC (`envio`) antes de oferecer **Enviar de novo**.
- **Resposta.** Busca com espera de 20 s a partir do último evento. Em segundo plano o app não pede nada; a
  resposta continua no PC.
- **Ferramentas.** Os eventos `uso`, `pedido` e `respondido` viram `using` e `asks` no estado da conversa. O cartão é o
  do chat nativo (`ui/chat/PermissionCard.tsx`) com a mesma proteção (`chat/permission.ts`): um pedido por vez, 600 ms
  antes de aceitar toque, uma resposta por pedido. **Permitir nesta conversa**
  só aparece se o pedido traz `sessao: true`. O envio leva `permissoes: true`: sem isso o PC nega sozinho.
- **Duas telas.** Parada na tela, a conversa pergunta a cada 6 s se algo mudou (`tenho=<marca>`). Escrita em cima
  de versão velha volta para o campo, e a conversa recarrega.
- **Modelos.** A lista completa (`catalogo?todos=1`) só é pedida ao abrir a escolha. Se a origem da conversa está em
  `indisponiveis` (sem cota, por exemplo), o app não troca de empresa sozinho: a pessoa escolhe.
- **Consentimento.** `ConsentSheet`, por empresa e por aparelho, conferido de novo no PC. O texto comum é do app; país,
  treino e idade vêm do PC em `avisos`. Provedor novo só com texto: nada muda no app. `CONSENT_VERSION` é até onde o
  app sabe mostrar; cada provedor pede a versão dele. Um app anterior aos avisos não consegue aceitar os provedores
  que os têm: o PC responde para atualizar o aplicativo.
- **Provedores.** Lista, modelos e preços vêm do catálogo do PC (`bethstudio-web/docs/phone-ia-provedores.md`).
- **Ditado.** `Take.chat` guarda a conversa: esse texto não cai sozinho num terminal. Sem a correção por IA do PC,
  que mandaria o texto a mais uma empresa.
- **Privacidade no aparelho.** **Guardar neste celular** (⋮ da lista de conversas) apaga as cópias ao desligar.
  Trocar de servidor apaga tudo (`wipeIa`). As cópias ficam no AsyncStorage, sem cifra própria.
- **Denúncia.** O destino é `expo.extra.iaReportUrl` no `app.json` (HTTPS; recebe `POST` JSON com `motivo`,
  `trecho`, `comentario`, `provedor`, `modelo`, `app`). Vazio, a tela diz que nada será enviado.
- **Fora desta etapa.** Demonstração com respostas prontas, imagens, arquivos, editar mensagem, instruções do
  sistema, exportar, modelos locais e assinaturas.

## Demonstração e assinatura (app 1.0.0, 2026-12-11)

**Demonstração.** Escolhida a forma mais fiel com menos risco: a própria
página do celular (`bethstudio-web/frontend/src/phone`), empacotada no app,
com um servidor de mentira que roda dentro da página
(`frontend/src/phone/demo/server.ts`: responde ao `/ws` e ao `/api` com
terminais, telas, conversa e sugestão de exemplo; `install.ts` troca o
`WebSocket` e o `fetch`). Telas nativas novas teriam de copiar a página e
ficariam diferentes dela; trocar a API dentro da página reaproveita tudo e
não muda nada na página servida pelo PC (o código da demo só entra no
build `phone-demo.html`). `corepack pnpm build:phone-demo` (em
`bethstudio-web/frontend`) gera um HTML único, com JS, CSS e a marca
embutidos, em `src/demo/demoPage.generated.ts` (commitado; o build do iOS
não precisa do frontend). O app abre esse HTML com `baseUrl`
`http://localhost/`, o que põe a página no modo "local" (sem Sair, sem aviso
de PC desligado). `DemoShell` põe a faixa fixa de demonstração com Sair e
atende o microfone: grava de verdade com `expo-audio`, apaga o arquivo ao
parar, mostra o selo da fila e coloca um texto de exemplo no campo. Nada
sai do aparelho. `bethstudio://demo?lang=pt|en&shot=list|terminal|chat|voice`
abre telas fixas. Para automatizar as capturas da loja no simulador use os
argumentos de inicialização `-bethDemoShot <tela> -bethDemoLang pt|en`
(`app/index.tsx`), porque o link pede confirmação do sistema.

**iOS 27: ciclo de vida por cenas.** Compilado com o SDK do iOS 27, o app sem
`UIApplicationSceneManifest` fecha ao abrir. `plugins/withSceneLifecycle.js`
(rodado pelo `expo prebuild`) declara a cena com `EXExpoAppSceneDelegate` (do
Expo 57) e faz o `AppDelegate` gerado expor a fábrica do React Native
(`ExpoReactNativeFactoryProvider`) em vez de criar a janela. Se o template do
`AppDelegate` mudar numa versão nova do Expo, o prebuild para com erro: revise o
plugin (ou remova-o, se o template já trouxer a cena).

**Assinatura.** `src/billing/access.ts` tem a regra (pura, testada):
demonstração sempre livre; conectar ao PC (QR code, Entrar, link
`bethstudio://pair` e abrir um app já conectado) exige Beth Studio Pro ativo
ou no teste grátis; só no iOS. `src/billing/store.ts` fala com a App Store
pelo `expo-iap` (StoreKit 2): `getAvailablePurchases` com só os itens ativos,
`verifyPurchase` (verificação local do StoreKit 2; só um "não" explícito
derruba o acesso), compra por `requestPurchase` e `finishTransaction` no
ouvinte, `restorePurchases`, `deepLinkToSubscriptions`. Sem servidor da MCU.
No `AsyncStorage` fica só o estado e a data de fim, para abrir sem rede até
o fim do período pago. Quem compila o próprio app desliga tudo isso com
`EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD=1` (`SELF_BUILD`; veja o `README.md`). `src/ui/Paywall.tsx` é a tela de assinatura (pt/en).

## Testes

`npm run verify` = `tsc --noEmit` + `eslint --max-warnings 0` + `jest`. Os
testes cobrem a lógica pura: lista nativa (estado, linhas, rotas, sessão,
WebSocket com socket e relógio de mentira, preferências e cores), cópia de
`src/shared` igual à fonte, domínio, política de nova tentativa, fila
(estados, atrasos, recuperação), envio por trechos, escolha do arquivo gravado,
gravação em trechos (gravador falso), cliente HTTP (login, cookie, 401,
tradução de erros), texto dos cartões e scripts injetados (executados num
navegador falso). **Nada disso substitui testar num aparelho** (veja
`CHECKLIST.md`).

## Cookie duplicado no WebSocket do iOS (2026-12-31)

O `RCTWebSocketModule` do React Native monta o pedido com os cookies do
`NSHTTPCookieStorage` e depois **soma** os cabeçalhos do app (`addValue`). Se o
sistema já guarda `bethstudio_phone`, o PC recebe
`bethstudio_phone=A,bethstudio_phone=B`. O PC lia isso como uma sessão só e
recusava: a lista nativa ficava em "Sem conexão com o PC", enquanto a grade (a
página, com a conexão dela) funcionava. `phoneTokens`
(`bethstudio-web/phone_auth.go`) confere cada sessão do pedido. Recusa no `/ws`
do celular sai no `events.log`: `WS recusado tipo=celular motivo=...`.

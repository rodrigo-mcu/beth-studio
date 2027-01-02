# Checklist para testar no aparelho

Faça num Android e num iPhone, build `android-apk` / TestFlight:

- [ ] Primeira abertura: domínio inválido (`http://`, IP) é recusado; senha
  errada mostra erro; senha certa abre o web app já logado.
- [ ] Microfone: o sistema pergunta uma vez; fechar e abrir o app **não**
  pergunta de novo. Botão de microfone do **web app** não pergunta de novo no
  iOS (`mediaCapturePermissionGrantType="grant"`).
- [ ] Gravar 10 s, parar: texto chega ao campo; a lista fica vazia.
- [ ] Gravar 5 min (duas trocas de trecho): conferir se o texto vem completo e
  **se há falha de áudio na troca de trecho** (risco conhecido).
- [ ] Gravar 30 s e **matar o app** (deslizar para fechar): ao reabrir, o
  trecho aparece na lista e é enviado.
- [ ] Gravar e travar a tela: a gravação continua (iOS: modo de áudio em
  segundo plano; Android: serviço em primeiro plano com notificação). **Risco**:
  não validado; a Apple pode questionar `UIBackgroundModes: audio` numa
  revisão pública (para TestFlight/App Personalizado, justifique como ditado).
- [ ] Desligar o Wi-Fi/dados, gravar, ligar de novo: reenvio imediato
  (`expedite`), contagem regressiva "tentando de novo em N s" na lista.
- [ ] PC desligado/proxy fora: página mostra "Sem conexão com o servidor" e
  recarrega sozinha quando volta.
- [ ] Bloquear 2 min e voltar: terminal reconecta rápido (vigia do web app
  acordado por `online`/`visibilitychange`).
- [ ] Forçar falha (parar o `bethstudio-web` do PC de teste, **nunca o do
  usuário em uso**): 6 tentativas, depois os três botões; **Baixar** abre a
  folha de compartilhamento com o `.m4a`.
- [ ] Texto pronto sem terminal aberto: aviso "Abra um terminal", texto na
  lista; **Colocar no campo** funciona depois.
- [ ] Servidor recusando o formato: se `/api/voice/transcribe` responder 415
  para `audio/mp4`, o `allowedAudio` do Go (`voice.go`) já lista `audio/mp4`; se
  o provedor de voz rejeitar `.m4a` de 16 kHz mono, trocar `sampleRate` em
  `src/voice/service.ts`.
- [ ] Android: o login por cookie. O app lê o `Set-Cookie` do `fetch` do React
  Native e manda o `Cookie` explicitamente. **Se o `Set-Cookie` não vier na
  resposta em algum aparelho/OS**, o envio acusa "O servidor não devolveu a
  sessão"; a alternativa é fazer o envio pelo WebView (ponte `postMessage`).

Chat nativo (já vem ligado; desligando **Abrir agentes no chat** no ⋮ da lista, os terminais abrem no Terminal):

- [ ] Abrir um Claude com conversa longa: abre no fim, sem pular. Rolar para cima carrega as anteriores; com o
  agente escrevendo, o texto que está sendo lido não se mexe; **Ir ao fim** volta.
- [ ] Teclado: o campo fica logo acima dele (iPhone com e sem botão, Android com navegação por gestos), cresce
  com o texto e some com o gesto. Enviar com a correção automática pendente não deixa texto no campo.
- [ ] Enviar e voltar logo para a lista; enviar no modo avião (Não enviada, Tentar de novo); enviar, ir para o
  segundo plano e voltar: a mensagem chega uma vez só.
- [ ] Ditar: o texto cai no campo e o áudio sai da lista. Parar a gravação num terminal e abrir outro: o texto
  espera no primeiro. **Com o YouTube tocando**, abrir o app e o chat não para o vídeo.
- [ ] Permissão com comando longo: rola até o fim, Negar e Permitir respondem uma vez; com o cartão aberto, a
  mensagem não vai. Com o teclado aberto, os dois botões continuam à vista.
- [ ] **Parar** interrompe o agente. Terminal comum abre no Terminal.
- [ ] Seletor **Chat | Terminal**: um toque, sem sobrepor o relógio; o texto não enviado aparece do outro lado;
  teclado aberto nos dois lados; Voltar (botão, gesto,
  Voltar do Android) retorna ao chat nativo, e de lá à lista.
- [ ] Temas claro, escuro e um extra; A− e A+; VoiceOver na conversa (a lista é invertida).
- [ ] **Colar**: texto copiado em outro app entra no cursor, **sem** o alerta "Permitir colar"; um print vira
  miniatura, sobe e o agente o recebe; sem nada copiado, aparece o aviso.
- [ ] **Copiar** na mensagem sua, na resposta e no bloco de código: colar em outro app traz o texto original.
- [ ] **Com música ou YouTube tocando**, abrir o chat não para nada; **Ouvir** pausa o outro app; ao terminar, parar ou
  sair da conversa, a música volta.
- [ ] Ouvir com a voz do aparelho e com uma voz de serviço, no silencioso e com fone: Pausar, Continuar, velocidade
  (1,5× e 2× soam naturais?), outra resposta, segundo plano.
- [ ] Ouvindo, tocar no microfone: a leitura para, a gravação sai limpa; depois dela, Ouvir funciona de novo.

Conversa com IA (com chave de API de teste e limite baixo no PC):

- [ ] **Conversar com IA** aparece no topo da lista sem ativar nada, no app nem no PC.
- [ ] Com o Claude Code e o Codex logados no PC: **Claude (sua conta)** já vem escolhida e **ChatGPT (sua conta)** está na
  lista, sem configurar nada. Sair da conversa por 1 min e voltar: a resposta seguinte continua rápida.
- [ ] Procurar um modelo num provedor com centenas deles, com o teclado aberto.
- [ ] Dez mensagens, pelo servidor próprio e pela Cloudflare, no iPhone e no Android: o texto chega aos poucos, sem
  pular; lendo mais acima, a tela não se mexe.
- [ ] Modo avião por 30 s no meio da resposta; fechar o app à força no meio: ao voltar, o texto está inteiro.
- [ ] Primeiro envio a cada empresa mostra o aviso; **Agora não** não envia.
- [ ] Parar, copiar, gerar de novo, renomear, apagar; apagar num aparelho some do outro.
- [ ] Ditar na conversa e sair antes da transcrição: o texto espera nela e não entra num terminal.
- [ ] Teclado com as folhas de modelo, nome e denúncia abertas; VoiceOver e TalkBack.

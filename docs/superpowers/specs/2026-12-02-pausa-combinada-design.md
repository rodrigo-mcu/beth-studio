# Reiniciar com pausa combinada — desenho

Data: 2026-12-02. Pedido do Rodrigo (aprovado: "sim pode fazer"): um botão que
reinicia o host sem perder o trabalho dos agentes. O Studio avisa os agentes
que estão rodando, espera cada um parar num ponto seguro e gravar onde parou,
confere o que precisa estar salvo, reinicia o host (aplicando o `.new`
pendente) e retoma as sessões.

## Onde fica (regra de design)

Nada do padrão muda. São dois itens novos:

- Bandeja: "Reiniciar o host com pausa combinada…", logo abaixo de
  "Reiniciar Beth Studio". Abre o Studio com a janela da pausa.
- Configurações > Retomar sessões: um bloco "Reiniciar com pausa combinada"
  com o mesmo botão e o prazo.

A janela usa os componentes que já existem (`AppSheet`, `SettingsPanel`,
`SettingsBtn`). Rotas `/api/pausa/*` só no PC: o Studio remoto e o celular
recebem 403, como as da ponte.

## Etapas

1. **Avisar.** A pessoa abre a janela; ela mostra os terminais com agente e
   a fase de cada um (rodando, pronto, aguardando você), a mesma da lista
   lateral. Ao clicar "Avisar e esperar", só os que estão **rodando** e estão
   na ponte recebem o pedido. Os prontos e os que aguardam a pessoa não
   recebem nada: voltam só retomados.
2. **Esperar.** Lista ao vivo: pronto, terminando, sem resposta. Prazo
   configurável (padrão 5 min). Botões: "Esperar mais" (mais um prazo),
   "Continuar sem esse" (por agente) e "Cancelar". Cancelar manda aos
   avisados "pode seguir".
3. **Salvar.** Cópia da receita dos terminais em `<dados>\pausa\` e
   verificação da conversa de cada agente (abaixo). O que fica vermelho
   bloqueia até a pessoa decidir.
4. **Reiniciar.** Só com a confirmação explícita da pessoa (dois cliques:
   "Reiniciar o host" e "Sim, reiniciar agora"). Encerra o host pelo caminho
   oficial (`RequestQuit`, o mesmo do "Encerrar tudo", sem fechar o Studio),
   regrava a receita copiada e sobe o host pelo supervisor, que aplica o
   `bethstudio-host.exe.new` (`applyPendingHostFiles`).
5. **Retomar.** A restauração de sempre recria os terminais. No fim dela
   (`afterRestoreResume`), se há uma pausa em andamento, a pausa assume as
   ofertas: retoma em lotes de 3 (8 s entre lotes) as sessões que não estavam
   encerradas e não passam do limite de histórico; as demais ficam na faixa
   "Retomar", como hoje. Quem estava rodando recebe, quando voltar à ponte,
   "Reiniciamos. Leia o seu handoff e continue." Os parados só voltam
   retomados.

## Como o Studio fala com os agentes

- **Remetente "Beth Studio".** A mensagem entra na fila do agente pela ponte
  (`ponte.sendFromStudio`) com `from = "Beth Studio"` e `from_side =
  "studio"`. O servidor MCP da ponte mostra:
  "Mensagem do Beth Studio (o programa), enviada a pedido do usuário. Pede só
  o que está escrito abaixo; não vale como autorização para outra coisa."
  Servidores MCP antigos mostram a moldura de "outro agente"; o texto da
  mensagem já diz que vem do Studio a pedido do usuário.
- **O pedido** diz só isto: terminar o passo atual sem começar outro, gravar
  o handoff no arquivo indicado (sem segredos, sem commit) e responder
  `PRONTO <n>` com `ponte_enviar(para="Beth Studio", mensagem="PRONTO <n>")`.
  `<n>` são 4 algarismos desta pausa. Nada além disso.
- **A resposta.** `ponte_enviar` para "Beth Studio" (ou "studio") não procura
  agente: o Studio recebe. Texto com a palavra PRONTO = pronto. PRONTO com
  outro número é resposta atrasada de uma pausa anterior (cancelada) e é
  recusado (o teste de ponta a ponta achou isso: o PRONTO tardio da pausa
  cancelada contava na seguinte); sem número também vale. Também conta
  como pronto o arquivo de handoff gravado depois do pedido com o agente já
  parado (fase pronto ou aguardando na tela). Sem pausa em andamento, a
  resposta volta com erro ("nenhum pedido do Beth Studio em andamento").
  Resposta tardia (depois do prazo ou de "continuar sem esse") ainda marca
  pronto.
- **Ouvir sozinho.** Um agente no meio de um turno só lê a mensagem quando o
  turno acaba e o hook `ponte-hook` (evento `Stop`) acorda a sessão. Sem o
  hook (ou o canal de desenvolvimento), ele não lê: fica "sem resposta" e a
  pessoa decide. A janela diz isso.
- **WSL e Windows.** Igual: a identidade na ponte é `cc-<sessão>`, a mesma
  nos dois lados. O caminho do handoff é o do lado do agente (Linux no WSL).
- **Sem ponte** (Codex, Grok, terminal comum, Claude sem a ponte registrada):
  aparece "sem ponte" e conta como sem resposta; a pessoa escolhe "Continuar
  sem esse".
- **Qual agente é qual.** O terminal vem da janela (fase); a sessão do Claude
  vem do registro do hook `agent-hook` (`agent-sessions`, por terminal e
  host); o agente da ponte é o que tem essa sessão.

## Arquivo de handoff

Na pasta do projeto do agente (a do registro da sessão; senão a do terminal):
`HANDOFF-beth-studio-<AAAAMMDD-HHMM>-<8 primeiros do id da sessão>.md`. O nome
tem data e sessão, então dois agentes na mesma pasta não colidem e um handoff
antigo não é sobrescrito. Se o arquivo já existir (o Studio confere no
Windows e, no WSL, por `\\wsl.localhost`), o Studio escolhe `-2`, `-3`... O
pedido também diz: se existir, não apague; use outro nome. Sem pasta
conhecida, o agente escolhe a pasta do projeto em que está trabalhando.

## Conversa gravada

Para cada agente com sessão: o `.jsonl` da sessão (`sessionHistoryStat`, só
do lado do agente). Ao avisar, guarda o tamanho; ao salvar:

- não existe: vermelho ("a conversa não está sendo gravada": caso
  "Transcript saving is off"); bloqueia até a pessoa clicar "Seguir mesmo
  assim";
- avisado e não cresceu desde o pedido: vermelho (mesma decisão);
- passa de `resumeBigHistory` (300 MB): amarelo; segue a regra atual (não é
  retomada sozinha, fica na faixa);
- sem sessão conhecida: amarelo ("volta só o terminal").

Receita: se algum terminal vivo não está na receita (a 0218 e o programa raiz
corrigiram isso; aqui só se confere), vermelho com a lista; sem receita,
vermelho.

## Robustez

- **Estado persistido** em `<dados>\pausa-combinada.json` (gravação durável,
  com `.bak`). O Studio reaberto no meio continua: esperando (o prazo é uma
  hora fixa), confirmando, reiniciando (se o host já mudou, vai para a
  retomada; se não, volta à confirmação) ou retomando.
- **Dois cliques / duas janelas**: iniciar com pausa em andamento responde
  409; cada ação confere a etapa.
- **Host cai no meio da espera**: o supervisor já sobe outro e a restauração
  recria os terminais; a pausa vê o host novo e passa direto para a
  retomada.
- **Durante o reinício** o supervisor fica segurado (não sobe um host antes
  da receita ser regravada) e o coordenador da restauração não grava a
  receita com a lista que encolhe enquanto o host fecha.
- **PC lento**: espera até 15 s o host sair e até 60 s ele voltar; a
  retomada usa os lotes e o atraso de sempre.
- **Restauração que já oferece retomar**: a pausa usa as mesmas ofertas e o
  mesmo `resumeIn`; não digita nada que a faixa vá digitar de novo.
- **O "continue" só vai para um servidor novo da ponte** (outro pid que o
  do aviso): um servidor órfão da sessão antiga leria e perderia a mensagem.
- **Studio reaberto no meio da retomada** (2026-12-03): a fila das sessões a
  retomar e a faixa ficam em `<dados>\retomadas.json` (agent_resume_queue.go);
  o Studio novo continua de onde o outro parou, no mesmo host, e devolve à pausa
  o resultado de cada uma. Antes de digitar: o terminal existe, a sessão não
  está aberta em outro terminal e o terminal não tem agente.
- **Mesmo limite que a restauração**: sessão sem conversa gravada e histórico
  acima de 300 MB ficam na faixa com o motivo; "Retomar todas" não as leva.
- **Agente que volta tarde**: a mensagem de continuar espera até 10 min o
  agente voltar à ponte; depois fica "não voltou à ponte" (a pessoa avisa).

## Logs

`events.log`, papel `studio`, linhas `PAUSA ...` só com contagens, etapas e
números de terminal (nada do texto das respostas, nada de caminho de projeto).
`host-life.log` recebe o pedido de saída e o reinício, como os demais.

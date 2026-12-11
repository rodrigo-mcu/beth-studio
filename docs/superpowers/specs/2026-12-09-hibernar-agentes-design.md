# Hibernar agentes parados — desenho

Data: 2026-12-09. Pedido aprovado pelo Rodrigo. Motivo: cerca de 40 agentes
abertos; em 2026-11-29 o PC chegou a 676 processos e travou. Inspirado na
hibernação do ORCA (https://orca.dev/docs/agents/hibernation): um agente que
terminou o turno, ninguém está vendo e ficou parado muito tempo tem o processo
encerrado; o terminal continua; ao voltar ao terminal o agente é relançado com
a mesma sessão.

Opcional e **desligado por padrão**: Configurações > Sessões e processos >
Hibernar agentes parados. Nada do desenho padrão muda (regra de design): com a
opção desligada não há faixa, item de menu nem verificação nenhuma.

## Quem hiberna

Só o **Claude Code**. O Codex fica de fora nesta versão: o Studio não sabe o
id da sessão do Codex por terminal (o gancho `agent-hook` só existe para o
Claude) e não confere o fim do turno no transcrito dele. Sem sessão conhecida
não há como voltar; por isso a opção do Codex aparece desligada, com o motivo.

## Regra "pode hibernar?" (função pura `hibDecide`, testada)

Hiberna só se **todas** valerem, a cada verificação, sem interrupção por
N minutos (padrão 30, de 5 a 1440):

1. Opção ligada; o terminal não está na lista "nunca hibernar" (por terminal
   e por sessão).
2. Agente reconhecido pelo processo (`claude`) no terminal, um só, com o
   terminal pelo `WEZTERM_PANE`.
3. Sessão conhecida e retomável: registro aberto do gancho `agent-hook` para
   este terminal no host atual, o `.jsonl` da sessão existe e não passa de
   `resumeBigHistory` (300 MB). No Windows, a sessão que o próprio Claude
   registrou para o processo (`~/.claude/sessions`) tem de ser a mesma.
4. Fim do turno confirmado por **duas fontes que concordam**:
   - a janela (fase "pronto", a mesma da fila de mensagens, com a tela à
     vista: prompt vazio ou só a sugestão `Try "…"`, nada de pedido de
     permissão ou escolha, nada no rodapé falando de tarefa em segundo plano,
     shell, agente rodando ou "esc to interrupt"). A janela só recebe a tela
     dos 16 terminais que observa (`MAX_WATCH`); para os outros, o próprio
     Studio lê a tela pela ponte (`hibernate_screen.go`, a mesma leitura de
     "procurar no conteúdo da tela"), com o mesmo critério (porte em Go,
     casos comuns em `frontend/tests/fixtures/hib_screens.json`), só quando
     todo o resto já vale e só falta a tela: no máximo uma leitura (até 6
     terminais) a cada 20 s, e cada terminal no máximo a cada 5 min. O
     relógio conta com leituras espaçadas; uma leitura "ocupado" ou outra
     trava o zeram, e antes do `/exit` uma leitura na hora (até 6 s) confirma.
     O texto da ponte tem cores (SGR) e passa sem os escapes pelo critério
     (antes, a borda colorida da caixa impedia confirmar até os observados).
     Telas do Claude Code atual: a borda de cima pode ter o nome da sessão no
     fim; o texto esmaecido (SGR 2) na linha da caixa é a sugestão de prompt e
     sai antes do critério; o atalho `← N agents` (os agentes em segundo plano
     da máquina, `~/.claude/jobs`, o mesmo número em todas as sessões) não
     conta, mas as linhas de subagente do painel aberto (`◯ …`) contam;
   - o transcrito: o último registro da conversa principal (fora os de
     subagente) é a resposta do assistente com `end_turn`/`stop_sequence` ou
     o `turn_duration` do sistema. Pergunta ou resultado de ferramenta no fim
     = turno aberto.
   O `.jsonl` e a pasta de subagentes da sessão (`<sessão>/`) sem gravação
   há N minutos.
5. Ninguém olhando: o terminal não está em primeiro plano em nenhuma página
   ligada ao Studio (a janela principal, uma janela destacada, o Studio
   remoto); não está sendo olhado pelo celular nem pelo Studio remoto (nem em
   segundo plano); nenhum chat do agente lendo esse terminal.
6. Nada esperando por ele: sem mensagem na fila de mensagens da sessão; sem
   mensagem guardada para ele na caixa da ponte; sem aviso do agente pedindo
   decisão (permissão, aprovação, escolha). O sino sem texto de "terminei" não
   conta: ele liga o "aguardando você" justamente quando o turno acaba; o
   pedido de permissão some com a caixa de entrada da tela e deixa o turno
   aberto no transcrito.
7. Sem filhos ativos do agente (processo, a cada 15 s): conta como ativo
   todo filho que é shell (`bash`, `sh`, `pwsh`...) ou está debaixo de um, todo
   outro agente, e todo filho que começou mais de 90 s depois do agente (MCP
   reconectado, ferramenta). Não contam: os servidores MCP que subiram junto
   com o agente, `conhost`, e o gancho do próprio Studio (`bethstudio-*`, com o
   shell que só o embrulha). Na dúvida (leitura de processos falhou ou
   velha), não hiberna.
8. Volta ao shell garantida: o pai do agente é um shell interativo do
   terminal (`pwsh`, `powershell`, `cmd`, `bash`...) sem `-c`/`-Command`/`/c`
   (com `-NoExit` ou `/k` vale). Um terminal aberto direto no `claude` fecharia
   ao sair: esse nunca hiberna.
9. Linha de comando conhecida: as opções do `claude` original são todas de uma
   lista conhecida e com valores simples (`--model`, `--permission-mode`,
   `--dangerously-skip-permissions`, `--add-dir`, `--mcp-config`,
   `--settings`, `--fallback-model`, `--verbose`, `--ide`, `--chrome`,
   `--strict-mcp-config`...). `--resume`/`-r`/`--continue`/`-c`/`--session-id`/
   `--fork-session` e o texto inicial são trocados pelo `--resume` da sessão.
   Opção desconhecida ou valor com espaço/aspas = não hiberna.
   Exceção (2026-12-10): `--append-system-prompt-file <arquivo>` do "Papéis de
   agentes" volta entre aspas quando o arquivo é `<dados>/papeis/i-<16 hex>.md`
   (caminho do Windows ou `/mnt/<letra>/...` do WSL), sem aspas, `$`, crase,
   `%`, `!` nem apóstrofo, e o arquivo existe; qualquer outro arquivo = não hiberna. O
   Codex não hiberna, então o `-c developer_instructions=...` dele não entra.
10. Limites: no máximo 2 hibernações por minuto e uma de cada vez.

## Como encerra

1. Guarda o estado (terminal, sessão, comando de volta, pasta, lado) em
   `<dados>\hibernados.json` (gravação durável com `.bak`) **antes** de
   digitar qualquer coisa.
2. Digita `/exit` e, 300 ms depois, Enter (como o "Retomar" digita).
3. Confere que voltou ao shell: uma leitura de processos feita depois do
   `/exit` sem `claude` no terminal e o terminal ainda vivo. Até 60 s.
4. Não voltou: desiste ("não hibernou", aviso na faixa), não digita mais nada
   e não tenta de novo nesse terminal até a pessoa olhar o terminal. Nunca
   mata processo, nunca mexe no host.

Enquanto o agente sai e volta, o Studio recusa o que a pessoa digita nesse
terminal (menos Ctrl+C), com o aviso "o Claude está voltando": o texto não cai
no shell.

## Como volta

Gatilhos: o terminal aparece em primeiro plano em qualquer página (janela
principal, janela destacada, celular, Studio remoto) ou no chat; chega
mensagem para a sessão na fila ou na caixa da ponte.

1. Confere: o terminal existe, não há agente nele, a sessão não está aberta em
   outro terminal.
2. Digita (como o "Retomar") `cd` para a pasta da sessão quando preciso e o
   comando: o modelo de "Retomar sessões" (`claude --resume {id}`) mais as
   opções originais guardadas. Depois Enter.
3. Espera o `claude` aparecer no terminal (até 90 s) e mais 4 s para a caixa de
   entrada subir. Só então o terminal volta a aceitar digitação; a fila manda
   a mensagem quando a fase fica "pronto", como sempre; a ponte entrega quando
   o agente volta a ela.
4. Falhou: aviso claro na faixa ("o Claude não voltou: …; o terminal ficou no
   shell"), nada é digitado no shell, a digitação é liberada. A sessão
   continua na lista de "Retomar sessões"; a pessoa pode digitar o comando.

As automações nunca digitam num terminal sem agente (reaproveitam só terminal
com agente): um terminal hibernado não é reaproveitado; elas abrem um novo,
como já fazem.

## Interface (só com a opção ligada)

- Configurações > Sessões e processos > **Hibernar agentes parados**:
  interruptor (desligado), minutos (30), Claude (ligado quando a opção liga),
  Codex (indisponível, com o motivo), e quantos estão hibernados agora.
- Faixa no terminal hibernado: "Hibernado — volta ao abrir" (há quanto
  tempo, com "Voltar agora"); "Voltando o Claude…"; "Não hibernou: …" e "O
  Claude não voltou: …" com "Dispensar".
- Menu do terminal (botão direito): "Nunca hibernar este terminal" (marca e
  desmarca).

## O que fica de fora (por segurança)

- Codex e os demais agentes (sem sessão conhecida por terminal).
- macOS: a leitura de processos usada aqui é a do Windows (Windows e WSL);
  no Mac nada hiberna.
- Terminal cuja tela não pôde ser lida (ponte fora, leitura falhou): sem
  confirmação da tela, não hiberna (motivo "sem leitura de tela").
- Variáveis de ambiente postas só na linha do comando (`X=1 claude`) não são
  repetidas; as do shell do terminal continuam, porque o shell não sai.
- Se o host reiniciar com um terminal hibernado, o estado é descartado (o id
  do terminal muda); a sessão aparece na faixa "Retomar" como encerrada.
- Subagente em segundo plano que não aparece em processo, no rodapé nem na
  pasta de subagentes não é visto; por isso o transcrito e essa pasta têm de
  estar parados há N minutos.

## Logs

`events.log` (papel `studio`): `HIBERNA pane=12 resultado=ok|nao_voltou_ao_shell`,
`HIBERNA acorda pane=12 motivo=tela|fila|ponte resultado=ok|falhou`, só
números e estados. `host-life.log`: "hibernar: agente do terminal #12
encerrado (sessão xxxxxxxx)" e "hibernar: terminal #12 retomado", com os 8
primeiros caracteres do id da sessão, como o "Retomar" já registra.

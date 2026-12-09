# Continuar quando o limite renova (2026-12-09)

Pedido aprovado pelo Rodrigo, inspirado na opção "esperar" do ORCA
(codex-hot-swap, changelog 2026-12-08). Quando um agente (Claude Code ou
Codex) num terminal **parou por limite de cota**, o Studio espera a hora em que
a cota volta e digita sozinho uma mensagem de continuar naquele terminal.

Não troca de conta, não mexe em credenciais, não contorna limite: só espera o
reset oficial e continua. **Desligado por padrão.**

## Onde liga

Configurações > Aparência geral > Avisos de agente, logo abaixo de "Avisar
quando parar por limite de uso":

- **Continuar quando o limite renova** (desligado);
- **Texto enviado** (padrão `continue`, até 200 caracteres, uma linha);
- **Margem depois da renovação** (padrão 2 min, de 0 a 30).

Preferência por navegador (localStorage `bethstudio-web.quota-resume`), como
os outros avisos. Funciona com ou sem o aviso de cota ligado (a detecção é a
mesma, `detectQuotaStop`).

## Como decide

Tudo no frontend do Studio (janela do PC), em funções puras
(`src/lib/quotaResume.ts`, testes em `tests/quotaResume.test.ts`) e um gancho
(`useQuotaResume` em `src/lib/quotaResumeHook.ts`).

1. **Gatilho.** A mesma leitura do aviso de cota: últimas 20 linhas da tela dos
   terminais com agente, `detectQuotaStop`. Só conta terminal cujo processo é
   `claude` ou `codex` (`agent_name`, detecção pelo processo: nunca um shell).
2. **Episódio.** Começa quando o terminal parado mostra o limite; termina
   quando o agente volta a trabalhar. Um plano por episódio.
3. **Hora de volta.** Primeiro a conta (medidor de limites, `/api/usage-limits`):
   se há uma única conta do mesmo provedor com janela de 5 h ou da semana em
   95% ou mais, vale o `resets_at` mais tardio dessas janelas. Senão, o texto da
   tela (`resets 3pm (America/Sao_Paulo)`, `15:00`, `Dec 12, 9am`, `try again at
   3:05 PM`, `try again in 2 hours 13 minutes`). Fuso entre parênteses é
   respeitado. Hora relativa conta a partir de quando o episódio começou. Hora
   desconhecida, ou absurda (passado, ou mais de 8 dias), = não faz nada (só o
   aviso que já existe).
4. **Quando.** `reset + margem`. Vários terminais no mesmo horário: um envio a
   cada 10 s, na ordem da hora.
5. **Conferência na hora** (com uma tela pedida naquele momento, no máximo 8 s
   de espera). Cancela, com aviso curto, se:
   - o terminal sumiu, ou o agente dele mudou (outro `agent_name`);
   - o limite não está mais na tela, ou o agente está trabalhando;
   - há pedido de permissão ou escolha na tela, ou o gancho diz que aguarda;
   - a pessoa digitou no terminal depois que o plano nasceu (teclas reais;
     relatórios de foco e de mouse não contam) ou há texto na caixa de
     entrada do agente (texto esmaecido de sugestão não conta);
   - não chegou tela nova a tempo.
6. **Envio.** Colagem (bracketed paste) do texto e Enter 300 ms depois, como a
   fila de mensagens e o "Falar". Notificação curta: "Claude · pasta: limite
   renovado, enviei “continue”."
7. **Sem laço.** No máximo 1 envio por episódio. Se o mesmo terminal parar por
   limite de novo em até 30 min depois de um envio, não agenda: só avisa
   ("parou de novo; não continuo sozinho de novo"). Se 3 min depois do envio a
   tela ainda mostra o limite sem trabalho, avisa que não voltou.

## Onde aparece

Selo discreto "Continua às 15:02" com um X para cancelar (um clique):

- no cabeçalho do terminal (ao lado do medidor de CPU/memória);
- na linha do terminal na barra lateral;
- no cartão da grade "Todos os terminais".

O estado vem de um pequeno armazenamento em memória
(`quotaResumeStore`, `useSyncExternalStore`), sem passar props pela árvore.
Cancelar vale para o episódio: o selo some e o Studio não agenda de novo até o
agente voltar a trabalhar.

## Janela escondida (bandeja ou minimizada)

A página continua rodando escondida (o Studio não usa `TrySuspend`, ver
`webview_power_windows.go`), mas o App para de observar as telas 3 s depois de
esconder. Escolha: resolver no frontend, sem mexer no Go.

- **Na hora de continuar**: o gancho volta a observar por alguns segundos,
  confere a tela nova e, se a janela continua escondida, pausa de novo.
- **Para perceber um limite novo** com a janela escondida: com a opção ligada
  e ao menos um agente, a cada 60 s observa por 4 s (amostra). Custo pequeno e
  só com a opção ligada.
- O Chromium segura timers de página escondida (até 1 por minuto depois de
  alguns minutos). Na prática a continuação pode sair até ~1 min depois da
  hora, e o espaçamento entre terminais vira ~1 min. Aceitável.
- Com o Studio fechado de vez ("Encerrar tudo") nada acontece.

## Limites conhecidos

- Planos ficam só na memória da janela: recarregar a página perde o plano; ele
  volta na próxima leitura da tela (com hora relativa recontada a partir dali,
  ou seja, mais tarde, nunca antes).
- Só no PC (a página do celular não agenda).
- Logs: nenhum texto de tela ou de conversa. Só o aviso na tela e a
  notificação, com o nome do terminal.

# Automações agendadas (2026-12-04)

Vem da comparação com o projeto ORCA, aprovada pelo Rodrigo. O usuário cadastra
um prompt para rodar sozinho em horário fixo, escolhendo agente, pasta de
trabalho e uma checagem antes de rodar. **Opcional e desligada por padrão**: o
interruptor global começa desligado e nenhum design padrão muda.

## Modelo

Cada automação (`automations.go`):

- `id`, `name`, `enabled` (liga/desliga cada uma);
- `prompt`: texto digitado pelo usuário (até 8000 caracteres). É o que vai ao agente, nada mais;
- `agent`: `claude`, `codex`, `opencode`, `cursor`, `grok` ou `gemini` (os mesmos ids de `agent_ident.go`);
- `shell_id` e `cwd`: onde abrir o terminal (mesma validação dos atalhos de `launchers.go`);
- `command`: opcional, a linha que inicia o agente (padrão: o nome do programa do agente);
- `reuse`: se ligado e houver um terminal já com esse agente, nessa pasta, esperando, o prompt vai para ele; senão abre um terminal novo;
- `schedule`: `cron` (5 campos), `every` (a cada N minutos), `daily` (HH:MM) ou `weekly` (HH:MM + dias);
- `precheck`: `none`, `command` (comando do próprio usuário, deve sair com código 0), `folder_free` (só se nenhum terminal usa a pasta) ou `agent_idle` (só se nenhum terminal desse agente nessa pasta está ocupado);
- `catchup_min`: janela, em minutos, para uma execução perdida ainda valer (0 = perdida nunca roda).

## Onde guarda

`%APPDATA%\bethstudio\automations.json` (gravação atômica com `.bak`, como a
fila de mensagens): `{enabled, max_per_hour, items, history}`. O histórico
guarda as últimas 100 execuções: id, automação, horário, origem
(`agenda`, `perdida`, `manual`), resultado (`ok`, `pulada`, `falhou`), motivo
curto e o número do terminal. Nunca guarda o prompt, a saída do precheck nem
a tela do agente.

## Agendador

Um laço no Studio olha as automações a cada 20 s, no fuso local.

- Cron: parser próprio de 5 campos (`*`, listas, intervalos, `/passo`; dia do mês e dia da semana combinam com OU, como no cron clássico).
- Perdidas: o Studio grava até onde já olhou (`last_tick`). Se a diferença para agora passa de 90 s (Studio fechado, PC dormindo), vale **no máximo uma** execução, a mais recente, e só se estiver dentro de `catchup_min`. Nunca dispara em massa.
- Trava: uma automação nunca roda duas vezes ao mesmo tempo; a segunda é registrada como `pulada`.
- Limite por hora: no máximo `max_per_hour` execuções que realmente começaram (padrão 6), somando todas as automações. Passou disso, `pulada`.
- Processos: com o total de processos do PC em nível urgente (`cpu_hogs.go`, 650 processos ou 120 consoles), nada dispara (`pulada`).

## Execução

1. Interruptor global ligado, trava, limite por hora e nível de processos.
2. Precheck. `command` roda no PC (cmd no Windows, sh no Mac), na pasta da automação quando ela existe aí, com prazo de 30 s (máx. 120 s); a saída é descartada. Qualquer outro resultado que não seja código 0 = `pulada`.
3. Terminal: reaproveita (`reuse`) ou abre pelo mesmo caminho dos atalhos (`hub.launch`), com o comando do agente.
4. **O prompt só é enviado depois que o Studio reconhece o processo do agente nesse terminal.** Se o agente não subir em 90 s, a execução é `falhou` e o prompt não é digitado: nunca cai num shell. O envio é uma colagem (bracketed paste) mais Enter, igual à fila de mensagens.

## Segurança

- O prompt é texto do usuário; o Studio nunca executa nada que venha da saída de um agente, nem usa essa saída para decidir algo.
- O precheck e o comando do agente são comandos do próprio usuário, e a tela de Configurações avisa isso claramente.
- A API (`/api/automations`) fica atrás do mesmo login das demais e é recusada para o Studio remoto e para o celular: só o Studio deste PC mexe nas automações.
- Log (`host-life.log`) só com id, nome, horário e resultado. Sem prompt, sem segredo.
- Modo somente leitura: nada roda.

## Falhas

Erro do host, WSL parado, pasta inexistente, agente que não sobe: execução `falhou` com o motivo no histórico. Não há repetição automática (a próxima é a do horário seguinte).

## Limitações

- O Studio precisa estar aberto (ou na bandeja) para o agendador andar.
- "Ocupado/ocioso" vem do aviso de espera do agente (`waiting`) que o host já envia; um agente sem esse aviso conta como ocupado.
- O precheck `command` roda no Windows/Mac, não dentro do WSL; para o WSL use `wsl.exe ...` no próprio comando.

# Chat do agente: Codex e OpenCode

Data: 2026-12-29. Pedido do Rodrigo: a conversa em mensagens, que só existia para o Claude Code, também para terminais com Codex e OpenCode, no Windows e no WSL, no PC (Balões, Fluido, Margem) e no celular. O Claude não muda.

## De qual terminal é cada conversa

O Claude diz a sessão por um hook. Codex e OpenCode não. Vale a prova que o processo deixa, colhida na leitura de processos de 15 s que o Studio já fazia (`chat_agents.go`). Nunca "o arquivo mais novo da pasta".

- **Terminal**: `WEZTERM_PANE` do processo.
- **Codex**: ele segura `<CODEX_HOME>/thread-writer-locks/<id>.lock`. `/new` abre outra trava e mantém a antiga; `/resume` recria a trava. A conversa atual é a trava mais nova que não é de subagente, e o arquivo `rollout-*-<id>.jsonl` leva o mesmo id. No WSL as travas vêm de `/proc/<pid>/fd`; no Windows, de `FileProcessIdsUsingFileInformation` (guardado por trava e hora de gravação).
- **OpenCode**: ele põe `OC | <título>` no terminal. O título é procurado no banco: vale a única sessão com ele na pasta do processo, a única no banco, ou a do `-s <id>` da linha de comando.

Sem certeza o estado é `sessao_ambigua` e nenhuma conversa aparece: dois agentes no mesmo terminal, agentes dos dois lados (Windows e WSL), dois títulos iguais na mesma pasta, título que não é do OpenCode (tmux, por exemplo), dados do OpenCode fora da pasta padrão, Codex sem trava. Sem `WEZTERM_PANE` não há botão do chat. Nesses casos o padrão "Chat" não tapa o terminal.

Trocar de conversa no Codex aparece em até 15 s (a leitura dos processos); no OpenCode, na consulta seguinte.

## Leitura

- **Codex** (`transcript_codex.go`): o mesmo leitor da cauda do Claude, com outro decodificador. A conversa sai dos `response_item`; dos `event_msg`, só começo e fim do turno, tokens, desfazer e edições feitas de dentro de um `exec`. Ficam fora as instruções injetadas, as mensagens de developer e o `encrypted_content`.
- **OpenCode** (`opencode_db.go`): formatos 1.x e 2.x; para cada sessão vale a tabela escrita por último. Acompanha a hora da última mexida, porque as partes são regravadas no lugar.
- **Só leitura**: `mode=ro` e `query_only`; sem `-wal`, `immutable`. Um teste confere que o banco e o WAL não mudam um byte.
- **WSL**: SQLite em WAL por `\\wsl.localhost` não é confiável. Quem abre o banco é o programa Linux da ponte (`opencode-leitor`), um processo por distro, fechado depois de 60 s sem uso. Ele confere antes se a distro está ligada e nunca liga uma parada.

## Janela

Mesma interface. Nome do agente certo nos balões; sem perguntas em painel, chip do Claude Studio nem porcentagem de contexto suposta (no Codex ela usa a janela que ele informa; no OpenCode só os tokens). O envio continua sendo colar e Enter no terminal. Parar no OpenCode manda Esc duas vezes, como ele pede.

## Limites

- macOS e Studio no Linux: só Claude, como antes.
- Codex: mensagem enviada com ele ocupado não fica gravada em disco até ele a ler.
- O programa Linux da ponte cresceu para cerca de 10 MB por levar o SQLite.

## Conferido ao vivo (2026-12-29)

- Servidor de modelo falso, configuração isolada, conversas inventadas. **Codex** no Windows e no WSL: conversa nova, mensagem de várias linhas, `/new` e ferramenta. **OpenCode 2.6.7** no WSL: resposta, mensagem na fila, conversa nova, dois Esc para parar e recusa com título repetido, com o leitor aberto pelo lançador do Studio.
- A fila do OpenCode fica em `session_inbox.payload` (não `data`): só o teste ao vivo mostrou o erro.
- Repetir: `TestChatAgentsLive` (variáveis no começo do arquivo). Tela: `frontend/dev/chat-preview.html?agent=codex|opencode&style=bubbles|fluid|margin`.
- Falta: OpenCode no Windows com o programa aberto, e o caminho completo com o Studio instalado e o celular real.

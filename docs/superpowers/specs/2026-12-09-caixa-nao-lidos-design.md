# Caixa de não lidos dos agentes (2026-12-09)

Aprovado pelo Rodrigo. Inspirado no ORCA (`orca.dev/docs/activity`,
`orca.dev/docs/notifications`): uma lista única de "quem precisa de mim",
para fazer a triagem de ~40 agentes sem abrir um por um.

## Onde

- Um botão com ícone de caixa de entrada e contador de não lidos na barra de
  abas, no mesmo grupo dos alertas (`alerts` da `TabBar`, ao lado do medidor
  de CPU). O clique abre um painel flutuante (mesmo padrão do `CpuHogsBell`).
- Liga em Configurações › Aparência geral › Avisos de agente, chave
  "Caixa de não lidos". **Desligado por padrão**: com ela desligada nada
  aparece e nada é observado (regra de design do `CONTRIBUTING.md`).
- A preferência fica em `bethstudio-web.notify` (`inbox: boolean`), junto dos
  outros avisos deste computador.

## Regras (lógica pura em `src/lib/inbox.ts`, testada em `tests/inbox.test.ts`)

- Fase de cada terminal com agente: a mesma da barra lateral
  (`agentChatPhase`: rodando / pronto / aguardando você).
- **Entra** um item quando a fase **muda** para:
  - `waiting` (vindo de qualquer outra fase) — "Aguardando você";
  - `ready` vindo de `running` — "Terminou o turno".
  E só se o terminal **não** está na tela naquele momento (aba ativa com o
  palco visível e a janela visível). Estado parado antigo (primeira leitura,
  F5) não entra.
- **Fica lido** quando o terminal passa a estar na tela, quando é aberto pelo
  painel, ou por "Marcar todos como lidos".
- **Sai** quando o agente volta a rodar, quando o terminal deixa de existir
  ou quando a sessão do agente muda (outro agente no mesmo pane).
- Ordem: não lidos primeiro; dentro deles, "aguardando você" antes de
  "pronto"; depois o mais recente primeiro. No máximo 100 itens.
- Contador: só os não lidos.

## Prévia

- No máximo 2 linhas curtas, sem markdown (cercas de código, `#`, `**`,
  crases e links viram texto simples).
- Sessão Claude conhecida: a última resposta do assistente, lida do
  transcrito pelo Go (`POST /api/chat/last {pane}` → `{state, session, text}`;
  leitura única da cauda, sem leitor permanente e sem ocupar o teto de
  leitores do chat). O texto nunca vai para log.
- Demais agentes (ou exe antigo sem a rota): as últimas linhas da tela do
  terminal, sem a moldura e o rodapé do TUI (`screenPreview`).

## Persistência

- `localStorage` `bethstudio-web.inbox`: itens por pane + sessão (sessão do
  Claude quando conhecida; senão o nome do agente), no máximo 100. Depois do
  F5 os itens de panes que não existem mais ou com outro agente são
  descartados.

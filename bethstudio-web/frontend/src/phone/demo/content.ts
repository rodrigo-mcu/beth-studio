// Conteúdo de exemplo do modo demonstração do app do celular (bethstudio-mobile,
// "Ver demonstração"). Nada aqui vem de um PC de verdade: terminais, telas e
// conversa são fixos, em português ou inglês conforme o idioma do aparelho.
// Pastas, nomes e comandos são neutros (sem usuário, máquina ou cliente reais).

export type DemoLang = "pt" | "en";

export interface DemoPane {
  pane_id: number;
  name: string;
  kind: string;
  kind_label: string;
  cwd: string;
  title: string;
  agent_name?: string;
  distro?: string;
  /** o agente espera a pessoa (vai para o topo, "Esperando você") */
  waiting?: string;
  screen: string;
}

export interface DemoChatTurn {
  kind: "user" | "assistant";
  text?: string;
  blocks?: { kind: "text" | "tool"; text?: string; tool?: string; brief?: string; result?: string }[];
}

export interface DemoContent {
  panes: DemoPane[];
  /** conversa em balões do terminal do Claude */
  chat: DemoChatTurn[];
  /** sugestão esmaecida da caixa do Claude Code (claude_input) */
  suggestion: string;
  /** resposta do terminal a uma linha digitada no celular */
  echo: (line: string) => string;
  /** resposta do agente a uma mensagem do celular */
  reply: (text: string) => string;
  /** texto de exemplo que a "transcrição" da demonstração põe no campo */
  dictated: string;
  launchers: { id: string; name: string; shell_id: string; cwd: string }[];
}

const CLAUDE_PT = `✻ Claude Code
  /home/dev/projetos/site

> deixe o botão "Assinar" acessível e rode os testes

● Vou ajustar o botão e conferir os testes.

● Update(src/components/Button.tsx)
  ⎿  3 linhas adicionadas, 1 removida

● Bash(npm test)
  ⎿  ✓ 42 testes passaram (1,8 s)

● Pronto: o botão ganhou rótulo e foco visível,
  e os 42 testes passaram. Faço o commit?

╭──────────────────────────────────────────╮
│ > sim, faça o commit                     │
╰──────────────────────────────────────────╯
  ? para atalhos`;

const CLAUDE_EN = `✻ Claude Code
  /home/dev/projects/site

> make the "Subscribe" button accessible and run the tests

● I'll fix the button and check the tests.

● Update(src/components/Button.tsx)
  ⎿  3 lines added, 1 removed

● Bash(npm test)
  ⎿  ✓ 42 tests passed (1.8 s)

● Done: the button now has a label and a visible
  focus ring, and all 42 tests pass. Commit it?

╭──────────────────────────────────────────╮
│ > yes, commit it                         │
╰──────────────────────────────────────────╯
  ? for shortcuts`;

const CODEX_PT = `>_ Codex  (pasta: ~/projetos/api)

› adicione paginação em GET /pedidos

• Lendo src/rotas/pedidos.ts
• Editando src/rotas/pedidos.ts  (+18 −4)
• Rodando: go test ./...
  ok  	api/rotas	0.412s

  Trabalhando (12 s • Esc para interromper)`;

const CODEX_EN = `>_ Codex  (folder: ~/projects/api)

› add pagination to GET /orders

• Reading src/routes/orders.ts
• Editing src/routes/orders.ts  (+18 −4)
• Running: go test ./...
  ok  	api/routes	0.412s

  Working (12 s • Esc to interrupt)`;

const WSL_SCREEN = `dev@pc:~/projetos/site$ git status
On branch main
Your branch is up to date with 'origin/main'.

Changes not staged for commit:
	modified:   src/components/Button.tsx

dev@pc:~/projetos/site$ ls
README.md  package.json  public  src  tests
dev@pc:~/projetos/site$ `;

const WSL_SCREEN_EN = WSL_SCREEN.replace(/projetos/g, "projects");

const PS_SCREEN = `PS C:\\demo> Get-ChildItem

    Directory: C:\\demo

Mode          LastWriteTime   Length Name
----          -------------   ------ ----
d----   11/12/2026   09:14          docs
d----   11/12/2026   09:20          src
-a---   11/12/2026   09:02     1204 README.md

PS C:\\demo> `;

export function demoContent(lang: DemoLang): DemoContent {
  const pt = lang === "pt";
  return {
    panes: [
      {
        pane_id: 1,
        name: pt ? "Claude · site" : "Claude · site",
        kind: "wsl",
        kind_label: "WSL",
        distro: "Ubuntu",
        cwd: pt ? "/home/dev/projetos/site" : "/home/dev/projects/site",
        title: "✻ Claude Code",
        agent_name: "claude",
        waiting: pt ? "O Claude pergunta se pode fazer o commit" : "Claude asks whether to commit",
        screen: pt ? CLAUDE_PT : CLAUDE_EN,
      },
      {
        pane_id: 2,
        name: pt ? "Codex · api" : "Codex · api",
        kind: "wsl",
        kind_label: "WSL",
        distro: "Ubuntu",
        cwd: pt ? "/home/dev/projetos/api" : "/home/dev/projects/api",
        title: "Codex",
        agent_name: "codex",
        screen: pt ? CODEX_PT : CODEX_EN,
      },
      {
        pane_id: 3,
        name: "Ubuntu",
        kind: "wsl",
        kind_label: "WSL",
        distro: "Ubuntu",
        cwd: pt ? "/home/dev/projetos/site" : "/home/dev/projects/site",
        title: "bash",
        screen: pt ? WSL_SCREEN : WSL_SCREEN_EN,
      },
      {
        pane_id: 4,
        name: "PowerShell",
        kind: "powershell",
        kind_label: "PowerShell",
        cwd: "C:\\demo",
        title: "PowerShell",
        screen: PS_SCREEN,
      },
    ],
    chat: pt
      ? [
          { kind: "user", text: 'deixe o botão "Assinar" acessível e rode os testes' },
          {
            kind: "assistant",
            blocks: [
              { kind: "text", text: "Vou ajustar o botão e conferir os testes." },
              { kind: "tool", tool: "Edit", brief: "src/components/Button.tsx", result: "3 linhas adicionadas, 1 removida" },
              { kind: "tool", tool: "Bash", brief: "npm test", result: "✓ 42 testes passaram (1,8 s)" },
              { kind: "text", text: "Pronto: o botão ganhou **rótulo** e **foco visível**, e os 42 testes passaram.\n\nFaço o commit?" },
            ],
          },
        ]
      : [
          { kind: "user", text: 'make the "Subscribe" button accessible and run the tests' },
          {
            kind: "assistant",
            blocks: [
              { kind: "text", text: "I'll fix the button and check the tests." },
              { kind: "tool", tool: "Edit", brief: "src/components/Button.tsx", result: "3 lines added, 1 removed" },
              { kind: "tool", tool: "Bash", brief: "npm test", result: "✓ 42 tests passed (1.8 s)" },
              { kind: "text", text: "Done: the button now has a **label** and a **visible focus ring**, and all 42 tests pass.\n\nCommit it?" },
            ],
          },
        ],
    suggestion: pt ? "sim, faça o commit" : "yes, commit it",
    echo: (line) =>
      pt
        ? `(demonstração) No seu PC, "${line}" rodaria aqui, neste terminal.`
        : `(demo) On your PC, "${line}" would run here, in this terminal.`,
    reply: (text) =>
      pt
        ? `Esta é uma demonstração: conectado ao seu PC, o agente receberia "${text}" e responderia aqui.`
        : `This is a demo: connected to your PC, the agent would receive "${text}" and answer here.`,
    dictated: pt ? "rode os testes de novo e me mostre o resultado" : "run the tests again and show me the result",
    launchers: [
      { id: "claude", name: "Claude Code", shell_id: "wsl.Ubuntu", cwd: pt ? "/home/dev/projetos/site" : "/home/dev/projects/site" },
      { id: "codex", name: "Codex", shell_id: "wsl.Ubuntu", cwd: pt ? "/home/dev/projetos/api" : "/home/dev/projects/api" },
      { id: "pwsh", name: "PowerShell", shell_id: "powershell", cwd: "C:\\demo" },
    ],
  };
}

# Pendências em 2026-12-01

O que aconteceu está em `docs/HISTORY.md`, seção "2026-11-30 e 2026-12-01".

## Estado

| Item | Commit ou ramo | Situação |
|---|---|---|
| Patches 0211 a 0213, limpeza da ponte do Linux, `install.log` | `3c69290` | instalado |
| Gravação durável e `.bak`, restauração após reinício do PC, sessões do WSL | `ec492be`, `958b364` | no `main`, não instalado |
| `freeze.log`, `events.log`, `--diagnostico` (0214) | `5f8724b`, `ce861d8`, `3f171cc` | no `main`, não instalado |
| Colagem e enxurrada (0215, 0216) | `fec6a12`, `7d19704`, `be1097a`, `0ee7244` | no `main`, não instalado |
| Host fora do limite de CPU e RAM, job que não se perde | commit "Limite de CPU e RAM: o host fica de fora" | no `main`, não instalado |
| Abrir terminal fora da thread principal (0217) | ramo `wip/abrir-terminal-e-copias` | **não compilado** |
| Histórico de cópias das configurações e do cofre | mesmo ramo | **não compilado** |

O pacote gerado em `3f171cc` não tem os dois últimos, e a prova final dele foi
interrompida.

## Para continuar

1. Ramo `wip/`: `cargo check` de mux, wezterm-mux-server-impl, wtinator,
   wezterm e wezterm-mux-server; testes Rust (mux e mux-server-impl com
   `--test-threads=1`; wtinator com `--skip stack_overflow_is_recorded --skip
   child_overflow`, que abririam diálogo na tela); `go vet`,
   `go test -p 1 -parallel 2 ./...`; build e testes do frontend. Prioridade
   Idle e 2 jobs.
2. Gancho de teste (feature `freeze-test`) que atrasa `PaneCreation::create`,
   para provar que a digitação em outro pane segue durante a abertura.
3. `cli spawn`: não levar as variáveis `CLAUDE*` para o terminal novo.
4. Terminal Windows criado pela CLI com o Claude aberto vira tipo `unknown` e
   `buildSpecs` o pula: fica fora da restauração.
5. Repetir a medição e o teste longo com hash; refazer o pacote; testar a
   restauração em instância isolada com 37 terminais falsos e a retomada de uma
   sessão descartável (WSL e Windows).
6. Instalar com o host parado ("Encerrar tudo", pelo usuário) e rodar
   `deploy-ui.ps1 -SkipBuild`: a interface em `ui\current` vence a embutida.

7. Limite de CPU: remover o limite **antes** de sair do Studio instalado (até a
   troca). O host 27728 provavelmente já tem tetos presos de Studios que saíram
   com 60% ligado; só "Encerrar tudo" solta. O Studio novo registra em
   `host-life.log` quando o host está num job que ele não abre. Voltar a um
   Studio antigo com o limite ligado põe o host no teto de novo.

## Sem causa achada

- Queda do host em 30/11 às 13:16; paradas de 12:50 e 15:04 em 01/12.
- `wsl.exe` girando; PC lento para criar processos entre cerca de 15:20 e 17:00.
- Parada de 1053 ms dentro do push de mudanças e teclas isoladas de 186 e
  277 ms nos testes.
- Aviso da ponte que se repete sem mensagem. Explicação provável, não provada:
  identidade herdada pelo `cli spawn` (item 3).

## Menores

- `pane-specs.<host>.json` acumula sem limpeza.
- Logs antigos (`host-life.log`, `bethstudio-web.log`) ainda têm trechos de
  texto selecionado e linhas de comando; o código novo não grava isso nos
  pontos corrigidos.
- Corrida do cofre entre o Studio e a janela do banco (sem trava entre
  processos). Uma chave apagada continua nas cópias até vencer.
- Limiar do aviso de processos: proposta de 1.200 processos e 400 consoles, com
  texto mais brando. Falta a decisão do Rodrigo.
- CI dos commits não conferido nesta máquina (`gh` não instalado). Mac e Linux
  não compilados aqui.

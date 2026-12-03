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
| Abrir terminal fora da thread principal (0217), marcas de sessão (0218), tipo pelo programa raiz | `main` (noite de 01/12) | testado, não instalado |
| Histórico de cópias das configurações e do cofre | `main` (noite de 01/12) | testado, não instalado |
| Consulta de processos fora da thread principal (0219) | `main` (madrugada de 02/12) | testado em host isolado, não instalado |

Pacote com a 0219 (madrugada de 02/12): `C:\Users\Rodrigo\bethstudio-instalar-v3`.
Pacote do `main` da noite de 01/12: `C:\Users\Rodrigo\bethstudio-instalar-v2`
(host, CLI, Studio, tool, interface, `SHA256SUMS`, `COMMIT`). O pacote de
`3f171cc` e o `bethstudio-host.exe.new` em `C:\Users\Public\BethStudio` não
têm 0217, 0218 nem as cópias.

## Para continuar

1. ~~Compilar e testar o ramo `wip/`~~, ~~gancho `freeze-test`~~, ~~`cli spawn`
   sem `CLAUDE*`~~, ~~terminal da CLI fora da receita~~, ~~medição e teste
   longo~~ e ~~pacote~~: feitos na noite de 01/12 (`docs/HISTORY.md`).
5. Falta: testar a restauração em instância isolada com 37 terminais falsos e a
   retomada de uma sessão descartável (WSL e Windows); o Studio com
   `--supervise` isolado lendo a receita de verdade (o programa raiz foi
   provado por `TestLiveRootProgramsOfARunningHost`, não pelo Studio inteiro).
   CLI e host precisam ir juntos na instalação.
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
- `ListPanes` de 1,2 s no host real com cache quente (01/12, 20:54, 21:25, 23:34):
  a 0219 tira a consulta de processos da main, mas aquele caso não foi
  reproduzido no isolado (lá a lista quente custava 26 ms). Ver se volta com o
  host novo, pelo `freeze.log`.
- Parada de 1053 ms dentro do push de mudanças e teclas isoladas de 186 e
  277 ms nos testes.
- Aviso da ponte que se repete sem mensagem. Explicação provável, não provada:
  identidade herdada pelo `cli spawn` (corrigido pela 0218; ver se some).
- Eco acima de 1 s nos testes longos da noite de 01/12 (antigo e novo iguais,
  PC a 100% com vmmem e `cl.exe` de fora).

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
- `go test` completo, com o PC carregado: `TestShellsAndSpawnRelay`,
  `TestPonteHookWakesOnlyOnUnread` e `TestTetosDeJobsEncaixadosSeMultiplicam`
  falharam por tempo em duas rodadas e passaram sozinhos (3 vezes); a suíte
  inteira passou na terceira rodada.

## 2026-12-02: pausa combinada

- "Reiniciar com pausa combinada" no `main` (ver `docs/HISTORY.md`), testado em
  host isolado; pacote `C:\Users\Rodrigo\bethstudio-instalar-v4`, não instalado.
- Não testado: com Claude real (o hook "Ouvir sozinho" acordando uma sessão no
  meio de um turno), agentes do WSL, a janela no WebView2 (só build e testes de
  lógica), Mac e Linux.

## 2026-12-03: registro da ponte no WSL

- Ramo `fix/ponte-wsl-lancador`: lançador em arquivo, `wsl.exe --exec`,
  aviso de registro estragado com "Registrar de novo" (ver `docs/HISTORY.md`).
  Falta: instalar; depois clicar em "Registrar de novo" no WSL só se o
  Rodrigo quiser voltar ao modo "servidor Linux" (hoje o registro à mão usa o
  `.exe` pelo interop, que a conferência aceita). Não testado com o Claude
  real nem na tela no WebView2 (só build e testes de lógica).

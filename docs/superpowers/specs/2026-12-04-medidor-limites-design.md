# Medidor de limites das contas Claude e Codex (2026-12-04)

Aprovado pelo Rodrigo (inspirado no rastreio de uso do ORCA). Com ~39 agentes, bater no limite da conta é o que mais trava. Opt-in, desligado por padrão.

## Fase 0: de onde dá para ler, local e com segurança

Regras seguidas: nenhum arquivo de credencial aberto, nenhuma chamada a API de fornecedor, nenhum texto de conversa copiado; as amostras abaixo são só chaves e números.

### Claude Code: exato, pelo statusline

A documentação (code.claude.com/docs/en/statusline) diz que o JSON enviado ao comando do statusline traz:

- `rate_limits.five_hour.used_percentage` (0 a 100) e `.resets_at` (unix s);
- `rate_limits.seven_day.used_percentage` e `.resets_at`;
- (`rate_limits.spend_limit`, só atrás de um gateway de Claude apps; não usado.)

Condições: só para assinantes claude.ai Pro, Max e Ultra, e só depois da primeira resposta da API na sessão; cada janela pode faltar, e o Claude Code descarta a janela quando passa do `resets_at`. A versão instalada é a 2.1.337 (as notas de versão dos campos citam 2.1.251/2.1.284 para os de gateway; os de 5 h e 7 d são anteriores).

Mecanismo escolhido: o script de statusline do Rodrigo (`~/.claude/statusline.js`) ganhou um bloco de 15 linhas (marcado `BETH-STUDIO limites`, backup `statusline.js.bak.20261204-medidor`) que grava só `{account, ts, five_hour:{used_percentage,resets_at}, seven_day:{...}}` em `%APPDATA%\bethstudio\claude-limits-<conta>.json` (escrita atômica; `<conta>` = nome da pasta de `CLAUDE_CONFIG_DIR` sem o ponto, ou `default`). O Studio só lê esse arquivo pequeno. Testado com um JSON sintético na entrada do script. Hooks não servem: nenhum evento de hook recebe `rate_limits`.

Limites: o dado só atualiza quando uma sessão daquela conta responde (o statusline roda); Claude dentro do WSL usa o `~/.claude` do Linux e precisaria do mesmo bloco lá (lacuna, não coberta); contas por chave de API não têm janela. Várias contas: um arquivo por `CLAUDE_CONFIG_DIR`, o medidor mostra uma linha por conta.

Estimativa por transcripts (`usage` de `~/.claude/projects/**/*.jsonl`): NÃO implementada. Os limites reais não são em tokens contáveis (dependem de modelo, cache e carga do servidor), então qualquer porcentagem derivada seria inventada. Quando o statusline nunca gravou, o Claude simplesmente não aparece, com uma nota no `/api/usage-limits`.

### Codex: exato, pelos rollouts

`~/.codex/sessions/AAAA/MM/DD/rollout-*.jsonl` contém linhas `{"timestamp", "type":"event_msg", "payload":{"type":"token_count", "info", "rate_limits":{...}}}`. Estrutura verificada numa amostra recente (só chaves/números):

```
rate_limits: { limit_id, limit_name, plan_type,
  primary:   { used_percent, window_minutes: 300,   resets_at },
  secondary: { used_percent, window_minutes: 10080, resets_at },
  credits, individual_limit, spend_control_reached, rate_limit_reached_type }
```

Classificação: `window_minutes >= 1440` é a semanal; a outra é a de 5 h (não se assume primary = 5 h). Se a janela já passou do `resets_at`, vira "renovada" (0%, sem leitura nova), nunca um número velho. No Windows a amostra mais recente (mais de 4 dias atrás) já estava renovada, o caso é real.

## Fase 1: o que foi construído

- `bethstudio-web/usage_limits.go`, endpoint `GET /api/usage-limits` (cache de 15 s). Leitura incremental: só os 256 KB do fim de cada um dos 6 rollouts mais novos (descendo no máximo 3 a 6 diretórios de dia), linhas incompletas descartadas, cache por (tamanho, mtime), sem varrer o histórico. WSL por `\wsl.localhost\<distro>\home\*\.codex`, só distros que já rodam; a lista vem de `wsl.exe -l --running` no máximo a cada 2 minutos (nunca no caminho quente nem ligando distro parada). Vale a amostra mais recente entre Windows e WSL.
- `events.log`: `LIMITE claude 5h=71%` (provedor, conta se não for `default`, janela, porcentagem), só quando a faixa de 5% muda.
- Interface: `LimitMeter.tsx` na barra lateral (Configurações > Aparência geral > Avisos de agente > "Medidor de limites", `localStorage bethstudio.limitMeter`, desligado). 5 h grande, semana em segunda barra, cores a 70% e 90%, dica "renova em 2h14" + fonte + "atualizado há N s", rótulo "est." se algum dia vier um dado não exato. Avisos em 80% e 95% uma vez por janela (chave inclui o `resets_at`), reaproveitando os avisos do sistema e o som já configurados. Com o medidor desligado a barra fica exatamente como era.
- Testes: Go com JSONL sintético (parse, linha parcial, tail, janela, expirada, classificação, arquivo do statusline, log) e node para as funções puras (`tests/usageLimits.test.ts`).

## Lacunas honestas

- Claude no WSL e contas por chave de API: sem dado.
- Claude só atualiza quando uma sessão responde; sem nenhuma sessão há horas, mostra o último dado até a janela vencer.
- Conta Codex em vários PCs: só enxerga o uso observado neste PC (os percentuais vêm do servidor, mas a leitura é do último evento daqui).

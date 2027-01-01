# Voz Kokoro na "Voz da leitura"

Data: 2026-12-28. Pedido do Rodrigo: "habilita o kokoro pra usar no beth studio, e para escolher a voz".

> **Mudou em 2027-01-01:** o Studio não carrega mais a DLL do sherpa-onnx. Ele chama
> o programa `sherpa-onnx-offline-tts.exe`, publicado pelo projeto, uma vez por bloco (`kokoro.go`). As
> seções abaixo sobre processo auxiliar, `c-api.h`, 3 DLLs e 5 minutos parado valem só até a 0.8.0.
> - **Motivo:** o espeak-ng, dentro do sherpa-onnx, é GPL-3. Carregar a biblioteca faz dos dois um programa
>   só; linha de comando e arquivo são comunicação entre programas separados (FAQ da GNU GPL).
> - **Custo:** o modelo abre a cada bloco, uns 2 s a mais; frase de 7,9 s pronta em 5,6 s. Com o PC muito
>   ocupado a geração empata com a fala e pode haver pausa. Nada fica na memória entre as leituras.
> - **O texto passa pela linha de comando** do programa (ele não lê da entrada): enquanto a frase é gerada,
>   outro programa do mesmo usuário pode vê-la. O WAV fica na pasta da voz só até ser lido.
> - **Download:** pacote `win-x64-shared-MT-Release` (25 MB) no lugar do `-lib` (8 MB).

## O que é

Mais uma opção em **Voz da leitura**, para o PC e os celulares: o modelo aberto Kokoro-82M, rodando no
PC. Sem conta, sem custo e sem o texto sair do computador. O padrão continua a voz do aparelho.

## Como funciona

- Rota de sempre (`POST /api/voice/tts`, provedor `kokoro`), que devolve WAV de 24 kHz.
  `GET/POST /api/voice/tts/kokoro` baixa, cancela, remove e informa o estado; não existe no celular e
  recusa mudança vinda do Studio remoto. `GET /api/voice/tts/choice` traz o campo `kokoro`: programa
  antigo não manda e a página não mostra a opção (por isso o `apiLevel` não subiu).
- Quem fala é um processo auxiliar, o próprio `bethstudio-web.exe --kokoro-worker <pasta>`, um por
  Studio, sem janela e com prioridade abaixo do normal. O texto vai pela entrada padrão. Ele sai depois de
  5 minutos parado, ao remover a voz, quando um pedido passa do prazo e quando o Studio fecha ou cai (a
  entrada fecha).
- A página manda blocos de até 130 caracteres (o primeiro, até 60): começa antes e o bloco seguinte fica
  pronto enquanto o atual toca.
- "14:40" vira "14 e 40" e "R$ 10" vira "10 reais" antes da fala; o resto fica com o fonemizador.

## O que é baixado (só por clique)

| Pacote | Tamanho | Usado |
|---|---|---|
| sherpa-onnx v1.13.8, `win-x64-shared-MT-Release-lib` | 8 MB | 3 DLLs |
| `kokoro-multi-lang-v1_0` | 350 MB | modelo, vozes, tokens, dados do espeak-ng |

Endereços, tamanhos e SHA-256 fixos em `kokoro.go`. Só https; conferido antes de abrir; link e caminho
para fora recusados; montado numa pasta ao lado e movido de uma vez para `<dados>\voices\kokoro`
(377 MB).

**Por que a 1.13.8 e não a 2.x:** a 2.0 tirou o espeak-ng e passou a exigir os fonemas prontos. A 1.13.8 é
a última que fala português direto (`lang = pt-br`). Trocar a versão obriga a conferir as estruturas de
`c-api.h` em `kokoro_worker_windows.go`.

## Licenças

- Kokoro-82M e sherpa-onnx: Apache 2.0. onnxruntime: MIT.
- espeak-ng (dentro da DLL e a pasta `espeak-ng-data`): **GPL-3.0**. Por isso nada disso entra no
  repositório, no exe nem no instalador: a pessoa baixa direto do projeto, e a DLL só é carregada no
  processo auxiliar. Quem quiser distribuir junto precisa cumprir a GPL-3 (ou trocar o fonemizador).

## Medições (i7-13700KF em uso, 4 threads, prioridade abaixo do normal)

| | Modelo inteiro (escolhido) | int8 |
|---|---|---|
| Download | 350 MB | 132 MB |
| Tempo de geração / duração da fala | 0,45 (0,45 a 0,60) | 1,2 (não acompanha a fala) |
| Frase de 6 s, modelo já aberto | 2,6 s | 7,0 s |
| Frase de 6 s, abrindo o modelo | 4,4 s | 9,1 s |
| Memória | 600 a 640 MB | 510 MB |

Com 2 threads: 0,77. Com 8: 0,30. Ficou em 4 (metade dos núcleos em PC menor). Num PC bem mais lento a
leitura pode ter pausas entre os blocos.

## Fora desta versão

Mac e Linux (há pacotes do sherpa-onnx, sem teste aqui), GPU e outras línguas do modelo.

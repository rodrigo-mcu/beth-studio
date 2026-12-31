// Página de conferência visual do chat: só desenvolvimento (npm run dev, /dev/chat-preview.html),
// NÃO entra no build. Usa mensagens inventadas e uma conexão falsa; não toca o Studio nem o host.
// Parâmetros: ?theme=dark|light|navy&mode=chat|both&busy=1&band=1&away=1&bubble=neutral|accent|amber
// &agent=codex|opencode (conversa inventada desse agente) &state=sessao_ambigua (o chat recusado)
// &tokens=559000 (contexto do rodapé) &send=slow|fail|lost|hold (envio lento, recusado, que não chega na conversa, na fila do Claude)
// &voice=ok|err|auth|empty (transcrição de mentira) &mq=1 (fila do Studio viva: enfileira, edita, manda)
// window.__chat.record(texto) grava a mensagem na conversa, como o Claude faria; window.__calls = pedidos ao programa
// &compare=1 (três cores lado a lado) &queue=3 (fila ligada, N na fila) &usage=1 (contexto no rodapé)
import { createRoot } from "react-dom/client";
import { useEffect, useState, type CSSProperties } from "react";
import "../src/index.css";
import { applyUI, LIGHT, NAVY_DARK, VSCODE_DARK } from "../src/lib/uiTheme.ts";
import { ChatView } from "../src/components/ChatView.tsx";
import { SpeakDialog } from "../src/components/SpeakDialog.tsx";
import { SPEAK_REQUEST } from "../src/lib/chatCompose.ts";
import { ChatSection } from "../src/components/ChatSection.tsx";
import { SettingsDialog } from "../src/components/SettingsDialog.tsx";
import { ChatModeSwitch, useChatSplit } from "../src/components/ChatModeSwitch.tsx";
import { mediaKind } from "../src/lib/chatImagePaths.ts";
import type { ChatBlock, ChatBubble, ChatItem, ChatMode, ChatPoll, ChatSteps, ChatStyle } from "../src/lib/chat.ts";

const q = new URLSearchParams(location.search);
const theme = q.get("theme") ?? "dark";
applyUI(theme === "light" ? LIGHT : theme === "navy" ? NAVY_DARK : VSCODE_DARK);

const day = (d: number, h: number, m: number) => new Date(2026, 11, 4 - d, h, m).toISOString();
const tool = (t: string, brief: string, over: Partial<ChatBlock> = {}): ChatBlock => ({ kind: "tool", tool: t, brief, has_result: true, ...over });
const A = (id: string, seq: number, ts: string, blocks: ChatBlock[]): ChatItem => ({ id, seq, kind: "assistant", ts, done: true, blocks, rev: 1 });
const U = (id: string, seq: number, ts: string, text: string, over: Partial<ChatItem> = {}): ChatItem => ({ id, seq, kind: "user", ts, text, rev: 1, ...over });

const md = `Encontrei o problema: o **cache** é invalidado em todo \`poll\`. Passos:

1. Guardar o \`rev\` da última resposta
2. Só reconstruir quando ele mudar
3. Testar com a conversa grande

\`\`\`ts
export function applyPoll(prev: ChatModel, poll: ChatPoll): ChatModel {
  if (poll.rev === prev.rev) return prev; // nada mudou
  return { ...prev, rev: poll.rev };
}
\`\`\`

| Arquivo | Linhas | Estado |
| --- | --- | --- |
| chat.ts | 190 | ok |
| ChatView.tsx | 465 | refeito |

Veja também [a documentação](https://example.com/docs) e o texto longo sem espaços: ${"abcdefghij".repeat(14)}`;

const items: ChatItem[] = [
  U("u1", 1, day(1, 17, 40), "Oi! Pode olhar por que o chat está lento com conversas grandes?"),
  A("a1", 2, day(1, 17, 41), [
    { kind: "text", text: "Claro, vou começar lendo o código do chat." },
    tool("Read", "C:/mcu/repo/beth-studio/frontend/src/components/ChatView.tsx"),
    tool("Read", "/home/rodrigo/proj/lib/chat.ts"),
    tool("Grep", "applyPoll"),
  ]),
  U("u2", 3, day(0, 9, 2), "E depois me diz o que achou."),
  U("u3", 4, day(0, 9, 2), "Pode usar o resultado dos testes também."),
  U("u3b", 4.5, day(0, 9, 3), "sim"),
  A("a2", 5, day(0, 9, 4), [
    { kind: "thinking", text: "Preciso comparar o custo de reconstruir a lista com o de manter o cache por rev." },
    { kind: "text", text: md },
    tool("Edit", "C:/x/src/lib/chat.ts", { input: JSON.stringify({ file_path: "chat.ts", old_string: "a\nb\nc", new_string: "a\nb\nc\nd\ne" }) }),
    tool("Bash", "npm run test -- --reporter=verbose && go test ./... 2>&1 | tail -n 40", {
      input: JSON.stringify({ command: "npm run test" }),
      result: "✔ chat: o padrão é só terminal (0.4ms)\n✔ applyPoll junta por id\nℹ pass 18\nℹ fail 0",
    }),
    tool("Bash", "grep -rn TODO src", { err: true, result: "grep: src: Permission denied" }),
    tool("WebFetch", "https://developer.mozilla.org/pt-BR/docs/Web/CSS/container-type"),
    { kind: "text", text: "Pronto. Quer que eu aplique a mesma ideia no celular?" },
  ]),
  U("u4", 6, day(0, 9, 30), "Quero sim, mas primeiro mostra como ficou.", { images: 1 }),
  A("a3", 7, day(0, 9, 31), [tool("Bash", "npm run build", { pending: true, has_result: false })]),
];
// série longa para rolagem
for (let i = 0; i < 6; i++) items.splice(2 + i, 0, A(`f${i}`, 1.5 + i / 20, day(1, 17, 42 + i), [{ kind: "text", text: `Mensagem de enchimento ${i + 1}: texto curto do agente.` }]));
items.sort((a, b) => a.seq - b.seq);

// ?many=300: conversa longa; ?grow=1: chega uma mensagem nova a cada segundo (conferir a rolagem)
const many = Number(q.get("many") ?? 0);
for (let i = 0; i < many; i++) items.push(A(`m${i}`, 100 + i, day(0, 10, i % 60), [{ kind: "text", text: md }]));
// avisos injetados pelo Claude e mensagens longas
const longText = Array.from({ length: 22 }, (_, i) => `Linha ${i + 1} de uma mensagem comprida para conferir a dobra com degradê e o botão Ver mais.`).join("\n");
items.push(
  U("sys1", 9001, day(0, 9, 40), `<task-notification>
<task-id>bk1</task-id>
<status>completed</status>
<summary>Agent "Chat composer features" completed</summary>
<result>${"texto do resultado ".repeat(30)}</result>
<usage><total_tokens>1234</total_tokens></usage>
</task-notification>`),
  U("sys2", 9002, day(0, 9, 41), "[Request interrupted by user]"),
  U("sys3", 9003, day(0, 9, 42), "<local-command-stdout>Compacted</local-command-stdout>"),
  U("long1", 9004, day(0, 9, 45), longText),
  A("long2", 9005, day(0, 9, 46), [{ kind: "text", text: longText }]),
);
items.push(U("img2", 99998, day(0, 10, 59), "olha o print ![image](C:/tmp/bethstudio/clipboard-images/clipboard-1866x885-1796418901218.png) e a pergunta continua aqui"));
items.push(U("img1", 99999, day(0, 11, 0), "veja ![image](C:/tmp/bethstudio/clipboard-images/nao-existe.png) isto"));
// ?style=fluid: o estilo Fluido. ?talk=work: conversa curta parecida com um dia de trabalho (narrações, ações, relatório).
// Com busy=1 o último turno fica em andamento. window.__chat.push/finish simula mensagens chegando.
const report = `Revisei três áreas no Dell, só com placa de vídeo e no local 4368: **cadastro, visitantes e encomendas**. Ainda não revi configuração de login nem cadastro de contas. Não mudei nada no app, e o MOBI do Dell está fechado.

### Resultado dos testes

- **Cadastro:** na repetição com os avisos fechados, 135 checagens passaram e 2 falharam, as duas no passo de colar foto.
- **Colar foto copiada do Explorer:** continua **sem confirmação**. O teste entra sem aceitar os Termos de Uso novos (1.7), e o app fica achando que há uma janela aberta.
- **Encomendas:** as listas e o formulário abriram. Não registrei nem dei retirada, porque isso envia e-mail de aviso.

### Defeitos novos

| Tela | Problema |
| --- | --- |
| Encomendas | "Exportar XLS" está com ícone de **telefone**; o código usa o ícone errado |
| Encomendas | O log acusa conflito de posicionamento ao abrir a tela; não vi efeito nas fotos |
| Mídia de acesso | A tela abre rolada, com o topo cortado |

### Próximo passo

Corrijo o ícone e o corte em \`Dashboard.qml\` na mesma rodada:

\`\`\`qml
anchors.top: header.bottom
anchors.topMargin: 12
\`\`\``;
const sh = (brief: string, over: Partial<ChatBlock> = {}) => tool("Bash", brief, { input: brief, result: "ok", ...over });
const work: ChatItem[] = [
  U("w1", 1, day(0, 9, 2), "O contador do termo some depois do login. Descobre por quê."),
  A("w2", 2, day(0, 9, 3), [{ kind: "text", text: "Vou procurar quem mexe no contador." }, tool("Grep", "termoAberto"), tool("Read", "C:/mobi/init.qml")]),
  A("w3", 3, day(0, 9, 5), [{ kind: "text", text: "Achei: o login troca a tela com o termo ainda aberto. Ele é destruído sem avisar que fechou, e o contador fica em 1. A correção é baixar o contador em `Component.onDestruction`." }]),
  U("w4", 4, day(0, 10, 12), "Boa. Agora revise as telas no Dell e me diga o que achou de defeito."),
  A("w5", 5, day(0, 10, 13), [{ kind: "text", text: "Há mais cinco componentes no `mobi-plugin` que mexem no contador. Olho cada um." }, sh("rg -n termoAberto mobi-plugin"), sh("git log --oneline -5"), sh("ls qml/telas")]),
  A("w6", 6, day(0, 10, 15), [{ kind: "text", text: "Candidato forte: há um **segundo** termo na tela inicial (`init.qml:187`). Se o login troca a tela com ele aberto, ele é destruído sem avisar que fechou." }, sh("mobi-test --tela cadastro"), sh("mobi-test --tela visitantes"), sh("mobi-test --tela encomendas", { err: true, result: "âncoras em conflito em Dashboard.qml" }), sh("mobi-test --fotos")]),
  A("w7", 7, day(0, 10, 18), [{ kind: "text", text: "O app no Dell fechou, e apareceu um erro de tela real em encomendas. Vejo as fotos." }, tool("Read", "C:/fotos/encomendas-1.png"), tool("Read", "C:/fotos/encomendas-2.png")]),
];
const ed = (path: string, add: number, del: number) => tool("Edit", path, { input: JSON.stringify({ file_path: path, old_string: Array(del).fill("x").join("\n"), new_string: Array(add).fill("y").join("\n") }), result: "ok" });
// ?edits=1: o último turno também altera arquivos
if (q.get("edits") === "1") work.push(A("w7b", 7.5, day(0, 10, 18), [{ kind: "text", text: "Corrijo o ícone e o corte do topo." }, ed("C:/mobi/qml/telas/Dashboard.qml", 30, 8), ed("C:/mobi/qml/telas/Encomendas.qml", 12, 3), ed("C:/mobi/src/exportador.cpp", 6, 1)]));
const workEnd: ChatItem = A("w8", 8, day(0, 10, 19), [{ kind: "text", text: report }]);
if (q.get("talk") === "work") {
  if (q.get("busy") === "1") work.push(A("w8", 8, day(0, 10, 19), [sh("mobi-test --tela acesso --placa-de-video", { pending: true, has_result: false, result: undefined })]));
  else work.push(workEnd);
  items.length = 0;
  items.push(...work);
}
// ?files=7: o último turno altera arquivos que respondem de jeitos diferentes ao clique (ver /api/worktree/diff abaixo)
if (Number(q.get("files") ?? 0) > 0) {
  const code = (path: string, from: string, to: string) => tool("Edit", path, { input: JSON.stringify({ file_path: path, old_string: from, new_string: to }), result: "ok" });
  const all = [
    code("C:\\mobi\\qml\\telas\\Dashboard.qml", "  width: 40\n  anchors.top: parent.top\n  icon: \"phone\"", "  width: 40\n  anchors.top: header.bottom\n  anchors.topMargin: 12\n  icon: \"table\""),
    code("C:\\mobi\\src\\commitado.cpp", "int x = 1;\nreturn x;", "int x = 2;\nint y = 3;\nreturn x;"),
    code("C:\\Users\\r\\notas\\solto.md", "", "# Notas\nfora do git"),
    tool("Edit", "/home/r/cortado.ts", { input: '{"file_path":"/home/r/cortado.ts","old_string":"aaaa', result: "ok" }),
    ...Array.from({ length: 30 }, (_, i) => code(`C:\\mobi\\src\\arquivo${i + 1}.cpp`, "a", "b\nc")),
  ].slice(0, Number(q.get("files")));
  items.splice(items.findIndex((i) => i.id === "w8"), 0, A("w7c", 7.6, day(0, 10, 18), all));
}
// ?asks=60: conversa longa com muitas mensagens da pessoa; ?older=1: há mais antigas para carregar
const asks = Number(q.get("asks") ?? 0);
if (asks) {
  items.length = 0;
  for (let i = 0; i < asks; i++) items.push(U(`q${i}`, i * 10, day(i < asks / 2 ? 1 : 0, 8 + (i % 10), i % 60), `Pergunta ${i + 1}: como ficou o teste da tela de encomendas depois da correção?`), ...Array.from({ length: 7 }, (_, j) => A(`r${i}-${j}`, i * 10 + j + 1, day(i < asks / 2 ? 1 : 0, 8 + (i % 10), i % 60), [{ kind: "text", text: j === 6 ? md : `Passo ${j + 1}.` }, ...(j < 6 ? [tool("Grep", "x")] : [])])));
}
// ?talk=erp: pedido ditado por voz, resposta com lista, aviso de hook, tabela e código (conferir o estilo Margem)
if (q.get("talk") === "erp") {
  const HOOK = "<task-notification>\n<summary>Stop hook feedback</summary>\n<result>Chegou mensagem pela ponte.</result>\n</task-notification>";
  const live = q.get("busy") === "1";
  items.length = 0;
  items.push(
    U("e0", 1, day(0, 14, 31), "Confere se a entrega A314 já foi confirmada."),
    A("e0a", 2, day(0, 14, 32), [sh("mcu erp entrega A314"), { kind: "text", text: "Ainda não. O protocolo assinado chegou, mas falta alguém confirmar o recebimento no pedido 20353." }]),
    U("e1", 3, day(0, 14, 39), "Cara, eu não entendi por que você quer guardar o papel da entrega. O cliente recebeu, conferiu e assinou, a foto está legível e já está anexada no pedido. Por que essa sanha de guardar papel, cara? Se a foto está legível, é complicado isso aí. Esse cliente aí é confiável; se ele conferiu e recebeu, já era, tá? E o que vale é o papel legível. Não tem que guardar papel aqui; eu não quero o papel guardado, eu quero tudo anexado digitalmente. Papel é fácil de perder, rasga. Então pode tirar esse passo do processo e avisar quem precisar."),
    A("e2", 4, day(0, 14, 39), [{ kind: "text", text: "Tiro o passo do papel e confirmo a entrega." }, ...["entrega A314 --foto", "pedido 20353", "entrega A314 --confirmar", "aviso diproseg --cancelar", "estoque M2989"].map((x) => sh(`mcu erp ${x}`)), sh("mcu fiscal nota 20353", { err: true, result: "sem nota" }), ed("C:/erp/processos/entrega.md", 4, 9)]),
    A("e3", 5, day(0, 14, 40), [{ kind: "text", text: "Entendido: **nada de papel guardado, tudo anexado digitalmente**. O pedido de confirmação por escrito à Diproseg também foi cancelado.\n\nTomei a sua resposta como \"sim\" para a A314 e **confirmei a entrega no sistema**: 42 peças do M2989, recebidas hoje às 14:36, com a foto do protocolo assinado anexada.\n\nO pedido agora mostra 8 peças do M2989 faltando e dois avisos:\n\n- **Sem nota:** some quando a nota das 42 peças sair.\n- **Estoque a acertar:** as 42 peças não tinham sido separadas no sistema. Trato disso depois da nota.\n\nO próximo passo é você fechar a lista dos NCM com o FISCAL." }]),
    U("e4", 6, day(0, 14, 41), HOOK),
    A("e5", 7, day(0, 14, 41), [sh("ponte aguardar"), { kind: "text", text: "O FISCAL me passou que você reclamou do excesso de mensagens entre os agentes. Vou juntar os recados num só." }]),
    U("e6", 8, day(0, 14, 52), "Me mostra o que falta entregar e como eu consulto isso."),
    A("e7", 9, day(0, 14, 52), live ? [{ kind: "text", text: "Vou ler o pedido e cruzar com o estoque." }, sh("mcu erp pedido 20353"), sh("mcu erp estoque M2989"), { kind: "text", text: "O estoque tem 11 peças livres. Falta ver a previsão da montagem." }, sh("mcu producao previsao M2989 --ordem 8812", { pending: true, has_result: false, result: undefined })] : [sh("mcu erp pedido 20353"), sh("mcu erp estoque M2989")]),
  );
  if (!live) items.push(A("e8", 10, day(0, 14, 53), [{ kind: "text", text: "Faltam 8 peças do M2989 e uma fonte.\n\n### O que falta\n\n| Produto | Pedido | Entregue | Falta | Previsão |\n| --- | --- | --- | --- | --- |\n| M2989 leitor facial | 50 | 42 | 8 | sexta, com a ordem 8812 |\n| M2912 módulo de relé | 10 | 10 | 0 | entregue |\n| Fonte 12 V 5 A | 10 | 9 | 1 | em estoque, separar |\n\n### Como consultar\n\nO comando mostra só o que está pendente:\n\n```sh\nmcu erp pedido 20353 --pendente --formato tabela\nmcu erp estoque M2989\n```\n\nNa tela, é a aba **Entregas** do pedido." }]));
}
// ?talk=limpo: raciocínio, ações, edição, erro, código longo, tabela e lista (conferir o estilo Limpo); ?long=1: série longa de ações
// ?talk=arquivos: PDF, imagem, áudio e vídeo citados. &files_api=http://127.0.0.1:porta usa um programa de verdade no lugar das respostas inventadas
const filesApi = q.get("files_api");
if (q.get("talk") === "arquivos") {
  const dir = q.get("dir") ?? "/mnt/kingston/tmp/p20388";
  items.length = 0;
  items.push(
    U("m1", 1, day(0, 16, 20), "Gera a nota e o QR do Pix. O pedido está em C:/tmp/pedido-20388.pdf ![image](C:/tmp/bethstudio/clipboard-images/clipboard-1.png)"),
    A("m2", 2, day(0, 16, 28), [{ kind: "text", text: `**A nota saiu** (NF-e nº 3, autorizada). Pague este Pix de R$ 18,86:

- **QR do Pix:** \`${dir}/PIX-ETIQUETA-18-86.png\`
- **DANFE:** \`${dir}/DANFE-NFE-3-PED-20388.pdf\`
- **Recado do cliente:** [ouvir](${dir}/recado.mp3)
- **Etiqueta:** \`${dir}/nao-existe.pdf\`

O manual está em https://example.com/manual.pdf e o vídeo em \`C:\\Minha pasta\\montagem 1.mp4\`.` }]),
    U("m3", 3, day(0, 16, 30), "E o código? Olha C:\\mobi\\src\\main.cpp e a pasta C:\\Minha pasta\\fotos e videos\\"),
    A("m4", 4, day(0, 16, 31), [{ kind: "text", text: `Mudei \`bethstudio-web/chat_files.go:120\` e src/lib/chatFilePaths.ts:42, que fica em C:\\Program Files\\Beth\\conf.ini. A pasta é \`C:\\mobi\\src\\\`, e/ou https://example.com/a/b.html.

| Arquivo | Pasta |
| --- | --- |
| \`docs/plano.md\` | C:\\mobi\\docs |

O instalador é \`C:\\mobi\\Setup.exe\` e o [código](src/a.ts:3) está pronto. Uma linha comprida para o caminho cair bem no fim dela, à direita: \`frontend/src/components/ChatView.tsx\`

\`\`\`
src/a.ts:3: erro
C:\\mobi\\b.go
\`\`\`` }]),
  );
}
if (q.get("talk") === "limpo") {
  const live = q.get("busy") === "1";
  const edit = (path: string, from: string, to: string) => tool("Edit", path, { input: JSON.stringify({ file_path: path, old_string: from, new_string: to }), result: "ok" });
  const code = "export function somarMeses(data: Date, meses: number): Date {\n  const proxima = new Date(data);\n  const ultimo = ultimoDia(proxima.getFullYear(), proxima.getMonth() + meses);\n  proxima.setDate(Math.min(data.getDate(), ultimo));\n  proxima.setMonth(proxima.getMonth() + meses);\n  return proxima;\n}";
  items.length = 0;
  items.push(
    U("l1", 1, day(0, 9, 2), "Por que `somarMeses()` pula para março quando eu rodo no dia 31 de janeiro?"),
    A("l2", 2, day(0, 9, 2), [{ kind: "thinking", text: "setMonth mantém o dia do mês. Fevereiro não tem dia 31, então a data transborda." }, { kind: "text", text: "O `setMonth()` mantém o dia do mês, e fevereiro não tem dia 31: a data transborda para março. Limite o dia ao último do mês de destino antes de trocar o mês:\n\n```ts\n" + code + "\n```" }]),
    U("l3", 3, day(0, 9, 10), "Corrige isso no projeto, roda os testes e me diz quais telas usam essa função."),
    A("l4", 4, day(0, 9, 11), [
      { kind: "thinking", text: "Primeiro acho quem usa a função, depois corrijo e rodo os testes." },
      { kind: "text", text: "Vou achar quem usa a função, corrigir e testar." },
      ...(q.get("long") === "1" ? Array.from({ length: 9 }, (_, i) => tool("Read", `C:\\mobi\\src\\telas\\Tela${i + 1}.tsx`)) : []),
      tool("Grep", "somarMeses"),
      tool("Read", "C:\\mobi\\src\\lib\\datas.ts"),
      edit("C:\\mobi\\src\\lib\\datas.ts", "  proxima.setMonth(m);", "  const ultimo = ultimoDia(ano, m);\n  proxima.setDate(Math.min(dia, ultimo));\n  proxima.setMonth(m);\n  return proxima;"),
      tool("Bash", "pnpm test src/lib/datas.test.ts", { input: "pnpm test src/lib/datas.test.ts", err: true, result: "✖ 29 de fevereiro em ano bissexto\n  esperado 29, veio 28" }),
    ]),
    A("l5", 5, day(0, 9, 13), [
      { kind: "text", text: "Um teste falhou no ano bissexto: eu calculava o último dia com o ano antigo." },
      edit("C:\\mobi\\src\\lib\\datas.ts", "ultimoDia(ano, m)", "ultimoDia(anoDestino, m)"),
      tool("Bash", "pnpm test src/lib/datas.test.ts", live ? { pending: true, has_result: false } : { input: "pnpm test", result: "18 testes passaram" }),
    ]),
  );
  if (!live) items.push(A("l6", 6, day(0, 9, 14), [{ kind: "text", text: "Corrigido em `src/lib/datas.ts`. Os **18 testes** passaram, com um caso novo para 29 de fevereiro.\n\n### Telas que usam a função\n\n| Tela | Uso | Efeito do erro |\n| --- | --- | --- |\n| Contas a pagar | próxima parcela | pulava fevereiro |\n| Contratos | renovação | vencia dois dias depois |\n| Agenda | repetir todo mês | sumia do mês curto |\n\nO que conferir depois:\n\n- As parcelas **já gravadas** com a data errada não mudam sozinhas.\n- A renovação de contratos roda à noite; a de hoje já usa a correção.\n- O relatório mensal lê a data pronta e não precisou de ajuste.\n\nPara listar as parcelas gravadas com a data errada:\n\n```sql\nselect id, cliente, vencimento\nfrom parcelas\nwhere extract(day from vencimento) < 4\n  and dia_combinado >= 29\norder by vencimento;\n```\n\nSe quiser, eu preparo a correção dessas parcelas para você revisar antes de rodar." }]));
  if (q.get("think") === "1") items.push(U("l7", 7, day(0, 9, 20), "Prepara, sim."));
}
// ?agent=codex|opencode: uma conversa como o Studio a entrega para esses agentes (edição gravada como diff)
const agentParam = q.get("agent") ?? "";
if (agentParam) {
  const patch = "--- a/src/relogio.ts\n+++ b/src/relogio.ts\n@@ -1,3 +1,4 @@\n export function hora(d: Date) {\n-  return d.getHours();\n+  const h = d.getHours();\n+  return String(h).padStart(2, \"0\");\n }";
  items.length = 0;
  items.push(
    U("x1", 1, day(0, 9, 2), "O relógio mostra 9:05 em vez de 09:05.\nCorrige e roda os testes."),
    A("x2", 2, day(0, 9, 3), [
      { kind: "thinking", text: "O número da hora sai sem o zero à esquerda." },
      { kind: "text", text: "Vou ler o formatador e corrigir." },
      tool("Read", "src/relogio.ts"),
      tool("Edit", "src/relogio.ts", { input: JSON.stringify({ file_path: "src/relogio.ts", patch }) }),
      tool("Bash", "npm test", { input: JSON.stringify({ command: "npm test" }), result: "12 testes passaram" }),
    ]),
    A("x3", 3, day(0, 9, 4), [{ kind: "text", text: "Pronto: a hora agora sai com **dois dígitos**.\n\n```ts\nreturn String(h).padStart(2, \"0\");\n```\n\nOs 12 testes passaram." }]),
    U("x4", 4, day(0, 9, 10), "E os minutos?"),
    A("x5", 5, day(0, 9, 11), [{ kind: "text", text: "Os minutos já usam dois dígitos; não mudei nada neles." }]),
  );
}
const styleParam = (q.get("style") as ChatStyle | null) ?? undefined;
const stepsParam = (q.get("steps") as ChatSteps | null) ?? undefined;
const pushed: ChatItem[] = [];
const grow = q.get("grow") === "1";
let rev = 1;
const sentBy = new Map<number, number>();
let busy = q.get("busy") === "1";
Object.assign(window, { __chat: { push: (it: ChatItem) => pushed.push(it), busy: (v: boolean) => (busy = v), report, A, U, tool, day, workEnd } });
const calls: { path: string; body: unknown }[] = [];
let recSeq = 1_000_000;
const record = (text: string) => pushed.push(U(`rec${++recSeq}`, recSeq, new Date().toISOString(), text));
const cqueue: { id: string; text: string; ts: string }[] = [];
const cmd = (name: string, desc: string, over = {}) => ({ name, desc, source: "builtin", send: "now", ...over });
const COMMANDS = [cmd("/mcp", "Servidores MCP: ver, reconectar, ligar e desligar"), cmd("/model", "Trocar o modelo (ou /model nome)"), cmd("/compact", "Resumir a conversa"), cmd("/clear", "Começar uma conversa nova, com o contexto vazio"), cmd("/resume", "Retomar uma conversa anterior"), cmd("/context", "O que está ocupando o contexto"), cmd("/usage", "Custo da sessão, uso do plano e atividade"), cmd("/rename", "Renomear a conversa"), cmd("/effort", "Nível de esforço do modelo"), cmd("/code-review", "Revisar as mudanças (code review)"), cmd("/compactar", "Grava a memória da sessão em disco e prepara o /compact", { source: "user" }), cmd("/deploy-teste", "Publica a versão de teste", { source: "project", hint: "<ambiente>" })];
const voice = { settings: { stt_provider: "p", stt_model: "", language: "pt", llm_enabled: false, llm_provider: "", llm_model: "", prompt: "", vocabulary: "", prefix_enabled: false, prefix_text: "", send_direct: false, privacy_ack: q.get("privacy") !== "0", mic_device_id: "", mic_label: "" }, providers: [{ id: "p", name: "Provedor de teste", kind: "", base_url: "", stt: true, llm: false, needs_key: true, models_list: false, prefs: {}, configured: q.get("voice") !== "auth" }], default_prompt: "", default_prefix: "", default_vocabulary: "" };
let voiceMode = q.get("voice") ?? "ok";
Object.assign(window, { __calls: calls, __voice: (m: string) => (voiceMode = m) });
Object.assign((window as never as { __chat: object }).__chat, { record });
let mqSet: ((v: unknown) => void) | null = null;
const mq = { key: "k", phase: "running", paused: false, items: [] as { id: string; text: string; at: number }[], sent: undefined as { id: string; at: number } | undefined };
const mqView = () => ({ enabled: true, views: { "1": { ...mq, items: [...mq.items] } } });
Object.assign((window as never as { __chat: object }).__chat, { mqSend: () => { const it = mq.items.shift(); if (it) { mq.sent = { id: it.id, at: Date.now() }; mqSet?.(mqView()); setTimeout(() => record(it.text), 1500); } } });
let olderLeft = Number(q.get("older") ?? 0);
const changes = { folder: "C:\\mobi", resolve: (p: string) => p, open: (path: string, folder: string) => ((window as never as { __opened: unknown }).__opened = { path, folder }) };
// ?suggest=texto: a sugestão apagada do Claude na caixa do terminal; window.__screen(linha) troca a linha da caixa
const promptBox = (line: string) => `${"─".repeat(40)}\n\x1b[39m❯\xa0${line}\r\n${"─".repeat(40)}\n  ⏵⏵ auto mode on`;
const dimmed = (t: string) => `\x1b[38:2::95:95:95m${t}`;
let term = promptBox(dimmed(q.get("suggest") ?? ""));
const screens = new Set<(s: { text: string }) => void>();
(window as unknown as Record<string, unknown>).__screen = (line: string, dim = true) => {
  term = promptBox(dim ? dimmed(line) : line);
  screens.forEach((fn) => fn({ text: term }));
};
// ?perm=1: pedido de permissão do agente (PermissionCard.tsx)
const permMenu = {
  kind: "permission",
  id: "exemplo",
  title: "Bash command",
  question: "Do you want to proceed?",
  selected: 0,
  options: [{ label: "Yes", num: 1 }, { label: "Yes, and don't ask again for npm test commands", num: 2 }, { label: "No", num: 3 }],
  perm: { safe: true, tool: "Bash command", body: ["Roda os testes da interface", "cd frontend && npm test -- --reporter=dot", "echo pronto"], allow: 0, deny: 2 },
};
const conn = {
  api: async (path: string, body?: { pane?: number; epoch?: number; path?: string }): Promise<unknown> => {
    calls.push({ path, body });
    const b = body as Record<string, never> | undefined;
    if (path.startsWith("/api/phone/commands")) return { commands: COMMANDS };
    if (path === "/api/voice") return voice;
    if (path === "/api/voice/settings") return ((voice.settings = body as never), voice);
    if (path === "/api/ai-usage?recent=0") return { over_limit: false, limit_usd: 0, month: { usd: 0 } };
    if (path.startsWith("/api/msgqueue/")) {
      const op = path.split("/").pop();
      if (op === "add") mq.items.push({ id: `m${++recSeq}`, text: b!.text, at: Date.now() });
      if (op === "delete") mq.items = mq.items.filter((i) => i.id !== b!.id);
      if (op === "edit") mq.items = mq.items.map((i) => (i.id === b!.id ? { ...i, text: b!.text } : i));
      return mqView();
    }
    if (path === "/api/phone/message") {
      const how = q.get("send") ?? "ok";
      const at = Date.now();
      if (how === "slow") await new Promise((r) => setTimeout(r, 3000));
      if (how === "fail") throw Object.assign(new Error("Este terminal não está mais aberto no PC."), { status: 410, data: {} });
      await new Promise((r) => setTimeout(r, 550)); // cola, espera, Enter
      if (how === "hold") cqueue.push({ id: `q${++recSeq}`, text: b!.text, ts: new Date().toISOString() });
      else if (how !== "lost") setTimeout(() => record(b!.text), 40);
      return { ok: true, at };
    }
    if (path === "/api/worktree/diff") {
      const f = body?.path ?? "";
      if (f.includes("solto")) throw new Error("esta pasta não está num repositório git");
      return { path: f, root: "C:/mobi", rel: "x", status: "alterado", binary: false, patch: /commitado|cortado/.test(f) ? "" : "@@ -1 +1 @@\n-a\n+b", truncated: false };
    }
    if (path === "/api/chat/files" || path === "/api/chat/files/open") {
      calls.push({ path, body });
      if (filesApi) {
        const r = await fetch(filesApi + path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
        const v = (await r.json()) as { error?: string };
        if (!r.ok) throw new Error(v.error);
        return v;
      }
      const asks = (body as { files?: { raw: string; tries: string[] }[] }).files ?? [];
      return { files: asks.map((f) => (f.raw.includes("nao-existe") ? { raw: f.raw, state: "missing", error: "arquivo não encontrado" } : { raw: f.raw, state: "ok", path: f.tries[0], name: f.tries[0].split("\\").pop(), size: 1000, kind: mediaKind(f.raw) })) };
    }
    if (path === "/api/chat/menu") return { menu: q.get("perm") === "1" ? permMenu : null };
    if (path === "/api/chat/files/go") {
      const to = (body as unknown as { tries: string[] }).tries[0];
      if (/docs/.test(to)) throw new Error("arquivo não encontrado");
      return { path: to, action: /\.exe$/.test(to) ? "reveal" : /\.\w+$/.test(to) ? "preview" : "folder" };
    }
    if (path === "/api/chat/older" && olderLeft > 0) {
      olderLeft--;
      const old = Array.from({ length: 5 }, (_, i) => U(`old${olderLeft}-${i}`, -100 * (5 - olderLeft) + i, day(2, 9, i), `Mensagem antiga ${i + 1}`));
      items.unshift(...old);
      rev++;
      return { state: "ok", session: "demo", epoch: 1, rev, reset: true, items: [...items], phase: "idle", has_older: olderLeft > 0, stats: { lines: 0, skipped: 0, read_kb: 0 } };
    }
    if (path === "/api/chat/poll") {
      if (q.get("state")) return { state: q.get("state"), agent: agentParam, epoch: 1, rev: 0, reset: true, items: [], has_older: false };
      const pn = body?.pane ?? 1;
      const sent = sentBy.get(pn) ?? 0;
      const first = sent === 0 || body?.epoch === 0; // janela nova (troca de modo) recebe tudo de novo
      const extra: ChatItem[] = pushed.splice(0);
      if (extra.length) {
        rev++;
        for (const it of extra) {
          const i = items.findIndex((x) => x.id === it.id);
          if (i < 0) items.push(it);
          else items[i] = it;
        }
      }
      if (grow && !first) {
        rev++;
        extra.push(A(`g${rev}`, 200000 + rev, day(0, 12, 0), [{ kind: "text", text: `Mensagem nova ${rev}: ${md.slice(0, 200)}` }]));
      }
      sentBy.set(pn, sent + 1);
      const model = { codex: "gpt-5-codex", opencode: "modelo-exemplo" }[agentParam] ?? "claude-sonnet-5-5";
      const p: ChatPoll = { ...(agentParam ? { agent: agentParam } : {}), usage: q.get("usage") === "0" ? undefined : { tokens: Number(q.get("tokens") ?? 138_705), model, output: Number(q.get("output") ?? 0) || undefined }, state: "ok", session: "demo", epoch: 1, rev, reset: first, items: first ? items : extra, phase: busy ? "busy" : "idle", queued: [...cqueue], has_older: olderLeft > 0, stats: { lines: 0, skipped: 0, read_kb: 0 } };
      return p;
    }
    if (q.get("page")) {
      if (path === "/api/chat") return { default: "terminal", internal: false, questions: false };
      throw new Error("sem servidor na página de conferência"); // as outras seções mostram o estado de falha delas
    }
    // ?provider=1: terminal de um perfil do Claude Studio (etiqueta do provedor no campo)
    if (path === "/api/claude-studio/panes" && q.get("provider") === "1") return { panes: { "1": { side: "windows", provider: "p1", name: "OpenCode Go" } }, providers: [{ id: "p1", name: "OpenCode Go", model: "modelo-a" }, { id: "p2", name: "Outro", model: "modelo-b" }] };
    return { panes: {} };
  },
  getBlob: async (u: string): Promise<{ blob: Blob; headers: Headers }> => {
    if (filesApi) {
      const r = await fetch(filesApi + u);
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      return { blob: await r.blob(), headers: r.headers };
    }
    if (u.includes("nao-existe")) throw new Error("o arquivo não existe (ou já foi movido/apagado)");
    const svg = '<svg xmlns="http://www.w3.org/2000/svg" width="360" height="160"><rect width="360" height="160" fill="#6b8fb5"/><text x="20" y="90" font-size="28" fill="#fff">captura de exemplo</text></svg>';
    return { blob: new Blob([svg], { type: "image/svg+xml" }), headers: new Headers() };
  },
  paste: () => true,
  send: () => undefined,
  upload: async (path: string, blob: Blob) => {
    calls.push({ path, body: blob.size });
    if (!path.startsWith("/api/voice/transcribe")) return { text: "![image](x.png)" };
    await new Promise((r) => setTimeout(r, 1200));
    if (voiceMode === "err") throw Object.assign(new Error("o provedor não respondeu"), { kind: "network" });
    if (voiceMode === "auth") throw Object.assign(new Error("falta a chave do provedor"), { kind: "auth" });
    return { text: voiceMode === "empty" ? "" : "este texto veio da minha voz", ms: 800, ttfb_ms: 300, provider: "Provedor de teste", model: "m", audio_sec: 2, bytes: blob.size, cost_usd: 0, cost_estimated: false };
  },
  menuAnswer: () => true,
  onMenuPick: () => () => undefined,
  checkAlive: () => undefined,
  lastScreenText: () => (q.get("band") === "1" || q.get("perm") === "1" ? "Do you want to proceed?\n❯ 1. Yes\n  2. No" : term),
  onScreen: (_p: number, fn: (s: { text: string }) => void) => {
    screens.add(fn);
    fn({ text: term });
    return () => void screens.delete(fn);
  },
} as never;

const filePaths = q.get("talk") === "arquivos" ? { paneKind: "wsl", paneWsl: true, paneDistro: q.get("distro") ?? "Debian", paneCwd: "file://PC/home/ana/proj" } : undefined;
const queueView = Number(q.get("queue") ?? 0) > 0 ? { key: "k", phase: "running", paused: false, items: Array.from({ length: Number(q.get("queue")) }, (_, i) => ({ id: `q${i}`, text: `na fila ${i}`, at: 1 })) } : undefined;
const queueProp = queueView ? { view: queueView, onView: () => undefined, onOpen: () => undefined } : undefined;

// ?tones=1: três tons candidatos do Neutro (A 8% muito suave, B 13% suave, C 20% médio) lado a lado, com "sim" curto
function Tones() {
  const tones: [string, string][] = [["A muito suave (8%)", "8%"], ["B suave (13%)", "13%"], ["C médio (20%)", "20%"]];
  return (
    <div style={{ height: "100vh", display: "grid", gridTemplateColumns: "repeat(3, 1fr)", gap: 1, background: "rgb(var(--bt-border))" }}>
      {tones.map(([label, pct], i) => (
        <div key={label} style={{ minWidth: 0, display: "flex", flexDirection: "column" }}>
          <div style={{ padding: "4px 10px", fontSize: 12, background: "rgb(var(--bt-bg-panel))", color: "rgb(var(--bt-text-1))" }}>{label}</div>
          <ChatView styleOverride={styleParam} stepsOverride={stepsParam} conn={conn} pane={i + 1} mode="chat" waiting={false} readOnly={false} onShowTerminal={() => undefined} bubbleOverride="neutral" className="flex-1" style={{ "--bc-user-mix": pct } as CSSProperties} />
        </div>
      ))}
    </div>
  );
}

function Compare() {
  const kinds: ChatBubble[] = ["neutral", "accent", "amber"];
  return (
    <div style={{ height: "100vh", display: "grid", gridTemplateColumns: "repeat(3, 1fr)", gap: 1, background: "rgb(var(--bt-border))" }}>
      {kinds.map((b, i) => (
        <div key={b} style={{ minWidth: 0, display: "flex", flexDirection: "column" }}>
          <div style={{ padding: "4px 10px", fontSize: 12, background: "rgb(var(--bt-bg-panel))", color: "rgb(var(--bt-text-1))" }}>{b}</div>
          <ChatView styleOverride={styleParam} stepsOverride={stepsParam} conn={conn} pane={i + 1} mode="chat" waiting={false} readOnly={false} onShowTerminal={() => undefined} queue={queueProp} bubbleOverride={b} className="flex-1" />
        </div>
      ))}
    </div>
  );
}

function Demo() {
  const [mode, setMode] = useState<ChatMode>((q.get("mode") as ChatMode) ?? "both");
  const split = useChatSplit(mode === "both");
  const [mqv, setMqv] = useState(mqView());
  mqSet = setMqv as never;
  // a janela Falar, como o App a abre: pelo menu do microfone (ajustes) ou, com ?speak=1, gravando
  const [speak, setSpeak] = useState<"" | "settings" | "record">(q.get("speak") === "1" ? "record" : "");
  useEffect(() => {
    const f = () => setSpeak("settings");
    window.addEventListener(SPEAK_REQUEST, f);
    return () => window.removeEventListener(SPEAK_REQUEST, f);
  }, []);
  const live = q.get("mq") === "1" ? { view: mqv.views["1"], onView: setMqv as never, onOpen: () => undefined } : queueProp;
  return (
    <div style={{ height: "100vh", display: "flex", flexDirection: "column" }}>
      {speak && <SpeakDialog conn={conn} pane={1} info={undefined} target="chat" settings={speak === "settings"} onClose={() => setSpeak("")} onOpenSettings={() => undefined} onSent={() => undefined} />}
      <header className="bt-termbar" style={{ display: "flex", alignItems: "center", gap: 6, height: 34, padding: "0 10px", background: "rgb(var(--bt-bg-panel))" }}>
        <span style={{ flex: 1, fontSize: 12 }}>{agentParam || "claude"} · beth-studio</span>
        <ChatModeSwitch mode={mode} onMode={setMode} />
      </header>
      <div ref={split.boxRef} className={`flex min-h-0 flex-1 ${mode === "both" && split.stacked ? "flex-col" : ""}`}>
        {mode !== "chat" && (
          <div className="relative min-h-[120px] min-w-0 flex-1" style={{ background: "rgb(var(--bt-bg-term))", color: "rgb(var(--bt-text-1))", font: "13px Consolas, monospace", padding: 12 }}>
            $ claude<br />
            ● Lendo ChatView.tsx…
          </div>
        )}
        {mode === "chat" && <ChatView paths={filePaths} onOpenFile={(p) => calls.push({ path: "abriu", body: p })} onOpenFolder={(p) => calls.push({ path: "pasta", body: p })} changes={changes} styleOverride={styleParam} stepsOverride={stepsParam} conn={conn} pane={1} title={q.get("title") ?? undefined} mode="chat" waiting={false} readOnly={false} onShowTerminal={() => setMode("terminal")} queue={live} bubbleOverride={q.get("bubble") as ChatBubble | undefined} className="flex-1" />}
        {mode === "both" && (
          <>
            <div {...split.dividerProps} />
            <ChatView
              styleOverride={styleParam} stepsOverride={stepsParam}
              conn={conn}
              pane={1}
              mode="both"
              waiting={false}
              readOnly={false}
              onShowTerminal={() => undefined}
              className={`shrink-0 ${split.stacked ? "min-h-[180px]" : "min-w-[260px]"}`}
              style={split.stacked ? { height: `${split.pct}%` } : { width: `${split.pct}%` }}
            />
          </>
        )}
      </div>
    </div>
  );
}

createRoot(document.getElementById("root")!).render(q.get("page") ? <SettingsDialog {...({ conn, catalog: { themes: [], fonts: [], themeById: new Map() }, settings: null, panes: [], sidebar: {}, notify: {}, onMessage: () => undefined, onClose: () => undefined } as never as Parameters<typeof SettingsDialog>[0])} initialSection={q.get("page") as "chat"} /> : q.get("settings") === "1" ? <div style={{ maxWidth: 760, margin: "24px auto" }}><ChatSection conn={conn} onMessage={() => undefined} /></div> : q.get("tones") === "1" ? <Tones /> : q.get("compare") === "1" ? <Compare /> : <Demo />);

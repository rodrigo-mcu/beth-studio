// Página de conferência visual do chat: só desenvolvimento (npm run dev, /dev/chat-preview.html),
// NÃO entra no build. Usa mensagens inventadas e uma conexão falsa; não toca o Studio nem o host.
// Parâmetros: ?theme=dark|light|navy&mode=chat|both&busy=1&band=1&away=1
import { createRoot } from "react-dom/client";
import { useState } from "react";
import "../src/index.css";
import { applyUI, LIGHT, NAVY_DARK, VSCODE_DARK } from "../src/lib/uiTheme.ts";
import { ChatView } from "../src/components/ChatView.tsx";
import { ChatModeSwitch, useChatSplit } from "../src/components/ChatModeSwitch.tsx";
import type { ChatBlock, ChatItem, ChatMode, ChatPoll } from "../src/lib/chat.ts";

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
items.push(U("img1", 99999, day(0, 11, 0), "veja ![image](C:/tmp/bethstudio/clipboard-images/nao-existe.png) isto"));
const grow = q.get("grow") === "1";
let rev = 1;
let sent = 0;
const busy = q.get("busy") === "1";
const conn = {
  api: async (path: string): Promise<unknown> => {
    if (path === "/api/chat/poll") {
      const first = sent === 0;
      const extra: ChatItem[] = [];
      if (grow && !first) {
        rev++;
        extra.push(A(`g${rev}`, 200000 + rev, day(0, 12, 0), [{ kind: "text", text: `Mensagem nova ${rev}: ${md.slice(0, 200)}` }]));
      }
      sent++;
      const p: ChatPoll = { state: "ok", session: "demo", epoch: 1, rev, reset: first, items: first ? items : extra, phase: busy ? "busy" : "idle", has_older: false, stats: { lines: 0, skipped: 0, read_kb: 0 } };
      return p;
    }
    return {};
  },
  paste: () => true,
  send: () => undefined,
  upload: async () => ({ text: "![image](x.png)" }),
  lastScreenText: () => (q.get("band") === "1" ? "Do you want to proceed?\n❯ 1. Yes\n  2. No" : ""),
} as never;

function Demo() {
  const [mode, setMode] = useState<ChatMode>((q.get("mode") as ChatMode) ?? "both");
  const split = useChatSplit(mode === "both");
  return (
    <div style={{ height: "100vh", display: "flex", flexDirection: "column" }}>
      <header className="bt-termbar" style={{ display: "flex", alignItems: "center", gap: 6, height: 34, padding: "0 10px", background: "rgb(var(--bt-bg-panel))" }}>
        <span style={{ flex: 1, fontSize: 12 }}>claude · beth-studio</span>
        <ChatModeSwitch mode={mode} onMode={setMode} />
      </header>
      <div ref={split.boxRef} className={`flex min-h-0 flex-1 ${mode === "both" && split.stacked ? "flex-col" : ""}`}>
        {mode !== "chat" && (
          <div className="relative min-h-[120px] min-w-0 flex-1" style={{ background: "rgb(var(--bt-bg-term))", color: "rgb(var(--bt-text-1))", font: "13px Consolas, monospace", padding: 12 }}>
            $ claude<br />
            ● Lendo ChatView.tsx…
          </div>
        )}
        {mode === "chat" && <ChatView conn={conn} pane={1} mode="chat" waiting={false} readOnly={false} onShowTerminal={() => setMode("terminal")} className="flex-1" />}
        {mode === "both" && (
          <>
            <div {...split.dividerProps} />
            <ChatView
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

createRoot(document.getElementById("root")!).render(<Demo />);

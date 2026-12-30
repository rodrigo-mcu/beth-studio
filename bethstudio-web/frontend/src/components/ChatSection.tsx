import { useEffect, useState } from "react";
import { saveChatWidth, useChatWidth } from "@/lib/chatWidth";
import { CHAT_STATE_EVENT, saveChatBubble, saveChatSteps, saveChatStyle, saveContextWindow, useChatBubble, useChatSteps, useChatStyle, useContextWindow } from "@/lib/chatPrefs";
import { CONTEXT_WINDOW_LABEL, type ContextWindow } from "@/lib/chatContext";
import type { Connection } from "@/lib/connection";
import { CHAT_BUBBLE_LABEL, CHAT_STEPS_LABEL, CHAT_STYLE_LABEL, CHAT_WIDTH_LABEL, type ChatBubble, type ChatSteps, type ChatStyle, EMPTY_CHAT_STATE, MODE_LABEL, type ChatWidth, type ChatMode, type ChatState } from "@/lib/chat";
import { SettingsChoice, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Chat do agente (chat_api.go). O padrão é "Só terminal":
// nada é lido nem desenhado até a pessoa escolher outra visão (aqui ou no botão do terminal).
const MODES: { mode: ChatMode; sub: string }[] = [
  { mode: "terminal", sub: "Como sempre foi" },
  { mode: "chat", sub: "A conversa em mensagens" },
  { mode: "both", sub: "Lado a lado" },
];

export function ChatSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [st, setSt] = useState<ChatState | null>(null);

  useEffect(() => {
    conn
      .api<ChatState>("/api/chat")
      .then(setSt)
      .catch(() => setSt(null));
  }, [conn]);

  const call = (path: string, body: Record<string, unknown>, ok: string) =>
    conn
      .api<ChatState>(path, body)
      .then((v) => {
        setSt(v);
        window.dispatchEvent(new Event(CHAT_STATE_EVENT));
        onMessage(ok);
      })
      .catch((e: Error) => onMessage(e.message));

  const width = useChatWidth();
  const bubble = useChatBubble();
  const style = useChatStyle();
  const steps = useChatSteps();
  const ctxWin = useContextWindow();
  const cur = st ?? EMPTY_CHAT_STATE;
  return (
    <>
      <div>
        <SettingsSectionLabel>Visão</SettingsSectionLabel>
        <SettingsGroup>
          <div className="flex gap-2 px-3 py-2" role="group" aria-label="Visão padrão dos terminais de agente">
            {MODES.map((m) => (
              <SettingsChoice
                key={m.mode}
                on={cur.default === m.mode}
                title={MODE_LABEL[m.mode]}
                sub={m.sub}
                onClick={() => void call("/api/chat/default", { mode: m.mode }, `Visão padrão: ${MODE_LABEL[m.mode]}`)}
              />
            ))}
          </div>
        </SettingsGroup>
      </div>
      <div>
        <SettingsSectionLabel>Aparência</SettingsSectionLabel>
        <SettingsGroup>
          <div className="flex gap-2 px-3 py-2" role="group" aria-label="Estilo do chat">
            {(["bubbles", "fluid", "margin", "clean"] as ChatStyle[]).map((v) => (
              <SettingsChoice
                key={v}
                on={style === v}
                title={`Estilo do chat: ${CHAT_STYLE_LABEL[v]}`}
                sub={v === "bubbles" ? "O original (padrão)" : v === "fluid" ? "Os passos recolhem, a resposta fica" : v === "margin" ? "Pedido e resposta na coluna; hora e ações ao lado" : "Muito espaço em branco; uma linha por ação"}
                onClick={() => saveChatStyle(v)}
              />
            ))}
          </div>
          {style !== "bubbles" && (
            <div className="flex gap-2 px-3 py-2" role="group" aria-label="Passos do agente">
              {(["auto", "open"] as ChatSteps[]).map((v) => (
                <SettingsChoice
                  key={v}
                  on={steps === v}
                  title={`Passos do agente: ${CHAT_STEPS_LABEL[v]}`}
                  sub={v === "auto" ? "Fica o resumo e a resposta (padrão)" : "Narração e ações à vista; dá para fechar"}
                  onClick={() => saveChatSteps(v)}
                />
              ))}
            </div>
          )}
          <div className="flex gap-2 px-3 py-2" role="group" aria-label="Largura do chat">
            {(["comfort", "wide", "full"] as ChatWidth[]).map((w) => (
              <SettingsChoice
                key={w}
                on={width === w}
                title={CHAT_WIDTH_LABEL[w]}
                sub={w === "comfort" ? "Coluna estreita" : w === "wide" ? "Padrão" : style !== "bubbles" ? "Mais espaço para tabela e código" : "Usa a janela toda"}
                onClick={() => saveChatWidth(w)}
              />
            ))}
          </div>
          <div className="flex gap-2 px-3 py-2" role="group" aria-label="Cor dos balões">
            {(["neutral", "accent", "amber"] as ChatBubble[]).map((b) => (
              <SettingsChoice
                key={b}
                on={bubble === b}
                title={`Balões: ${CHAT_BUBBLE_LABEL[b]}`}
                sub={b === "neutral" ? "Sem azul (padrão)" : b === "accent" ? "A cor de destaque do tema" : "Tons de âmbar"}
                onClick={() => saveChatBubble(b)}
              />
            ))}
          </div>
        </SettingsGroup>
      </div>
      <div>
        <SettingsSectionLabel>Contexto</SettingsSectionLabel>
        <SettingsGroup>
          <div className="flex gap-2 px-3 py-2" role="group" aria-label="Janela de contexto">
            {(["auto", "200k", "1m"] as ContextWindow[]).map((w) => (
              <SettingsChoice
                key={w}
                on={ctxWin === w}
                title={`Janela de contexto: ${CONTEXT_WINDOW_LABEL[w]}`}
                sub={w === "auto" ? "Pelo modelo; sem % se não conhecer" : "Para a % do rodapé"}
                onClick={() => saveContextWindow(w)}
              />
            ))}
          </div>
          <SettingsRow label="Mostrar o pensamento do agente" hint="Inclui no chat os blocos de raciocínio que o agente grava na conversa. Desligado por padrão.">
            <SettingsSwitch
              on={cur.internal}
              disabled={st === null}
              onChange={(v) => void call("/api/chat/internal", { on: v }, v ? "Pensamento do agente visível no chat" : "Pensamento do agente oculto")}
              label="Mostrar o pensamento do agente"
            />
          </SettingsRow>
        </SettingsGroup>
      </div>
      <SettingsHint>
        Mostra a conversa do Claude Code, do Codex ou do OpenCode (lida do que eles gravam no disco) como mensagens, no Windows e no WSL. O agente continua no terminal de sempre: o que você escreve no
        chat vai ao terminal como se tivesse digitado. Escolha por terminal no botão do chat na barra dele (ou Ctrl+Shift+K). A largura vale só no modo Só chat; nos estilos Fluido, Margem e Limpo ela muda a coluna central, e o texto mantém o tamanho de linha confortável. A janela de contexto só serve para a porcentagem no rodapé do chat (os tokens vêm do que o agente gravou na última resposta; no Codex a janela é a que ele informa). No Claude, só funciona em terminais cuja sessão o
        Retomar sessões gravou; no Codex e no OpenCode, quando dá para saber com certeza qual conversa é a do terminal. Pedidos de permissão e telas do agente (/model, /config…) continuam no terminal: o chat avisa e abre o terminal num clique. Com
        &quot;Só terminal&quot; nada é lido. No máximo 6 conversas ao vivo ao mesmo tempo, só dos terminais à vista.
      </SettingsHint>
    </>
  );
}

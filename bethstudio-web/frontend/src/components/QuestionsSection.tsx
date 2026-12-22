import { useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import type { ChatState } from "@/lib/chat";
import { SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Chat do agente > Perguntas do Claude em painel (claude_questions_api.go).
// Desligada por padrão.
export function QuestionsSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [on, setOn] = useState<boolean | null>(null);

  useEffect(() => {
    conn
      .api<ChatState>("/api/chat")
      .then((v) => setOn(!!v.questions))
      .catch(() => setOn(null));
  }, [conn]);

  const set = (next: boolean) =>
    conn
      .api<ChatState>("/api/chat/questions-enabled", { on: next })
      .then((v) => {
        setOn(!!v.questions);
        onMessage(v.questions ? "Perguntas do Claude em painel ligadas" : "Perguntas do Claude em painel desligadas");
      })
      .catch((e: Error) => onMessage(e.message));

  return (
    <div>
      <SettingsSectionLabel>Perguntas do Claude em painel</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Perguntas do Claude em painel"
          hint="Quando o Claude termina uma resposta com perguntas, o terminal mostra um selo (“3 perguntas”) que abre um painel ao lado para responder todas de uma vez."
        >
          <SettingsSwitch on={!!on} disabled={on === null} onChange={(v) => void set(v)} label="Perguntas do Claude em painel" />
        </SettingsRow>
      </SettingsGroup>
      <SettingsHint>
        As perguntas vêm da conversa que o Claude grava (a mesma do Chat do agente), nunca da tela: frases que terminam em “?”, itens de seções como
        “Pendências” ou “Decida” e as opções que ele escreveu (sim ou não, a) e b), 1. e 2., “continua ou sai?”). Código, links e citações não contam. Em cada
        pergunta você escolhe uma opção, escreve uma resposta curta ou pula; Responder manda uma mensagem só ao terminal, com as respondidas e a pergunta de
        cada uma. Nada é enviado com o Claude trabalhando. O menu de perguntas do próprio Claude (AskUserQuestion) continua no terminal. Também aparece no
        celular, acima do campo de mensagem.
      </SettingsHint>
    </div>
  );
}

import { AI_ACCOUNTS_CHANGED } from "./aiAccounts";
import { CHAT_STATE_EVENT } from "./chatPrefs";
import { CST_CHANGED } from "./claudeStudioHook";
import { TASKS_CHANGED_EVENT } from "./gitTasks";
import { onPapeis, setPapeisCached, type PapeisView } from "./papeis";
import { onSettingsMessage, relayEvents, settingsChannel, type SettingsMessage } from "./settingsWindow";

/** Liga o Studio e a janela separada de Configurações: roda nas duas páginas (settingsWindow.ts). */
export function startSettingsRelay(): () => void {
  const ch = settingsChannel();
  const offEvents = relayEvents(ch, window, [CHAT_STATE_EVENT, TASKS_CHANGED_EVENT, AI_ACCOUNTS_CHANGED, CST_CHANGED]);
  let applying = false;
  const offPapeis = onPapeis((view) => {
    if (!applying) ch?.postMessage({ t: "papeis", view } satisfies SettingsMessage);
  });
  const off = onSettingsMessage(ch, (m) => {
    if (m.t !== "papeis") return;
    applying = true;
    setPapeisCached(m.view as PapeisView | null);
    applying = false;
  });
  return () => {
    offEvents();
    offPapeis();
    off();
  };
}

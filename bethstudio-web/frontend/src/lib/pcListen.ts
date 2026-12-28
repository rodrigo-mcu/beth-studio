import type { AgentMenu } from "./agentMenu.ts";
import { applyPoll, EMPTY_CHAT, stateMessage, type ChatPoll } from "./chat.ts";
import type { Speaker } from "./speaker.ts";
import { answerChunks, speechChunks } from "./speakText.ts";

// "Ouvir a última resposta do agente" no Studio do PC: uma leitura por vez na janela inteira.
// O terminal sai da tela ao trocar de aba e a leitura continua; por isso o estado fica aqui, e não
// no componente. Nada da conversa vai a log. Testado em tests/pcListen.test.ts.

export const VOICE_PLACE = "Configurações > Voz e IA > Voz da leitura";

export interface PcListenState {
  /** terminal da leitura (ou do aviso) */
  pane: number | null;
  /** "" = botão da barra; senão, a resposta do chat */
  id: string;
  loading: boolean;
  note: string | null;
  /** o aviso se resolve na tela "Voz da leitura" */
  voiceNote: boolean;
  /** terminais à vista: cada um mostra o próprio controle */
  shown: ReadonlySet<number>;
}

export interface PcListenDeps {
  speaker: Pick<Speaker, "getSnapshot" | "stop" | "isMuted">;
  poll: (pane: number) => Promise<ChatPoll>;
  menu: (pane: number) => Promise<AgentMenu | null>;
  /** fecha o leitor da conversa aberto por poll */
  release: (pane: number) => void;
  syncVoice: () => Promise<void>;
  /** a voz escolhida pode falar? (a de um serviço, sempre) */
  voiceReady: () => Promise<boolean>;
  read: (key: string, chunks: string[]) => void;
  /** avisa as outras janelas do Studio que a leitura agora é aqui; termina quando elas já pararam */
  announce: () => Promise<void>;
}

const NOTHING = { pane: null, id: "", loading: false, note: null, voiceNote: false };

function stateNote(state: string): string {
  switch (state) {
    case "ok":
      return "Ainda não há resposta para ler.";
    case "wsl_parada":
      return "A distro do WSL deste terminal não está ligada.";
    case "limite":
      return stateMessage(state);
    case "erro":
      return "Não consegui ler a conversa agora. Clique em Ouvir de novo.";
  }
  return "Este terminal ainda não tem uma conversa gravada para ler.";
}

export class PcListen {
  private turn = 0;
  private counts = new Map<number, number>();
  private listeners = new Set<() => void>();
  private state: PcListenState = { ...NOTHING, shown: new Set() };
  private d: PcListenDeps;

  constructor(d: PcListenDeps) {
    this.d = d;
  }

  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => void this.listeners.delete(fn);
  };
  getSnapshot = () => this.state;

  private set(p: Partial<PcListenState>) {
    this.state = { ...this.state, ...p };
    this.listeners.forEach((fn) => fn());
  }

  /** Lendo (ou buscando) este terminal; com id, esta resposta do chat. */
  active(pane: number, id?: string): boolean {
    const s = this.state;
    return s.pane === pane && (id === undefined || s.id === id) && (s.loading || this.d.speaker.getSnapshot().status !== "idle");
  }

  togglePane(pane: number, chatOpen: boolean): Promise<void> {
    if (this.active(pane)) return Promise.resolve(this.stop());
    return this.start(pane, "", async () => {
      const [poll, menu] = await Promise.all([this.d.poll(pane), this.d.menu(pane).catch(() => null)]);
      if (!chatOpen) this.d.release(pane);
      return { chunks: answerChunks(applyPoll(EMPTY_CHAT, poll), menu), state: poll.state };
    });
  }

  toggleText(pane: number, id: string, text: string): Promise<void> {
    if (this.active(pane, id)) return Promise.resolve(this.stop());
    return this.start(pane, id, async () => ({ chunks: speechChunks(text), state: "ok" }));
  }

  private async start(pane: number, id: string, get: () => Promise<{ chunks: string[]; state: string }>) {
    this.stop();
    const mine = this.turn;
    if (this.d.speaker.isMuted()) return this.set({ pane, id, note: "O microfone está gravando. Termine a gravação para ouvir." });
    this.set({ pane, id, loading: true });
    const end = (note: string, voiceNote = false) => mine === this.turn && this.set({ loading: false, note, voiceNote });
    try {
      const [{ chunks, state }] = await Promise.all([get(), this.d.syncVoice()]);
      if (mine !== this.turn) return;
      if (!chunks.length) return void end(stateNote(state));
      const ready = await this.d.voiceReady();
      if (mine !== this.turn) return;
      if (!ready) return void end(`Este computador não tem voz em português. Escolha outra voz em ${VOICE_PLACE}.`, true);
      if (this.d.speaker.isMuted()) return void end("O microfone está gravando. Termine a gravação para ouvir.");
      await this.d.announce();
      if (mine !== this.turn) return;
      this.set({ loading: false });
      this.d.read(`${pane}:${id}`, chunks);
    } catch {
      end("Não consegui ler a conversa agora. Clique em Ouvir de novo.");
    }
  }

  /** Para a leitura e apaga o aviso. */
  stop() {
    this.turn++;
    this.d.speaker.stop();
    this.set(NOTHING);
  }

  /** Terminal que fechou não continua falando. */
  keepOnly(alive: ReadonlySet<number>) {
    if (this.state.pane !== null && !alive.has(this.state.pane)) this.stop();
  }

  /** Um terminal apareceu na tela; devolve o que desfaz. */
  show(pane: number): () => void {
    const add = (n: number) => {
      const c = (this.counts.get(pane) ?? 0) + n;
      if (c > 0) this.counts.set(pane, c);
      else this.counts.delete(pane);
      this.set({ shown: new Set(this.counts.keys()) });
    };
    add(1);
    return () => add(-1);
  }
}

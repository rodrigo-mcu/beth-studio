// Aparelho de mentira para o "Ouvir": anota o que foi falado, tocado e pedido à sessão de áudio.
import { Reader } from "../reader";

export function fakeReader() {
  const log: string[] = [];
  type Ev = { start(): void; end(): void; fail(p: "failed"): void };
  let last: Ev | null = null;
  const port = { position: 0 };
  const reader = new Reader({
    device: {
      speak: (text, rate, on) => {
        log.push(`fala ${rate} ${text}`);
        last = on;
      },
      stop: () => undefined,
    },
    player: {
      play: (uri, rate, from, on) => {
        log.push(`toca ${uri} ${rate} ${from}`);
        last = on;
      },
      stop: () => port.position,
      setRate: (r) => log.push(`rate ${r}`),
    },
    session: {
      begin: async () => void log.push("sessão: pega"),
      end: async () => void log.push("sessão: devolve"),
      awake: () => undefined,
    },
    saveRate: (r) => log.push(`guarda ${r}`),
  });
  return { reader, log, port, ev: () => last! };
}

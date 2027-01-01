// O aparelho por trás do "Ouvir" (src/chat/reader.ts): expo-speech para a voz do aparelho, expo-audio para o
// áudio que o PC manda. Nada aqui mexe na sessão de áudio antes de a pessoa tocar em ouvir.

import AsyncStorage from "@react-native-async-storage/async-storage";
import { createAudioPlayer, setAudioModeAsync, setIsAudioActiveAsync, type AudioPlayer } from "expo-audio";
import { activateKeepAwakeAsync, deactivateKeepAwake } from "expo-keep-awake";
import * as Speech from "expo-speech";
import { Platform } from "react-native";
import { iosRate, pickDeviceVoice, Reader, type DevicePort, type PlayerPort, type SessionPort } from "@/chat/reader";
import { parseRate } from "@/shared/speaker";
import { IDLE_MODE, READING_MODE } from "./audioMode";
import { voice } from "./service";

const RATE_KEY = "bethapp.speakRate";
const AWAKE_TAG = "beth-reading";

function deviceVoice(): DevicePort {
  let turn = 0;
  let voices: Promise<Speech.Voice[]> | null = null;
  return {
    speak(text, rate, on) {
      const mine = ++turn;
      voices ??= Speech.getAvailableVoicesAsync().catch(() => []);
      void voices.then((list) => {
        if (mine !== turn) return;
        const found = pickDeviceVoice(list);
        if (found === null) return on.fail("no-voice");
        Speech.speak(text, {
          language: found?.language ?? "pt-BR",
          voice: found?.identifier,
          rate: Platform.OS === "ios" ? iosRate(rate) : rate,
          onStart: () => {
            if (mine === turn) on.start();
          },
          onDone: () => {
            if (mine === turn) on.end();
          },
          onError: () => {
            if (mine === turn) on.fail("failed");
          },
        });
      });
    },
    stop() {
      turn++;
      void Speech.stop().catch(() => undefined);
    },
  };
}

function filePlayer(): PlayerPort {
  let player: AudioPlayer | null = null;
  let sub: { remove(): void } | null = null;
  const off = () => {
    sub?.remove();
    sub = null;
  };
  return {
    play(uri, rate, from, on) {
      off();
      try {
        // a sessão fica com o app entre um bloco e o próximo; quem a devolve é a sessão abaixo
        player ??= createAudioPlayer(null, { keepAudioSessionActive: true, updateInterval: 250 });
        const p = player;
        let started = false;
        p.replace({ uri });
        sub = p.addListener("playbackStatusUpdate", (s) => {
          if (s.playing && !started) {
            started = true;
            on.start();
          }
          if (s.didJustFinish && started) {
            off();
            on.end();
          }
        });
        p.setPlaybackRate(rate);
        if (from > 0) void p.seekTo(from).catch(() => undefined);
        p.play();
      } catch {
        off();
        on.fail("failed");
      }
    },
    stop() {
      off();
      if (!player) return 0;
      const at = player.currentTime;
      player.pause();
      return at;
    },
    setRate(rate) {
      player?.setPlaybackRate(rate);
    },
  };
}

function audioSession(): SessionPort {
  let chain: Promise<unknown> = Promise.resolve();
  const next = (fn: () => Promise<unknown>) => {
    chain = chain.then(fn).catch(() => undefined);
    return chain.then(() => undefined);
  };
  return {
    // só o modo: quem liga a sessão é a fala ou o tocador, quando começa
    begin: () => next(() => setAudioModeAsync(READING_MODE)),
    end: () =>
      next(async () => {
        // gravando, o modo é o da gravação
        if (voice.getSnapshot().recording) return;
        // avisa os outros apps de que a música pode voltar
        await setIsAudioActiveAsync(false).catch(() => undefined);
        await setAudioModeAsync(IDLE_MODE);
      }),
    awake(on) {
      if (on) void activateKeepAwakeAsync(AWAKE_TAG).catch(() => undefined);
      else void deactivateKeepAwake(AWAKE_TAG).catch(() => undefined);
    },
  };
}

let instance: Promise<Reader> | null = null;

function build(rate: number): Reader {
  return new Reader({ device: deviceVoice(), player: filePlayer(), session: audioSession(), saveRate: (r) => void AsyncStorage.setItem(RATE_KEY, String(r)).catch(() => undefined) }, rate);
}

/** Um leitor só no app: uma leitura por vez. */
export function nativeReader(): Promise<Reader> {
  instance ??= AsyncStorage.getItem(RATE_KEY)
    .catch(() => null)
    .then((v) => build(parseRate(v)));
  return instance;
}

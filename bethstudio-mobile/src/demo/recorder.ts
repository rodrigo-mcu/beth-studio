import { AudioModule, getRecordingPermissionsAsync, RecordingPresets, requestRecordingPermissionsAsync, setAudioModeAsync } from "expo-audio";
import { File } from "expo-file-system";
import { meterLevel } from "@/voice/recordedFile";

// Gravação da demonstração: grava de verdade (o microfone e a permissão são
// os do app), mas o arquivo é apagado ao parar. Nada entra na fila nem vai
// para rede nenhuma.

type Recorder = InstanceType<typeof AudioModule.AudioRecorder>;

export class DemoRecorder {
  private rec: Recorder | null = null;
  private startedAt = 0;

  get recording(): boolean {
    return this.rec != null;
  }

  /** "denied": microfone bloqueado; "ok": gravando. */
  async start(): Promise<"ok" | "denied" | "error"> {
    if (this.rec) return "ok";
    let perm = await getRecordingPermissionsAsync();
    if (!perm.granted && perm.canAskAgain) perm = await requestRecordingPermissionsAsync();
    if (!perm.granted) return "denied";
    try {
      await setAudioModeAsync({ allowsRecording: true, playsInSilentMode: true });
      // eslint-disable-next-line import/namespace -- AudioModule é a classe nativa; o plugin de import não resolve o tipo
      const rec = new AudioModule.AudioRecorder({ ...RecordingPresets.LOW_QUALITY, isMeteringEnabled: true });
      await rec.prepareToRecordAsync();
      rec.record();
      this.rec = rec;
      this.startedAt = Date.now();
      return "ok";
    } catch {
      this.rec = null;
      return "error";
    }
  }

  level(): number {
    try {
      return meterLevel((this.rec?.getStatus() as { metering?: number } | undefined)?.metering);
    } catch {
      return 0;
    }
  }

  /** Para, apaga o arquivo e devolve os segundos gravados. */
  async stop(): Promise<number> {
    const rec = this.rec;
    this.rec = null;
    if (!rec) return 0;
    const seconds = Math.max(1, Math.round((Date.now() - this.startedAt) / 1000));
    try {
      await rec.stop();
    } catch {
      /* já parado */
    }
    try {
      if (rec.uri) new File(rec.uri).delete();
    } catch {
      /* sem arquivo */
    }
    void setAudioModeAsync({ allowsRecording: false }).catch(() => undefined);
    return seconds;
  }
}

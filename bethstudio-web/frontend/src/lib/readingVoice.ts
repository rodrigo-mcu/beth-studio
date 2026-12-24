// "Voz da leitura" no celular: a do aparelho (padrão) ou uma da ElevenLabs, falada pelo PC
// (voicetts.go). A escolha fica no aparelho; a chave, só no PC. Testado em tests/readingVoice.test.ts.

export type CloudModel = "eleven_flash_v2_5" | "eleven_v4";

export const CLOUD_MODELS: { id: CloudModel; label: string; hint: string }[] = [
  { id: "eleven_flash_v2_5", label: "Rápida", hint: "Começa antes e gasta menos créditos." },
  { id: "eleven_v4", label: "Mais natural", hint: "A melhor qualidade; pode demorar mais para começar e gastar mais créditos." },
];

export interface ReadingVoice {
  engine: "device" | "eleven";
  voice: string;
  name: string;
  model: CloudModel;
}

export interface CloudVoice {
  id: string;
  name: string;
  gender?: string;
  accent?: string;
  portuguese?: boolean;
  own?: boolean;
}

export const DEVICE_VOICE: ReadingVoice = { engine: "device", voice: "", name: "", model: "eleven_flash_v2_5" };

export function parseReadingVoice(raw: string | null | undefined): ReadingVoice {
  try {
    const v = JSON.parse(raw ?? "null") as Partial<ReadingVoice> | null;
    if (!v || typeof v !== "object") return DEVICE_VOICE;
    const voice = typeof v.voice === "string" && /^[A-Za-z0-9]{8,64}$/.test(v.voice) ? v.voice : "";
    return {
      engine: v.engine === "eleven" && voice ? "eleven" : "device",
      voice,
      name: voice && typeof v.name === "string" ? v.name : "",
      model: CLOUD_MODELS.find((m) => m.id === v.model)?.id ?? DEVICE_VOICE.model,
    };
  } catch {
    return DEVICE_VOICE;
  }
}

export const voiceLabel = (v: ReadingVoice) => (v.engine === "eleven" ? `${v.name || "ElevenLabs"} (ElevenLabs)` : "Do aparelho");

/**
 * Frases -> blocos para a ElevenLabs: menos pedidos e entonação melhor. O primeiro bloco é curto,
 * para a voz começar logo.
 */
export function groupChunks(chunks: string[], max = 400, first = 120): string[] {
  const out: string[] = [];
  let cur = "";
  for (const c of chunks) {
    const s = /[.!?…:;,]$/.test(c) ? c : `${c}.`;
    if (cur && cur.length + s.length + 1 > (out.length ? max : first)) {
      out.push(cur);
      cur = s;
    } else cur = cur ? `${cur} ${s}` : s;
  }
  if (cur) out.push(cur);
  return out;
}

const plain = (s: string) =>
  s
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();

/** Lista da tela: a busca olha nome, gênero e sotaque; sem busca, vale "só português". */
export function filterVoices(list: CloudVoice[], query: string, onlyPt: boolean): CloudVoice[] {
  const q = plain(query.trim());
  if (q) return list.filter((v) => plain(`${v.name} ${voiceDetail(v)}`).includes(q));
  return onlyPt ? list.filter((v) => v.portuguese || v.own) : list;
}

export function voiceDetail(v: CloudVoice): string {
  const g = v.gender === "female" ? "feminina" : v.gender === "male" ? "masculina" : "";
  const accent = /^brazil/i.test(v.accent ?? "") ? "Brasil" : (v.accent ?? "");
  return [v.own ? "sua voz" : "", g, v.portuguese ? "português" : "", accent].filter(Boolean).join(", ");
}

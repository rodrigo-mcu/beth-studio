// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/readingVoice.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// "Voz da leitura" no celular: a do aparelho (padrão) ou a de um serviço, falada pelo PC
// (voicetts.go). A escolha é uma só, guardada no PC e mudada no PC ou no celular; a chave, só no PC. Testado em tests/readingVoice.test.ts.

export type CloudId = "elevenlabs" | "fishaudio" | "mistral" | "kokoro";

export interface CloudService {
  id: CloudId;
  name: string;
  /** no cartão da tela de escolha */
  about: string;
  /** lê neste PC (kokoro.go): sem chave, sem custo e sem o texto sair dele */
  local?: true;
  /** onde criar a chave */
  keysUrl: string;
  /** o que a chave precisa ter */
  keyHint?: string;
  /** o primeiro é o padrão; com um só, a tela não pergunta */
  models: { id: string; label: string; hint: string }[];
}

// Os modelos são os mesmos de ttsModels (voicetts.go).
export const CLOUD_SERVICES: CloudService[] = [
  {
    id: "kokoro",
    name: "Kokoro",
    about: "Roda no PC, sem custo. O texto não sai dele.",
    local: true,
    keysUrl: "",
    models: [{ id: "v1.0", label: "v1.0", hint: "" }],
  },
  {
    id: "elevenlabs",
    name: "ElevenLabs",
    about: "Muitas vozes. É a mais cara das três.",
    keysUrl: "https://elevenlabs.io/app/developers/api-keys",
    keyHint: "A chave precisa das permissões Text to Speech e Voices (leitura).",
    models: [
      { id: "eleven_flash_v2_5", label: "Rápida", hint: "Começa antes e gasta menos créditos." },
      { id: "eleven_v4", label: "Mais natural", hint: "A melhor qualidade; pode demorar mais para começar e gastar mais créditos." },
    ],
  },
  {
    id: "fishaudio",
    name: "Fish Audio",
    about: "Lê números e datas à moda do Brasil. Custa menos que a ElevenLabs.",
    keysUrl: "https://fish.audio/app/developers/api-keys/",
    models: [{ id: "s3-pro", label: "S3 Pro", hint: "" }],
  },
  {
    id: "mistral",
    name: "Mistral",
    about: "Poucas vozes em português. Custa menos que a ElevenLabs.",
    keysUrl: "https://console.mistral.ai/api-keys",
    models: [
      { id: "voxtral-mini-tts-3-1", label: "Mais nova", hint: "Voxtral 3.1, ainda em prévia na Mistral." },
      { id: "voxtral-mini-tts-3-0", label: "Estável", hint: "Voxtral 3." },
    ],
  },
];

/** Situação do Kokoro no PC. */
export interface KokoroStatus {
  supported: boolean;
  state: "absent" | "downloading" | "unpacking" | "ready";
  done: number;
  total: number;
  error?: string;
}

/** Os serviços que este PC oferece; programa antigo não manda a situação do Kokoro. */
export const servicesFor = (kokoro: KokoroStatus | null | undefined) => CLOUD_SERVICES.filter((s) => !s.local || !!kokoro?.supported);

export const megabytes = (n: number) => `${Math.round(n / 1e6)} MB`;

/** O que acontece com o texto lido, para a tela de escolha. */
export const costHint = (s: CloudService) => (s.local ? s.about : `${s.about} O texto lido vai para a ${s.name} e gasta o saldo da sua conta.`);

export const serviceOf = (id: CloudId) => CLOUD_SERVICES.find((s) => s.id === id) as CloudService;

export interface VoicePick {
  voice: string;
  name: string;
  model: string;
}

export interface ReadingVoice {
  engine: "device" | CloudId;
  /** a voz escolhida em cada serviço: trocar de serviço e voltar não perde a escolha */
  picks: Partial<Record<CloudId, VoicePick>>;
}

export interface CloudVoice {
  id: string;
  name: string;
  gender?: string;
  accent?: string;
  portuguese?: boolean;
  own?: boolean;
  community?: boolean;
}

export const DEVICE_VOICE: ReadingVoice = { engine: "device", picks: {} };

/** GET/POST /api/voice/tts/choice; saved false = ninguém escolheu ainda. */
export interface ReadingChoice {
  saved: boolean;
  choice: ReadingVoice;
  kokoro?: KokoroStatus;
}

export interface VoiceList {
  provider?: CloudId;
  configured: boolean;
  voices: CloudVoice[];
}

export const SAMPLE_TEXT = "Olá! É com esta voz que eu vou ler as respostas do agente.";

/** Muda a escolha num serviço; ele só passa a ler quando tem voz. */
export function withPick(v: ReadingVoice, id: CloudId, change: Partial<VoicePick>): ReadingVoice {
  const next = { ...pickOf(v, id), ...change };
  return { engine: next.voice ? id : "device", picks: { ...v.picks, [id]: next } };
}

/**
 * Escolher na tela do PC quem lê. Devolve o que salvar, ou null: já é ela, ou ainda não dá para usar
 * (falta baixar, a chave ou a voz) e a leitura continua com a voz em uso.
 */
export function chooseVoice(v: ReadingVoice, id: ReadingVoice["engine"], ready: boolean): ReadingVoice | null {
  if (id === v.engine) return null;
  if (id === "device") return { ...v, engine: "device" };
  if (!ready) return null;
  if (pickOf(v, id).voice) return withPick(v, id, {});
  return serviceOf(id).local ? withPick(v, id, { voice: "pf_dora", name: "Dora" }) : null;
}

/** Muda a qualidade; sem voz escolhida nesse serviço, quem lê continua o mesmo. */
export function withModel(v: ReadingVoice, id: CloudId, model: string): ReadingVoice {
  const next = withPick(v, id, { model });
  return pickOf(v, id).voice ? next : { ...next, engine: v.engine };
}

/** A escolha de um serviço; sem voz ainda, só o modelo padrão. */
export const pickOf = (v: ReadingVoice, id: CloudId): VoicePick => v.picks[id] ?? { voice: "", name: "", model: serviceOf(id).models[0]!.id };

function parsePick(id: CloudId, raw: unknown): VoicePick | undefined {
  const p = raw as Partial<VoicePick> | null | undefined;
  if (!p || typeof p !== "object") return undefined;
  const models = serviceOf(id).models;
  const voice = typeof p.voice === "string" && /^[A-Za-z0-9][A-Za-z0-9_-]{3,63}$/.test(p.voice) ? p.voice : "";
  return { voice, name: voice && typeof p.name === "string" ? p.name : "", model: models.find((m) => m.id === p.model)?.id ?? models[0]!.id };
}

export function parseReadingVoice(raw: string | null | undefined): ReadingVoice {
  try {
    const v = JSON.parse(raw ?? "null") as { engine?: string; picks?: Record<string, unknown> } | null;
    if (!v || typeof v !== "object") return DEVICE_VOICE;
    const picks: ReadingVoice["picks"] = {};
    for (const { id } of CLOUD_SERVICES) {
      const p = parsePick(id, v.picks?.[id]);
      if (p) picks[id] = p;
    }
    // formato de quando só havia a ElevenLabs: { engine: "eleven", voice, name, model }
    if (!v.picks) picks.elevenlabs = parsePick("elevenlabs", v);
    const want = v.engine === "eleven" ? "elevenlabs" : v.engine;
    const on = CLOUD_SERVICES.find((s) => s.id === want && picks[s.id]?.voice);
    return { engine: on?.id ?? "device", picks };
  } catch {
    return DEVICE_VOICE;
  }
}

export function voiceLabel(v: ReadingVoice): string {
  if (v.engine === "device") return "Do aparelho";
  const service = serviceOf(v.engine).name;
  const { name } = pickOf(v, v.engine);
  return name ? `${name} (${service})` : service;
}

/**
 * Frases -> blocos para um serviço de voz: menos pedidos e entonação melhor. O primeiro bloco é curto,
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

/**
 * Os blocos da voz escolhida. O Kokoro gera quase no dobro da velocidade da fala: blocos pequenos
 * começam logo e o seguinte fica pronto antes de o atual acabar.
 */
export const chunksFor = (id: CloudId, chunks: string[]) => (serviceOf(id).local ? groupChunks(chunks, 130, 60) : groupChunks(chunks));

/** Lista da tela: a busca olha nome, gênero e sotaque; sem busca, vale "só português". */
export function filterVoices(list: CloudVoice[], query: string, onlyPt: boolean): CloudVoice[] {
  const q = plain(query.trim());
  if (q) return list.filter((v) => plain(`${v.name} ${voiceDetail(v)}`).includes(q));
  return onlyPt ? list.filter((v) => v.portuguese || v.own) : list;
}

export function voiceDetail(v: CloudVoice): string {
  const g = v.gender === "female" ? "feminina" : v.gender === "male" ? "masculina" : "";
  const accent = /^brazil/i.test(v.accent ?? "") ? "Brasil" : (v.accent ?? "");
  return [v.own ? "sua voz" : "", g, v.portuguese ? "português" : "", accent, v.community ? "da comunidade" : ""].filter(Boolean).join(", ");
}

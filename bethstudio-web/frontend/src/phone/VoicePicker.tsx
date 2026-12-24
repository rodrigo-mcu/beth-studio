import { useEffect, useMemo, useState } from "react";
import { Check, Loader2, Play, Search, Square, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { CLOUD_MODELS, filterVoices, voiceDetail, type CloudModel, type CloudVoice, type ReadingVoice } from "@/lib/readingVoice";
import { getReadingVoice, hasDeviceVoice, sampleVoice, setReadingVoice, speaker, unlockVoice } from "./deviceVoice";
import { useSpeaker } from "./Listen";

// Tela "Voz da leitura": a do aparelho ou uma da ElevenLabs (voicetts.go).

let cache: { configured: boolean; voices: CloudVoice[] } | null = null;

export function VoicePicker({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [pref, setPref] = useState(getReadingVoice);
  const [cloud, setCloud] = useState(pref.engine === "eleven");
  const [data, setData] = useState(cache);
  const [err, setErr] = useState<string | null>(null);
  const [tries, setTries] = useState(0);
  const [query, setQuery] = useState("");
  const [onlyPt, setOnlyPt] = useState(true);
  const s = useSpeaker();

  useEffect(() => {
    if (!cloud) return;
    let alive = true;
    setErr(null);
    conn
      .api<{ configured: boolean; voices: CloudVoice[] }>("/api/voice/tts/voices")
      .then((r) => {
        if (!alive) return;
        cache = r;
        setData(r);
      })
      .catch((e: Error & { status?: number }) => {
        if (alive) setErr(e.status === 404 ? "O programa do PC ainda não tem esta função: reinicie o Studio." : e.message || "Não deu para buscar as vozes.");
      });
    return () => {
      alive = false;
    };
  }, [conn, cloud, tries]);

  // sair da tela cala o exemplo
  useEffect(() => () => speaker.stop(), []);

  const save = (v: ReadingVoice) => {
    speaker.stop();
    setPref(v);
    setReadingVoice(v);
  };
  const voices = data?.voices ?? [];
  const hasPt = voices.some((v) => v.portuguese || v.own);
  const shown = useMemo(() => filterVoices(voices, query, onlyPt && hasPt), [voices, query, onlyPt, hasPt]);

  return (
    <div className="p-voices" role="dialog" aria-modal="true" aria-label="Voz da leitura">
      <header className="p-voices__top">
        <h2>Voz da leitura</h2>
        <button type="button" className="p-icon-btn" aria-label="Fechar" onClick={onClose}>
          <X size={22} />
        </button>
      </header>
      <div className="p-voices__body">
        <div role="radiogroup" aria-label="De onde vem a voz">
          <button
            type="button"
            role="radio"
            aria-checked={!cloud}
            className="p-voices__src"
            onClick={() => {
              setCloud(false);
              save({ ...pref, engine: "device" });
            }}
          >
            <b>Do aparelho</b>
            <span>{hasDeviceVoice() ? "Sem custo. O texto não vai para um serviço de voz." : "Este aparelho não oferece voz para esta página."}</span>
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={cloud}
            className="p-voices__src"
            onClick={() => {
              setCloud(true);
              if (pref.voice) save({ ...pref, engine: "eleven" });
            }}
          >
            <b>ElevenLabs</b>
            <span>Mais natural. O texto lido vai para a ElevenLabs e gasta os créditos da sua conta.</span>
          </button>
        </div>
        {cloud && err && (
          <div className="p-voices__msg" role="alert">
            <p>{err}</p>
            <button type="button" onClick={() => setTries((n) => n + 1)}>
              Tentar de novo
            </button>
          </div>
        )}
        {cloud && !data && !err && (
          <p className="p-voices__msg">
            <Loader2 size={18} className="p-spin" /> Buscando as vozes…
          </p>
        )}
        {cloud && data && !data.configured && !err && (
          <div className="p-voices__msg">
            <p>
              Falta a chave da ElevenLabs. No Studio do PC, abra <b>Configurações › Voz e IA › Leitura das respostas</b> e cole a chave da ElevenLabs. Ela precisa das permissões Text to Speech e Voices
              (leitura).
            </p>
            <button type="button" onClick={() => setTries((n) => n + 1)}>
              Já cadastrei
            </button>
          </div>
        )}
        {cloud && data?.configured && !err && (
          <>
            <div className="p-seg" role="group" aria-label="Qualidade">
              {CLOUD_MODELS.map((m) => (
                <button key={m.id} type="button" aria-pressed={pref.model === m.id} onClick={() => save({ ...pref, model: m.id as CloudModel })}>
                  {m.label}
                </button>
              ))}
            </div>
            <p className="p-voices__hint">{CLOUD_MODELS.find((m) => m.id === pref.model)?.hint}</p>
            <div className="p-voices__find">
              <Search size={18} aria-hidden />
              <input type="search" value={query} placeholder="Buscar voz" aria-label="Buscar voz" autoCorrect="off" spellCheck={false} onChange={(e) => setQuery(e.target.value)} />
            </div>
            {hasPt && !query && (
              <label className="p-voices__pt">
                Só vozes em português e as suas
                <input type="checkbox" checked={onlyPt} onChange={(e) => setOnlyPt(e.target.checked)} />
              </label>
            )}
            {s.problem && s.key.startsWith("sample:") && (
              <p className="p-note p-note--err" role="alert">
                {s.detail || "Não deu para tocar o exemplo."}
              </p>
            )}
            {!pref.voice && <p className="p-voices__hint">Toque numa voz para escolher. Até lá, a leitura usa a voz do aparelho.</p>}
            <ul className="p-voices__list">
              {shown.map((v) => {
                const on = pref.engine === "eleven" && pref.voice === v.id;
                const playing = s.status === "playing" && s.key === `sample:${v.id}`;
                return (
                  <li key={v.id}>
                    <button type="button" className="p-voices__pick" aria-pressed={on} onClick={() => save({ ...pref, engine: "eleven", voice: v.id, name: v.name })}>
                      <span className="p-voices__ok">{on && <Check size={18} strokeWidth={3} aria-hidden />}</span>
                      <span className="p-voices__name">
                        {v.name}
                        <span>{voiceDetail(v)}</span>
                      </span>
                    </button>
                    <button
                      type="button"
                      className="p-icon-btn"
                      aria-label={playing ? `Parar o exemplo de ${v.name}` : `Ouvir exemplo de ${v.name}`}
                      onClick={() => {
                        if (playing) return speaker.stop();
                        unlockVoice();
                        sampleVoice(v.id, pref.model);
                      }}
                    >
                      {playing ? <Square size={16} fill="currentColor" /> : <Play size={20} />}
                    </button>
                  </li>
                );
              })}
            </ul>
            {shown.length === 0 && <p className="p-voices__msg">{query ? `Nenhuma voz com “${query}”.` : "Sua conta não tem vozes salvas."}</p>}
          </>
        )}
      </div>
    </div>
  );
}

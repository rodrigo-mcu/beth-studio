import { useEffect, useMemo, useState } from "react";
import { Check, Loader2, Play, Search, Square, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { costHint, filterVoices, pickOf, serviceOf, servicesFor, voiceDetail, withPick, type CloudId, type CloudService, type KokoroStatus, type ReadingChoice, type ReadingVoice, type VoiceList, type VoicePick } from "@/lib/readingVoice";
import { getReadingVoice, hasDeviceVoice, sampleVoice, setReadingVoice, speaker, syncReadingVoice, unlockVoice } from "@/lib/deviceVoice";
import { useSpeaker } from "./Listen";

// Tela "Voz da leitura": a do aparelho ou a de um serviço (voicetts.go).

const cache: Partial<Record<CloudId, VoiceList>> = {};
const OLD_PC = "O programa do PC ainda não tem esta função: reinicie o Studio.";

export function VoicePicker({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [pref, setPref] = useState(getReadingVoice);
  const [cloud, setCloud] = useState<CloudId | null>(pref.engine === "device" ? null : pref.engine);
  const [lists, setLists] = useState({ ...cache });
  const [err, setErr] = useState<string | null>(null);
  const [tries, setTries] = useState(0);
  const [unsaved, setUnsaved] = useState(false);
  const [newKey, setNewKey] = useState(false);
  const [kokoro, setKokoro] = useState<KokoroStatus | null>(null);
  const [query, setQuery] = useState("");
  const [onlyPt, setOnlyPt] = useState(true);
  const s = useSpeaker();

  useEffect(() => {
    setErr(null);
    setQuery("");
    setNewKey(false);
    if (!cloud) return;
    let alive = true;
    conn
      .api<VoiceList>(`/api/voice/tts/voices?provider=${cloud}`)
      .then((r) => {
        if (!alive) return;
        // o programa antigo só conhecia a ElevenLabs e responde as vozes dela para qualquer serviço
        if (r.provider !== cloud) return setErr(OLD_PC);
        cache[cloud] = r;
        setLists({ ...cache });
      })
      .catch((e: Error & { status?: number }) => {
        if (alive) setErr(e.status === 404 ? OLD_PC : e.message || "Não deu para buscar as vozes.");
      });
    return () => {
      alive = false;
    };
  }, [conn, cloud, tries]);

  // a voz pode ter sido trocada no PC
  useEffect(() => {
    void syncReadingVoice((path, body) => conn.api(path, body)).then(() => {
      const v = getReadingVoice();
      setPref(v);
      setCloud(v.engine === "device" ? null : v.engine);
    });
  }, [conn]);

  useEffect(() => {
    conn
      .api<ReadingChoice>("/api/voice/tts/choice")
      .then((r) => setKokoro(r.kokoro ?? null))
      .catch(() => undefined);
  }, [conn]);

  // sair da tela cala o exemplo
  useEffect(() => () => speaker.stop(), []);

  const save = (v: ReadingVoice) => {
    speaker.stop();
    setPref(v);
    setReadingVoice(v);
    setUnsaved(false);
    // PC antigo (404) não guarda a escolha: vale só neste aparelho, como antes
    conn.api("/api/voice/tts/choice", v).catch((e: Error & { status?: number }) => setUnsaved(e.status !== 404));
  };
  const service = cloud && serviceOf(cloud);
  const pick = cloud && pickOf(pref, cloud);
  /** muda a escolha do serviço aberto; ele só passa a ler quando tem voz */
  const choose = (id: CloudId, change: Partial<VoicePick>) => {
    save(withPick(pref, id, change));
  };
  const data = cloud ? lists[cloud] : undefined;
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
        <div className="p-voices__srcs" role="radiogroup" aria-label="De onde vem a voz">
          <button
            type="button"
            role="radio"
            aria-checked={!cloud}
            className="p-voices__src"
            onClick={() => {
              setCloud(null);
              save({ ...pref, engine: "device" });
            }}
          >
            Do aparelho
          </button>
          {servicesFor(kokoro).map((c) => (
            <button
              key={c.id}
              type="button"
              role="radio"
              aria-checked={cloud === c.id}
              className="p-voices__src"
              onClick={() => {
                setCloud(c.id);
                choose(c.id, {});
              }}
            >
              {c.name}
            </button>
          ))}
        </div>
        <p className="p-voices__hint">
          {service
            ? costHint(service)
            : hasDeviceVoice()
              ? "Sem custo. O texto não vai para um serviço de voz."
              : "Este aparelho não oferece voz para esta página."}
        </p>
        {unsaved && (
          <p className="p-note p-note--err" role="alert">
            O PC não guardou a escolha. Confira a conexão e toque na voz de novo.
          </p>
        )}
        {cloud && err && (
          <div className="p-voices__msg" role="alert">
            <p>{err}</p>
            <button type="button" onClick={() => setTries((n) => n + 1)}>
              Tentar de novo
            </button>
          </div>
        )}
        {service && !service.local && err && err !== OLD_PC && <KeyForm key={service.id} conn={conn} service={service} change onSaved={() => setTries((n) => n + 1)} />}
        {cloud && !data && !err && (
          <p className="p-voices__msg">
            <Loader2 size={18} className="p-spin" /> Buscando as vozes…
          </p>
        )}
        {service?.local && data && !data.configured && !err && (
          <div className="p-voices__msg">
            <p>O Kokoro ainda não está baixado no PC. Baixe lá, em Configurações › Voz e IA › Voz da leitura.</p>
            <button type="button" onClick={() => setTries((n) => n + 1)}>
              Já baixei
            </button>
          </div>
        )}
        {service && !service.local && data && !data.configured && !err && (
          <KeyForm key={service.id} conn={conn} service={service} onSaved={() => setTries((n) => n + 1)} />
        )}
        {cloud && service && pick && data?.configured && !err && (
          <>
            {service.models.length > 1 && (
              <>
                <div className="p-seg" role="group" aria-label="Qualidade">
                  {service.models.map((m) => (
                    <button key={m.id} type="button" aria-pressed={pick.model === m.id} onClick={() => choose(cloud, { model: m.id })}>
                      {m.label}
                    </button>
                  ))}
                </div>
                <p className="p-voices__hint">{service.models.find((m) => m.id === pick.model)?.hint}</p>
              </>
            )}
            {!service.local && (
              <div className="p-voices__find">
                <Search size={18} aria-hidden />
                <input type="search" value={query} placeholder="Buscar voz" aria-label="Buscar voz" autoCorrect="off" spellCheck={false} onChange={(e) => setQuery(e.target.value)} />
              </div>
            )}
            {hasPt && !query && !service.local && (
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
            {voices.some((v) => v.community) && <p className="p-voices__hint">As vozes “da comunidade” foram publicadas por usuários da {service.name}.</p>}
            {!pick.voice && <p className="p-voices__hint">Toque numa voz para escolher. Até lá, a leitura usa a voz do aparelho.</p>}
            <ul className="p-voices__list">
              {shown.map((v) => {
                const on = pick.voice === v.id;
                const playing = s.status === "playing" && s.key === `sample:${v.id}`;
                return (
                  <li key={v.id}>
                    <button type="button" className="p-voices__pick" aria-pressed={on} onClick={() => choose(cloud, { voice: v.id, name: v.name })}>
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
                        sampleVoice({ provider: cloud, voice: v.id, model: pick.model });
                      }}
                    >
                      {playing ? <Square size={16} fill="currentColor" /> : <Play size={20} />}
                    </button>
                  </li>
                );
              })}
            </ul>
            {shown.length === 0 && <p className="p-voices__msg">{query ? `Nenhuma voz com “${query}”.` : "Sua conta não tem vozes salvas."}</p>}
            {service.local ? null : newKey ? (
              <KeyForm conn={conn} service={service} change onSaved={() => setTries((n) => n + 1)} />
            ) : (
              <button type="button" className="p-voices__change" onClick={() => setNewKey(true)}>
                Trocar a chave da {service.name}
              </button>
            )}
          </>
        )}
      </div>
    </div>
  );
}

/** Colar a chave de um serviço: vai para o PC, que a testa e guarda cifrada. Ela nunca volta para cá. */
function KeyForm({ conn, service, change, onSaved }: { conn: Connection; service: CloudService; change?: boolean; onSaved: () => void }) {
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      await conn.api("/api/voice/tts/key", { provider: service.id, key: key.trim() });
      setKey("");
      onSaved();
    } catch (e) {
      const { status, message } = e as Error & { status?: number };
      setErr(status === 404 ? OLD_PC : `A chave não foi salva: ${message || "sem conexão com o PC"}.`);
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      className="p-voices__key"
      autoComplete="off"
      onSubmit={(e) => {
        e.preventDefault();
        if (key.trim() && !busy) void save();
      }}
    >
      <p>
        {change ? `Cole a chave nova da ${service.name}; ela substitui a atual.` : `Falta a chave da ${service.name}. `}
        {!change && (
          <>
            <a href={service.keysUrl} target="_blank" rel="noreferrer">
              Crie uma no site
            </a>{" "}
            e cole aqui.
          </>
        )}{" "}
        {service.keyHint}
      </p>
      <div className="p-voices__find">
        <input
          type="password"
          value={key}
          placeholder="Colar chave"
          aria-label={`Chave da ${service.name}`}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          onChange={(e) => setKey(e.target.value)}
        />
      </div>
      {err && (
        <p className="p-note p-note--err" role="alert">
          {err}
        </p>
      )}
      <button type="submit" disabled={busy || !key.trim()}>
        {busy ? "Conferindo a chave…" : "Salvar chave"}
      </button>
      <p className="p-voices__hint">A chave fica guardada no seu PC e não aparece mais aqui.</p>
    </form>
  );
}

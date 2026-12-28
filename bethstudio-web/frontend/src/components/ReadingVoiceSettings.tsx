import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Check, Loader2, Play, Search, Square } from "lucide-react";
import type { Connection } from "@/lib/connection";
import {
  CLOUD_SERVICES,
  DEVICE_VOICE,
  filterVoices,
  parseReadingVoice,
  pickOf,
  SAMPLE_TEXT,
  serviceOf,
  voiceDetail,
  withPick,
  type CloudId,
  type ReadingChoice,
  type ReadingVoice,
  type VoiceList,
} from "@/lib/readingVoice";
import { cn } from "@/lib/utils";
import { stopListening } from "./Listen";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// "Voz da leitura" no Studio do PC: a mesma escolha da tela do celular (phone/VoicePicker.tsx).

const FIELD = "h-8 bt-field bg-bg-term px-2 text-text-1";

/** keyField: o campo da chave do serviço; configured muda quando ela é salva ou apagada. */
export function ReadingVoiceSettings({ conn, configured, keyField }: { conn: Connection; configured: (id: CloudId) => boolean; keyField: (id: CloudId) => ReactNode }) {
  const [pref, setPref] = useState<ReadingVoice | null>(null);
  const [open, setOpen] = useState<CloudId | null>(null);
  const [list, setList] = useState<{ id: CloudId; data: VoiceList } | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [onlyPt, setOnlyPt] = useState(true);
  const [sample, setSample] = useState<{ voice: string; loading: boolean } | null>(null);
  const player = useRef<{ audio: HTMLAudioElement; url: string } | null>(null);
  const turn = useRef(0);
  const hasKey = !!open && configured(open);

  useEffect(() => {
    conn
      .api<ReadingChoice>("/api/voice/tts/choice")
      .then((r) => {
        const v = parseReadingVoice(JSON.stringify(r.choice));
        setPref(v);
        setOpen(v.engine === "device" ? null : v.engine);
      })
      .catch((e: Error & { status?: number }) => {
        setPref(DEVICE_VOICE);
        setErr(e.status === 404 ? "Reinicie o Studio para usar esta função." : e.message);
      });
  }, [conn]);

  useEffect(() => {
    setQuery("");
    setList(null);
    if (!open || !hasKey) return;
    let alive = true;
    setErr(null);
    conn
      .api<VoiceList>(`/api/voice/tts/voices?provider=${open}`)
      .then((data) => alive && setList({ id: open, data }))
      .catch((e: Error) => alive && setErr(e.message));
    return () => {
      alive = false;
    };
  }, [conn, open, hasKey]);

  const stop = () => {
    turn.current++;
    if (player.current) {
      player.current.audio.pause();
      URL.revokeObjectURL(player.current.url);
      player.current = null;
    }
    setSample(null);
  };
  useEffect(() => stop, []);

  const save = (v: ReadingVoice) => {
    stop();
    setPref(v);
    setErr(null);
    conn.api("/api/voice/tts/choice", v).catch((e: Error) => setErr(`A escolha não foi salva: ${e.message}`));
  };

  const play = (voice: string, model: string) => {
    stop();
    stopListening();
    setErr(null);
    const mine = turn.current;
    setSample({ voice, loading: true });
    conn
      .postBlob("/api/voice/tts", { provider: open, voice, model, text: SAMPLE_TEXT })
      .then((blob) => {
        if (mine !== turn.current) return;
        const url = URL.createObjectURL(blob);
        const audio = new Audio(url);
        player.current = { audio, url };
        audio.onended = () => mine === turn.current && stop();
        setSample({ voice, loading: false });
        return audio.play();
      })
      .catch((e: Error) => {
        if (mine !== turn.current) return;
        stop();
        setErr(`O exemplo não tocou: ${e.message}`);
      });
  };

  const voices = list && list.id === open ? list.data.voices : null;
  const hasPt = !!voices?.some((v) => v.portuguese || v.own);
  const shown = useMemo(() => filterVoices(voices ?? [], query, onlyPt && hasPt), [voices, query, onlyPt, hasPt]);
  const service = open && serviceOf(open);
  const pick = pref && open ? pickOf(pref, open) : null;

  return (
    <div>
      <SettingsSectionLabel>Voz da leitura (texto → voz)</SettingsSectionLabel>
      <SettingsHint className="mb-2">A voz que lê as respostas do agente no celular, pelo botão do alto-falante. A escolha vale para este PC e para os seus celulares.</SettingsHint>
      <SettingsGroup>
        <SettingsRow label="Quem lê" hint={service ? `${service.about} O texto lido vai para a ${service.name} e gasta o saldo da sua conta.` : "A voz de cada aparelho. Sem custo."}>
          <select
            aria-label="Quem lê"
            className={FIELD}
            value={open ?? "device"}
            disabled={!pref}
            onChange={(e) => {
              if (!pref) return;
              const id = CLOUD_SERVICES.find((s) => s.id === e.target.value)?.id ?? null;
              setOpen(id);
              save(id ? withPick(pref, id, {}) : { ...pref, engine: "device" });
            }}
          >
            <option value="device">Do aparelho</option>
            {CLOUD_SERVICES.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
                {configured(s.id) ? "" : " (sem chave)"}
              </option>
            ))}
          </select>
        </SettingsRow>
        {service && (
          <SettingsRow label={`Chave da ${service.name}`} hint={service.keyHint}>
            {keyField(service.id)}
          </SettingsRow>
        )}
        {service && pref && pick && hasKey && service.models.length > 1 && (
          <SettingsRow label="Qualidade" hint={service.models.find((m) => m.id === pick.model)?.hint}>
            <select aria-label="Qualidade" className={FIELD} value={pick.model} onChange={(e) => save(withPick(pref, service.id, { model: e.target.value }))}>
              {service.models.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.label}
                </option>
              ))}
            </select>
          </SettingsRow>
        )}
        {service && hasKey && !voices && !err && (
          <SettingsRow label="Buscando as vozes…">
            <Loader2 size={14} className="animate-spin text-text-3" />
          </SettingsRow>
        )}
        {service && pref && pick && hasKey && voices && (
          <div className="px-3 py-3">
            <div className="mb-2 flex flex-wrap items-center gap-3">
              <div className="flex min-w-[180px] flex-1 items-center gap-1.5 bt-field bg-bg-term px-2">
                <Search size={14} className="shrink-0 text-text-3" />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Buscar voz…"
                  aria-label="Buscar voz"
                  className="h-8 min-w-0 flex-1 bg-transparent text-[13px] text-text-1 outline-none placeholder:text-text-3"
                />
              </div>
              {hasPt && !query && (
                <span className="flex items-center gap-2 text-[12px] text-text-2">
                  Só vozes em português e as suas
                  <SettingsSwitch on={onlyPt} onChange={setOnlyPt} label="Só vozes em português e as suas" />
                </span>
              )}
            </div>
            {!pick.voice && <SettingsHint className="mb-2">Clique numa voz para escolher. Até lá, a leitura usa a voz do aparelho.</SettingsHint>}
            <ul className="max-h-64 overflow-y-auto bt-field bg-bg-term p-1" aria-label="Vozes">
              {shown.map((v) => {
                const on = pick.voice === v.id;
                const mine = sample?.voice === v.id ? sample : null;
                return (
                  <li key={v.id} className={cn("flex items-center gap-1 rounded pr-1", on ? "bg-accent-soft" : "hover:bg-bg-hover")}>
                    <button
                      type="button"
                      aria-pressed={on}
                      className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left text-[13px] text-text-1"
                      onClick={() => save(withPick(pref, service.id, { voice: v.id, name: v.name }))}
                    >
                      <span className="w-4 shrink-0 text-accent-text">{on && <Check size={14} aria-hidden />}</span>
                      <span className={cn("truncate", on && "font-semibold")}>{v.name}</span>
                      <span className="shrink-0 text-[11px] text-text-2">{voiceDetail(v)}</span>
                    </button>
                    <button
                      type="button"
                      className="flex h-7 w-7 shrink-0 items-center justify-center rounded text-text-2 hover:text-text-1"
                      aria-label={mine ? `Parar o exemplo de ${v.name}` : `Ouvir exemplo de ${v.name}`}
                      title={mine ? "Parar" : "Ouvir exemplo (gasta um pouco do saldo)"}
                      onClick={() => (mine ? stop() : play(v.id, pick.model))}
                    >
                      {mine ? mine.loading ? <Loader2 size={14} className="animate-spin" /> : <Square size={12} fill="currentColor" /> : <Play size={14} />}
                    </button>
                  </li>
                );
              })}
              {shown.length === 0 && <li className="px-2 py-2 text-[12px] text-text-3">{query ? `Nenhuma voz com “${query}”.` : "Sua conta não tem vozes salvas."}</li>}
            </ul>
            {voices.some((v) => v.community) && <SettingsHint className="mt-1">As vozes “da comunidade” foram publicadas por usuários da {service.name}.</SettingsHint>}
          </div>
        )}
        {err && (
          <div className="flex items-center gap-2 px-3 py-2 text-[12px] text-status-err" role="alert">
            <span className="min-w-0 flex-1">{err}</span>
            {open && hasKey && !voices && (
              <SettingsBtn
                onClick={() => {
                  const id = open;
                  setOpen(null);
                  window.setTimeout(() => setOpen(id), 0);
                }}
              >
                Tentar de novo
              </SettingsBtn>
            )}
          </div>
        )}
      </SettingsGroup>
    </div>
  );
}

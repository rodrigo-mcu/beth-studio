import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Check, ChevronRight, Loader2, Play, Search, Square } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { hasDeviceVoice, sampleDevice } from "@/lib/deviceVoice";
import {
  chooseVoice,
  CLOUD_SERVICES,
  DEVICE_VOICE,
  filterVoices,
  megabytes,
  parseReadingVoice,
  pickOf,
  SAMPLE_TEXT,
  serviceOf,
  servicesFor,
  voiceDetail,
  voiceLabel,
  withModel,
  withPick,
  type CloudId,
  type CloudService,
  type KokoroStatus,
  type ReadingChoice,
  type ReadingVoice,
  type VoiceList,
} from "@/lib/readingVoice";
import { cn } from "@/lib/utils";
import { stopListening } from "./Listen";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Ouvir respostas: a mesma escolha da tela "Voz da leitura" do celular (phone/VoicePicker.tsx).
// A opção marcada pode ainda não estar pronta (falta baixar, a chave ou a voz): até lá quem lê é a que
// tem "Em uso" (chooseVoice).

const ACCENT = { accentColor: "rgb(var(--bt-accent))" };
const DEVICE_SAMPLE = "device";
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
  const dropDevice = useRef<(() => void) | null>(null);
  const [kokoro, setKokoro] = useState<KokoroStatus | null>(null);
  const isReady = (id: CloudId) => (serviceOf(id).local ? kokoro?.state === "ready" : configured(id));
  const hasKey = !!open && isReady(open);
  const paid = (id: string | null) => CLOUD_SERVICES.some((s) => s.id === id && !s.local);
  const [showPaid, setShowPaid] = useState(false);

  useEffect(() => {
    conn
      .api<ReadingChoice>("/api/voice/tts/choice")
      .then((r) => {
        const v = parseReadingVoice(JSON.stringify(r.choice));
        setPref(v);
        setKokoro(r.kokoro ?? null);
        // um download em curso continua à vista ao voltar à página
        const loading = r.kokoro?.state === "downloading" || r.kokoro?.state === "unpacking";
        setOpen(v.engine !== "device" ? v.engine : loading ? "kokoro" : null);
        setShowPaid(paid(v.engine));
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
    dropDevice.current?.();
    dropDevice.current = null;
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

  const choose = (id: CloudId | null) => {
    stop();
    setErr(null);
    setOpen(id);
    const next = pref && chooseVoice(pref, id ?? "device", !id || isReady(id));
    if (next) save(next);
  };

  // a opção marcada acabou de ficar pronta (baixou, ou a chave foi salva): ela passa a ler
  const before = useRef<{ id: CloudId | null; ready: boolean }>({ id: null, ready: false });
  useEffect(() => {
    const was = before.current;
    before.current = { id: open, ready: hasKey };
    if (!pref || !open || was.id !== open || was.ready || !hasKey) return;
    const next = chooseVoice(pref, open, true);
    if (next) save(next);
  }, [open, hasKey]);

  const onKokoro = (st: KokoroStatus) => {
    setKokoro(st);
    // removido: o PC já voltou à voz do computador
    if (st.state === "absent" && kokoro?.state === "ready") setPref((v) => v && (v.engine === "kokoro" ? { ...v, engine: "device" } : v));
  };

  const playDevice = () => {
    stop();
    stopListening();
    setErr(null);
    const mine = turn.current;
    setSample({ voice: DEVICE_SAMPLE, loading: false });
    dropDevice.current = sampleDevice((problem) => {
      if (mine !== turn.current) return;
      dropDevice.current = null;
      stop();
      if (problem) setErr(problem === "no-voice" ? "Este computador não tem voz em português. Escolha outra opção acima." : "O computador não falou o exemplo.");
    });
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

  const local = servicesFor(kokoro).filter((s) => s.local);
  const waiting = !!pref && (open ?? "device") !== pref.engine;
  const playing = sample?.voice === DEVICE_SAMPLE;
  const paidOption = (s: CloudService) => (
    <VoiceOption key={s.id} title={s.name} hint={s.about} checked={open === s.id} inUse={pref?.engine === s.id} disabled={!pref} onChoose={() => choose(s.id)}>
      {!configured(s.id) && <span className="text-[12px] text-text-3">sem chave</span>}
    </VoiceOption>
  );

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Quem lê</SettingsSectionLabel>
        <div role="radiogroup" aria-label="Quem lê" className="space-y-2">
          <SettingsGroup>
            <VoiceOption title="Do computador" hint="Grátis. No celular, é a voz do próprio celular." checked={!!pref && !open} inUse={pref?.engine === "device"} disabled={!pref} onChoose={() => choose(null)} />
            {local.map((s) => (
              <KokoroOption key={s.id} conn={conn} st={kokoro as KokoroStatus} checked={open === s.id} inUse={pref?.engine === s.id} disabled={!pref} onChoose={() => choose(s.id)} onStatus={onKokoro} />
            ))}
          </SettingsGroup>
          <SettingsGroup>
            <button type="button" className="bt-settings-row bt-settings-row--click bt-voice-option" aria-expanded={showPaid} onClick={() => setShowPaid(!showPaid)}>
              <ChevronRight size={14} aria-hidden className={cn("shrink-0 text-text-2 transition-transform", showPaid && "rotate-90")} />
              <span className="bt-settings-row__text">
                <span className="bt-settings-row__label block">Serviços pagos</span>
                <span className="bt-settings-row__hint block">ElevenLabs, Fish Audio e Mistral, com a sua chave.</span>
              </span>
            </button>
            {showPaid && servicesFor(kokoro).filter((s) => !s.local).map(paidOption)}
          </SettingsGroup>
        </div>
        <SettingsHint className="mt-2">A escolha vale para este PC e para os seus celulares.</SettingsHint>
      </div>

      <div>
        <SettingsSectionLabel>{service ? `Voz: ${service.name}` : "Voz do computador"}</SettingsSectionLabel>
        {waiting && pref && (
          <SettingsHint className="mb-2">
            {service?.local ? (kokoro?.state === "absent" ? "Falta baixar" : "A voz está sendo preparada") : hasKey ? "Falta escolher a voz" : "Falta a chave"}. Até lá, quem lê é: {pref.engine === "device" ? "Do computador" : voiceLabel(pref)}.
          </SettingsHint>
        )}
        <SettingsGroup>
        {!service && (
          <SettingsRow label="Voz em português deste computador" hint="O texto não sai do computador.">
            <SettingsBtn disabled={!hasDeviceVoice()} onClick={() => (playing ? stop() : playDevice())}>
              {playing ? <Square size={11} fill="currentColor" /> : <Play size={12} />} {playing ? "Parar" : "Ouvir exemplo"}
            </SettingsBtn>
          </SettingsRow>
        )}
        {service?.local && !hasKey && <SettingsRow label="Três vozes brasileiras: Dora, Alex e Santa" hint="Roda neste PC, sem conta e sem custo. O texto não sai dele." />}
        {service && !service.local && (
          <SettingsRow label={`Chave da ${service.name}`} hint={[service.keyHint, `O texto lido vai para a ${service.name} e gasta o saldo da sua conta.`].filter(Boolean).join(" ")}>
            {keyField(service.id)}
          </SettingsRow>
        )}
        {service && pref && pick && hasKey && service.models.length > 1 && (
          <SettingsRow label="Qualidade" hint={service.models.find((m) => m.id === pick.model)?.hint}>
            <select aria-label="Qualidade" className={FIELD} value={pick.model} onChange={(e) => save(withModel(pref, service.id, e.target.value))}>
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
            <div className={cn("mb-2 flex-wrap items-center gap-3", service.local ? "hidden" : "flex")}>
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
                      title={mine ? "Parar" : service.local ? "Ouvir exemplo" : "Ouvir exemplo (gasta um pouco do saldo)"}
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
    </div>
  );
}

/** Uma opção de "Quem lê". O radio é o do navegador: as setas do teclado já funcionam. */
function VoiceOption(p: { title: string; hint: ReactNode; checked: boolean; inUse: boolean; disabled?: boolean; onChoose: () => void; children?: ReactNode }) {
  return (
    <div className={cn("bt-settings-row bt-voice-option", p.checked && "bg-accent-soft")}>
      <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
        <input type="radio" name="quem-le" className="h-4 w-4 shrink-0" style={ACCENT} checked={p.checked} disabled={p.disabled} onChange={p.onChoose} />
        <span className="bt-settings-row__text">
          <span className={cn("bt-settings-row__label block", p.checked && "font-semibold")}>{p.title}</span>
          <span className="bt-settings-row__hint block">{p.hint}</span>
        </span>
      </label>
      {(p.inUse || p.children) && (
        <div className="bt-settings-row__trail">
          {p.children}
          {p.inUse && (
            <span className="flex items-center gap-1 text-[12px] text-text-1">
              <Check size={13} className="text-status-ok" aria-hidden /> Em uso
            </span>
          )}
        </div>
      )}
    </div>
  );
}

/** O Kokoro na lista: baixar, acompanhar e remover ali mesmo (kokoro.go). */
function KokoroOption({
  conn,
  st,
  onStatus,
  ...option
}: {
  conn: Connection;
  st: KokoroStatus;
  onStatus: (st: KokoroStatus) => void;
  checked: boolean;
  inUse: boolean;
  disabled?: boolean;
  onChoose: () => void;
}) {
  const [err, setErr] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const busy = st.state === "downloading" || st.state === "unpacking";
  const report = useRef(onStatus);
  report.current = onStatus;

  useEffect(() => {
    if (!busy) return;
    const t = window.setInterval(() => {
      conn
        .api<KokoroStatus>("/api/voice/tts/kokoro")
        .then((r) => report.current(r))
        .catch(() => undefined);
    }, 700);
    return () => window.clearInterval(t);
  }, [conn, busy]);

  const act = (action: "download" | "cancel" | "remove") => {
    setErr(null);
    setSending(true);
    conn
      .api<KokoroStatus>("/api/voice/tts/kokoro", { action })
      .then((r) => report.current(r))
      .catch((e: Error) => setErr(e.message))
      .finally(() => setSending(false));
  };

  const problem = err ?? st.error;
  const hint = {
    absent: "Grátis, voz melhor. Roda neste PC e ocupa uns 400 MB.",
    downloading: `Baixando: ${megabytes(st.done)} de ${megabytes(st.total)}`,
    unpacking: "Preparando a voz. Leva cerca de um minuto.",
    ready: "Grátis, voz melhor. Enquanto lê, usa uns 600 MB de memória.",
  }[st.state];
  return (
    <>
      <VoiceOption {...option} title="Kokoro" hint={hint}>
        <div className="flex items-center gap-2">
          {st.state === "downloading" && <progress className="w-32" style={ACCENT} max={st.total} value={st.done} aria-label="Quanto já foi baixado" />}
          {st.state === "unpacking" && <Loader2 size={14} className="animate-spin text-text-3" />}
          {st.state === "absent" && (
            <SettingsBtn
              tone={option.checked ? "accent" : "neutral"}
              disabled={sending || option.disabled}
              onClick={() => {
                option.onChoose(); // quem baixa quer usar
                act("download");
              }}
            >
              {problem ? "Tentar de novo" : `Baixar (${megabytes(st.total)})`}
            </SettingsBtn>
          )}
          {busy && (
            <SettingsBtn disabled={sending} onClick={() => act("cancel")}>
              Cancelar
            </SettingsBtn>
          )}
          {st.state === "ready" && (
            <SettingsBtn disabled={sending} onClick={() => act("remove")}>
              Remover
            </SettingsBtn>
          )}
        </div>
      </VoiceOption>
      {problem && (
        <div className="px-3 py-2 text-[12px] text-status-err" role="alert">
          A voz não ficou pronta: {problem}.
        </div>
      )}
    </>
  );
}

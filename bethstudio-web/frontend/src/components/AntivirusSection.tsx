import { useCallback, useEffect, useMemo, useState } from "react";
import { FolderPlus, Loader2, ShieldCheck, ShieldOff } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

interface WorkFolder {
  label: string;
  path: string;
  /** já está fora do exame do Defender */
  added: boolean;
}

interface DefenderView {
  supported: boolean;
  antivirus: string[];
  defender: boolean;
  work?: WorkFolder[];
}

const key = (p: string) => p.toLowerCase();

/**
 * Configurações → Antivírus: uma lista só com as pastas que o Defender pode
 * deixar de examinar em tempo real (as do Studio, as dos projetos, os caches de
 * build e o que mais a pessoa escolher). Liga e desliga em cada pasta e aplica
 * tudo de uma vez, com um UAC para o que entra e outro para o que sai.
 */
export function AntivirusSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<DefenderView | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const [want, setWant] = useState<Record<string, boolean>>({});
  const [extra, setExtra] = useState<WorkFolder[]>([]);
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const load = useCallback(
    (fresh: boolean) =>
      conn
        .api<DefenderView>(`/api/perf/defender${fresh ? "?fresh=1" : ""}`)
        .then((v) => {
          setView(v);
          setFailed(null);
        })
        .catch((e: Error) => setFailed(e.message)),
    [conn],
  );
  useEffect(() => void load(true), [load]);

  const rows = useMemo(() => {
    const list = [...(view?.work ?? [])];
    for (const x of extra) if (!list.some((w) => key(w.path) === key(x.path))) list.push(x);
    return list;
  }, [view, extra]);

  const isOn = (w: WorkFolder) => want[key(w.path)] ?? w.added;
  const toAdd = rows.filter((w) => isOn(w) && !w.added).map((w) => w.path);
  const toRemove = rows.filter((w) => !isOn(w) && w.added).map((w) => w.path);
  const changes = toAdd.length + toRemove.length;

  if (failed) return <SettingsHint>{failed}</SettingsHint>;
  if (!view)
    return (
      <div className="flex items-center gap-2 text-[13px] text-text-2">
        <Loader2 size={14} className="animate-spin" /> Lendo as exclusões do Defender…
      </div>
    );
  if (!view.supported) return <SettingsHint>As exclusões do antivírus só existem no Windows.</SettingsHint>;

  const pick = () =>
    void conn
      .api<{ picked: boolean; path?: string }>("/api/pick-folder", {})
      .then((r) => {
        if (!r.picked || !r.path) return;
        const p = r.path;
        setExtra((x) => (x.some((w) => key(w.path) === key(p)) ? x : [...x, { label: "Escolhida por você", path: p, added: false }]));
        setWant((m) => ({ ...m, [key(p)]: true }));
      })
      .catch((e: Error) => onMessage(`Erro: ${e.message}`));

  const apply = async () => {
    setBusy(true);
    setResult(null);
    const done: string[] = [];
    try {
      if (toAdd.length) {
        await conn.api("/api/perf/defender/folders", { confirm: true, remove: false, paths: toAdd });
        done.push(toAdd.length === 1 ? "1 pasta saiu do exame" : `${toAdd.length} pastas saíram do exame`);
      }
      if (toRemove.length) {
        await conn.api("/api/perf/defender/folders", { confirm: true, remove: true, paths: toRemove });
        done.push(toRemove.length === 1 ? "1 pasta voltou a ser examinada" : `${toRemove.length} pastas voltaram a ser examinadas`);
      }
      setResult({ ok: true, text: `Pronto: ${done.join(" e ")}.` });
      setWant({});
      setExtra([]);
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Não foi possível concluir.";
      setResult({ ok: false, text: done.length ? `${done.join(" e ")}, mas: ${msg}` : msg });
    } finally {
      setBusy(false);
      setConfirming(false);
      void load(true);
    }
  };

  const av = view.antivirus.length ? view.antivirus.join(", ") : "não identificado";
  const excludedCount = rows.filter((w) => w.added).length;

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Pastas fora do exame do Windows Defender</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          Compilar, testar e o próprio Studio gravam milhares de arquivos, e o Defender examina cada um, o que deixa o PC lento. Ligue as pastas que ele
          pode deixar de examinar em tempo real. <strong>Ligue só pastas com código em que você confia.</strong> Disco inteiro, Windows, Downloads e a sua
          pasta de usuário são recusados. Antivírus deste PC: {av}.
        </SettingsHint>
        {!view.defender && (
          <SettingsPanel className="mb-2 text-[12px] text-text-1">
            O Windows Defender não é o antivírus deste PC, então os botões abaixo não funcionam. Adicione as pastas como exclusão no seu antivírus.
          </SettingsPanel>
        )}
        <SettingsGroup>
          {rows.map((w) => {
            const on = isOn(w);
            const changed = on !== w.added;
            return (
              <SettingsRow
                key={w.path}
                label={
                  <span className="inline-flex items-center gap-1.5">
                    {w.added ? <ShieldOff size={13} className="text-warn" /> : <ShieldCheck size={13} className="text-text-3" />}
                    {w.label}
                    {changed && <span className="text-[11px] text-accent-text">{on ? "· vai sair do exame" : "· vai voltar ao exame"}</span>}
                  </span>
                }
                hint={<span className="break-all font-mono text-[11px]">{w.path}</span>}
              >
                <SettingsSwitch
                  on={on}
                  disabled={busy || !view.defender}
                  onChange={(v) => setWant((m) => ({ ...m, [key(w.path)]: v }))}
                  label={`Tirar ${w.path} do exame`}
                />
              </SettingsRow>
            );
          })}
        </SettingsGroup>
        <SettingsHint className="mt-2">
          {excludedCount === 0 ? "Nenhuma destas pastas está fora do exame." : `${excludedCount} fora do exame agora (lido do registro do Defender).`}
        </SettingsHint>
      </div>

      {confirming ? (
        <SettingsPanel className="space-y-2 border border-warn text-[12px] text-text-1">
          <p>O Windows vai pedir permissão de administrador (UAC){toAdd.length && toRemove.length ? " duas vezes: uma para tirar e outra para devolver" : ""}.</p>
          {toAdd.length > 0 && (
            <>
              <p>Deixam de ser examinadas:</p>
              <ul className="list-disc pl-5 font-mono text-[11px]">
                {toAdd.map((p) => (
                  <li key={p} className="break-all">
                    {p}
                  </li>
                ))}
              </ul>
            </>
          )}
          {toRemove.length > 0 && (
            <>
              <p>Voltam a ser examinadas:</p>
              <ul className="list-disc pl-5 font-mono text-[11px]">
                {toRemove.map((p) => (
                  <li key={p} className="break-all">
                    {p}
                  </li>
                ))}
              </ul>
            </>
          )}
          <div className="flex gap-2">
            <SettingsBtn tone="accent" disabled={busy} onClick={() => void apply()}>
              {busy ? "Aguardando o Windows…" : "Continuar e pedir permissão"}
            </SettingsBtn>
            <SettingsBtn disabled={busy} onClick={() => setConfirming(false)}>
              Cancelar
            </SettingsBtn>
          </div>
        </SettingsPanel>
      ) : (
        <div className="flex flex-wrap gap-2">
          <SettingsBtn tone="accent" disabled={changes === 0 || !view.defender} onClick={() => setConfirming(true)}>
            {changes === 0 ? "Nada para aplicar" : changes === 1 ? "Aplicar 1 mudança" : `Aplicar ${changes} mudanças`}
          </SettingsBtn>
          {changes > 0 && (
            <SettingsBtn
              onClick={() => {
                setWant({});
                setExtra([]);
              }}
            >
              Desfazer
            </SettingsBtn>
          )}
          <SettingsBtn onClick={pick}>
            <FolderPlus size={13} /> Adicionar pasta…
          </SettingsBtn>
          <SettingsBtn
            onClick={() =>
              void conn.api("/api/perf/defender/open-security", {}).catch((e: Error) => onMessage(`Erro: ${e.message}`))
            }
          >
            Abrir a Segurança do Windows
          </SettingsBtn>
        </div>
      )}

      {result && (
        <p className={cn("text-[12px]", result.ok ? "text-ok" : "text-err")} role="status">
          {result.text}
        </p>
      )}
    </div>
  );
}

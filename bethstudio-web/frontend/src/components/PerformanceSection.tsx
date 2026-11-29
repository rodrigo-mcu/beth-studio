import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { isRemote } from "@/lib/remote";
import { readRendererPref, writeRendererPref, type RendererPref } from "@/lib/termRenderer";
import { cn } from "@/lib/utils";
import {
  SettingsBtn,
  SettingsChoice,
  SettingsGroup,
  SettingsHint,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
} from "./settings/SettingsUI";

interface DefenderPath {
  label: string;
  path: string;
}

interface WorkFolder {
  label: string;
  path: string;
  added: boolean;
}

interface DefenderView {
  supported: boolean;
  antivirus: string[];
  defender: boolean;
  paths: DefenderPath[];
  work?: WorkFolder[];
}

const RENDERERS: { id: RendererPref; title: string; sub: string }[] = [
  { id: "auto", title: "Automático (recomendado)", sub: "usa a placa de vídeo (WebGL) quando há uma de verdade; sem ela, ou se falhar, usa o modo compatível" },
  { id: "webgl", title: "Sempre WebGL", sub: "mais rápido na placa de vídeo; use se o automático escolher o modo compatível sem precisar" },
  { id: "dom", title: "Modo compatível", sub: "o desenho mais lento, mas funciona em qualquer PC; use se o WebGL causar falhas na tela" },
];

/** Configurações > Terminais > Desempenho: desenho do terminal e exclusões do Windows Defender. */
export function PerformanceSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [pref, setPref] = useState<RendererPref>(() => readRendererPref());
  const remote = isRemote();

  const choose = (p: RendererPref) => {
    writeRendererPref(p);
    setPref(p);
    onMessage("Salvo. Vale para os terminais abertos daqui em diante; recarregue a interface para aplicar a todos.");
  };

  return (
    <div className="space-y-5">
      <div>
        <SettingsSectionLabel>Desempenho: desenho do terminal</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          Se o Beth Studio está lento neste computador, o desenho do terminal é o primeiro lugar para olhar. Esta escolha vale só para esta tela.
        </SettingsHint>
        <div className="bt-settings-choice-grid">
          {RENDERERS.map((r) => (
            <SettingsChoice key={r.id} on={pref === r.id} onClick={() => choose(r.id)} title={r.title} sub={r.sub} />
          ))}
        </div>
      </div>
      {!remote && <DefenderBlock conn={conn} onMessage={onMessage} />}
    </div>
  );
}

function DefenderBlock({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<DefenderView | null>(null);
  const [failed, setFailed] = useState(false);
  const [confirming, setConfirming] = useState<"apply" | "remove" | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const load = useCallback(() => {
    conn
      .api<DefenderView>("/api/perf/defender")
      .then((v) => setView(v))
      .catch(() => setFailed(true));
  }, [conn]);
  useEffect(load, [load]);

  if (failed || !view || !view.supported) return null;

  const run = async (kind: "apply" | "remove") => {
    setBusy(true);
    setResult(null);
    try {
      const r = await conn.api<{ message: string }>(`/api/perf/defender/${kind}`, { confirm: true });
      setResult({ ok: true, text: r.message });
    } catch (e) {
      setResult({ ok: false, text: e instanceof Error ? e.message : "Não foi possível concluir." });
    } finally {
      setBusy(false);
      setConfirming(null);
    }
  };

  const openSecurity = () =>
    void conn
      .api("/api/perf/defender/open-security", {})
      .catch((e: Error) => onMessage(`Erro: ${e.message}`));

  const copy = (p: string) => {
    void navigator.clipboard
      ?.writeText(p)
      .then(() => onMessage("Caminho copiado"))
      .catch(() => onMessage("Não consegui copiar"));
  };

  const av = view.antivirus.length ? view.antivirus.join(", ") : "não identificado";

  return (
    <div>
      <SettingsSectionLabel>Desempenho: antivírus</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        O antivírus examina cada arquivo que o Beth Studio e o WebView2 gravam, e isso pesa em notebook lento. Você pode tirar só as pastas abaixo do exame em
        tempo real. <strong>Isso reduz a proteção dessas pastas</strong>: faça apenas se você confia nesta instalação. Antivírus detectado: {av}.
      </SettingsHint>
      <SettingsGroup className="mb-3">
        {view.paths.map((p) => (
          <SettingsRow key={p.path} label={p.label} hint={<span className="break-all font-mono text-[11px]">{p.path}</span>}>
            <SettingsBtn onClick={() => copy(p.path)}>Copiar</SettingsBtn>
          </SettingsRow>
        ))}
      </SettingsGroup>

      {confirming ? (
        <SettingsPanel className="space-y-2 border border-warn text-[12px] text-text-1">
          <p>
            {confirming === "apply"
              ? "O Windows vai pedir permissão de administrador (a janela azul do UAC). O Beth Studio não roda como administrador: só um comando do PowerShell, com as duas pastas acima, é executado com essa permissão."
              : "O Windows vai pedir permissão de administrador. As duas pastas acima voltam a ser examinadas pelo Defender."}
          </p>
          <div className="flex gap-2">
            <SettingsBtn tone="accent" disabled={busy} onClick={() => void run(confirming)}>
              {busy ? "Aguardando o Windows…" : "Continuar e pedir permissão"}
            </SettingsBtn>
            <SettingsBtn disabled={busy} onClick={() => setConfirming(null)}>
              Cancelar
            </SettingsBtn>
          </div>
        </SettingsPanel>
      ) : (
        <div className="flex flex-wrap gap-2">
          {view.defender ? (
            <>
              <SettingsBtn tone="accent" onClick={() => setConfirming("apply")}>
                Adicionar exclusões (pede permissão)
              </SettingsBtn>
              <SettingsBtn onClick={() => setConfirming("remove")}>Remover exclusões</SettingsBtn>
            </>
          ) : (
            <p className="text-[12px] text-text-2">O botão automático só funciona com o Windows Defender. No seu antivírus, adicione as pastas acima como exclusão.</p>
          )}
          <SettingsBtn onClick={openSecurity}>Abrir a Segurança do Windows</SettingsBtn>
        </div>
      )}

      {result && (
        <p className={cn("mt-2 text-[12px]", result.ok ? "text-ok" : "text-err")} role="status">
          {result.text}
        </p>
      )}

      {view.defender && <WorkFoldersBlock conn={conn} work={view.work ?? []} onChanged={load} />}

      <details className="mt-3 text-[12px] text-text-2">
        <summary className="cursor-pointer text-text-1">Fazer à mão, passo a passo</summary>
        <ol className="mt-2 list-decimal space-y-1 pl-5">
          <li>Abra a Segurança do Windows (botão acima) e vá em Proteção contra vírus e ameaças.</li>
          <li>Em “Configurações de proteção contra vírus e ameaças”, clique em Gerenciar configurações.</li>
          <li>Role até Exclusões e clique em Adicionar ou remover exclusões.</li>
          <li>Clique em Adicionar uma exclusão, escolha Pasta e selecione cada pasta da lista acima (use Copiar e cole no seletor).</li>
          <li>Para desfazer, volte aqui e remova a exclusão da mesma tela.</li>
        </ol>
      </details>
    </div>
  );
}

/**
 * Pastas de trabalho (perf_defender_folders.go): repositórios e caches de build
 * fora do exame em tempo real do Defender, com um UAC só para todas.
 */
function WorkFoldersBlock({ conn, work, onChanged }: { conn: Connection; work: WorkFolder[]; onChanged: () => void }) {
  const [picked, setPicked] = useState<Record<string, boolean>>({});
  const [extra, setExtra] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState<{ remove: boolean; paths: string[] } | null>(null);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const added = work.filter((w) => w.added);
  const offer = [...work.filter((w) => !w.added), ...extra.filter((e) => !work.some((w) => w.path.toLowerCase() === e.toLowerCase())).map((path) => ({ label: "Escolhida agora", path, added: false }))];
  const chosen = offer.filter((w) => picked[w.path]).map((w) => w.path);

  const browse = () =>
    void conn
      .api<{ picked: boolean; path?: string }>("/api/pick-folder", {})
      .then((r) => {
        if (r.picked && r.path) {
          const p = r.path;
          setExtra((x) => (x.includes(p) ? x : [...x, p]));
          setPicked((m) => ({ ...m, [p]: true }));
        }
      })
      .catch((e: Error) => setResult({ ok: false, text: e.message }));

  const run = async (remove: boolean, paths: string[]) => {
    setBusy(true);
    setResult(null);
    try {
      const r = await conn.api<{ message: string }>("/api/perf/defender/folders", { confirm: true, remove, paths });
      setResult({ ok: true, text: r.message });
      setPicked({});
      setExtra([]);
      onChanged();
    } catch (e) {
      setResult({ ok: false, text: e instanceof Error ? e.message : "Não foi possível concluir." });
    } finally {
      setBusy(false);
      setConfirming(null);
    }
  };

  return (
    <div className="mt-5">
      <SettingsSectionLabel>Desempenho: pastas de trabalho no antivírus</SettingsSectionLabel>
      <SettingsHint className="mb-2">
        Compilar e testar grava milhares de arquivos, e o Defender examina cada um. Marque as pastas dos seus projetos e os caches de build que ele pode
        deixar de examinar em tempo real. <strong>Só marque pastas com código em que você confia</strong>; pastas largas (disco inteiro, Windows, Downloads,
        sua pasta de usuário) são recusadas.
      </SettingsHint>
      {offer.length > 0 && (
        <SettingsGroup className="mb-2">
          {offer.map((w) => (
            <label key={w.path} className="flex cursor-pointer items-start gap-2 px-3 py-2 text-[13px]">
              <input
                type="checkbox"
                className="mt-0.5"
                checked={!!picked[w.path]}
                onChange={(e) => setPicked((m) => ({ ...m, [w.path]: e.target.checked }))}
              />
              <span className="min-w-0">
                <span className="text-text-1">{w.label}</span>
                <span className="block break-all font-mono text-[11px] text-text-3">{w.path}</span>
              </span>
            </label>
          ))}
        </SettingsGroup>
      )}
      {confirming ? (
        <SettingsPanel className="space-y-2 border border-warn text-[12px] text-text-1">
          <p>
            O Windows vai pedir permissão de administrador (UAC) uma vez.{" "}
            {confirming.remove ? "O Defender volta a examinar:" : "O Defender deixa de examinar em tempo real:"}
          </p>
          <ul className="list-disc pl-5 font-mono text-[11px]">
            {confirming.paths.map((p) => (
              <li key={p} className="break-all">
                {p}
              </li>
            ))}
          </ul>
          <div className="flex gap-2">
            <SettingsBtn tone="accent" disabled={busy} onClick={() => void run(confirming.remove, confirming.paths)}>
              {busy ? "Aguardando o Windows…" : "Continuar e pedir permissão"}
            </SettingsBtn>
            <SettingsBtn disabled={busy} onClick={() => setConfirming(null)}>
              Cancelar
            </SettingsBtn>
          </div>
        </SettingsPanel>
      ) : (
        <div className="flex flex-wrap gap-2">
          <SettingsBtn tone="accent" disabled={chosen.length === 0} onClick={() => setConfirming({ remove: false, paths: chosen })}>
            {chosen.length > 1 ? `Excluir ${chosen.length} pastas do exame` : "Excluir do exame"}
          </SettingsBtn>
          <SettingsBtn onClick={browse}>Escolher outra pasta…</SettingsBtn>
        </div>
      )}
      {added.length > 0 && (
        <>
          <SettingsHint className="mb-1 mt-4">Pastas que o Beth Studio já tirou do exame:</SettingsHint>
          <SettingsGroup>
            {added.map((w) => (
              <SettingsRow key={w.path} label={w.label} hint={<span className="break-all font-mono text-[11px]">{w.path}</span>}>
                <SettingsBtn disabled={busy || !!confirming} onClick={() => setConfirming({ remove: true, paths: [w.path] })}>
                  Remover
                </SettingsBtn>
              </SettingsRow>
            ))}
          </SettingsGroup>
        </>
      )}
      {result && (
        <p className={cn("mt-2 text-[12px]", result.ok ? "text-ok" : "text-err")} role="status">
          {result.text}
        </p>
      )}
    </div>
  );
}

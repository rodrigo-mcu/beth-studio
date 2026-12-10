import { useEffect, useState } from "react";
import { Plus, RotateCcw, Trash2 } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { papeisDraftError, setPapeisCached, type Papel, type PapelRepo, type PapeisView } from "@/lib/papeis";
import {
  SettingsBtn,
  SettingsGroup,
  SettingsHint,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
  SettingsSwitch,
} from "./settings/SettingsUI";

// Configurações > Sessões e processos > Papéis de agentes (papeis.go). Desligado por padrão.

const input = "min-w-0 rounded border border-border bg-bg-term px-2 py-1 text-[12px]";
const area = input + " min-h-[4.5rem] w-full resize-y leading-snug";

export function PapeisSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<PapeisView | null>(null);
  const [papeis, setPapeis] = useState<Papel[]>([]);
  const [repos, setRepos] = useState<PapelRepo[]>([]);
  const [dirty, setDirty] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const apply = (v: PapeisView) => {
    setView(v);
    setPapeis(v.papeis);
    setRepos(v.repos);
    setDirty(false);
    setPapeisCached(v);
  };

  useEffect(() => {
    conn
      .api<PapeisView>("/api/papeis")
      .then(apply)
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, [conn]);

  const save = (next: Partial<PapeisView>, msg: string) => {
    if (!view) return;
    const body = { enabled: view.enabled, note: view.note, papeis, repos, ...next };
    const bad = papeisDraftError(body);
    if (bad) {
      setErr(bad);
      return;
    }
    setErr(null);
    conn
      .api<PapeisView>("/api/papeis/save", body)
      .then((v) => {
        apply(v);
        onMessage(msg);
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  };

  if (!view) return <SettingsHint>{err ?? "Carregando os papéis…"}</SettingsHint>;

  const editP = (i: number, patch: Partial<Papel>) => {
    setPapeis((xs) => xs.map((x, j) => (j === i ? { ...x, ...patch } : x)));
    setDirty(true);
  };
  const editR = (i: number, patch: Partial<PapelRepo>) => {
    setRepos((xs) => xs.map((x, j) => (j === i ? { ...x, ...patch } : x)));
    setDirty(true);
  };

  return (
    <div className="space-y-3 text-[13px] text-text-1">
      <SettingsSectionLabel>Papéis de agentes</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Papéis de agentes"
          hint="Ao abrir Claude ou Codex pelo Studio (Nova aba, atalhos do celular, abrir em outra pasta), o agente recebe as instruções do papel escolhido e as do repositório. Desligado, os comandos ficam como sempre."
        >
          <SettingsSwitch on={view.enabled} onChange={(on) => save({ enabled: on }, on ? "Papéis ligados" : "Papéis desligados")} label="Papéis de agentes" />
        </SettingsRow>
        <SettingsRow
          label="Nota de progresso"
          hint="O agente mantém .beth/notas.md na pasta da tarefa (progresso, decisões, próximos passos) e o botão Nota no cabeçalho do terminal mostra o arquivo. O Studio põe .beth/ no .git/info/exclude, então a nota não entra em commits."
        >
          <SettingsSwitch
            on={view.note}
            disabled={!view.enabled}
            onChange={(on) => save({ note: on }, on ? "Nota de progresso ligada" : "Nota de progresso desligada")}
            label="Nota de progresso"
          />
        </SettingsRow>
      </SettingsGroup>

      {view.enabled && (
        <>
          <SettingsHint>Papéis: o texto entra no fim das instruções do agente (Claude: --append-system-prompt-file; Codex: developer_instructions).</SettingsHint>
          <div className="space-y-2">
            {papeis.map((p, i) => (
              <SettingsPanel key={p.id || `n${i}`} className="grid grid-cols-[1fr_auto] gap-2">
                <div className="space-y-2">
                  <input className={input + " w-full font-semibold"} placeholder="Nome do papel" value={p.name} maxLength={40} onChange={(e) => editP(i, { name: e.target.value })} />
                  <textarea className={area} placeholder="Instruções do papel" value={p.instructions} maxLength={8000} onChange={(e) => editP(i, { instructions: e.target.value })} />
                </div>
                <button
                  type="button"
                  className="self-start rounded p-1.5 text-text-2 hover:bg-bg-hover hover:text-status-err"
                  title="Apagar este papel"
                  onClick={() => (setPapeis((xs) => xs.filter((_, j) => j !== i)), setDirty(true))}
                >
                  <Trash2 size={14} />
                </button>
              </SettingsPanel>
            ))}
          </div>
          <div className="flex flex-wrap gap-2">
            <SettingsBtn onClick={() => (setPapeis((xs) => [...xs, { id: "", name: "", instructions: "" }]), setDirty(true))}>
              <Plus size={12} className="mr-1 inline" />
              Novo papel
            </SettingsBtn>
            {view.modelos && (
              <SettingsBtn
                title="Acrescenta os modelos que faltam (Revisor, Testador, Implementador, Documentador)"
                onClick={() => {
                  const have = new Set(papeis.map((p) => p.id));
                  const add = (view.modelos ?? []).filter((m) => !have.has(m.id));
                  if (add.length) {
                    setPapeis((xs) => [...xs, ...add]);
                    setDirty(true);
                  }
                }}
              >
                <RotateCcw size={12} className="mr-1 inline" />
                Restaurar os modelos
              </SettingsBtn>
            )}
          </div>

          <SettingsHint>Instruções por repositório: valem para todo agente aberto nessa pasta ou numa subpasta. Ficam neste PC, não no repositório.</SettingsHint>
          <div className="space-y-2">
            {repos.map((r, i) => (
              <SettingsPanel key={`r${i}`} className="grid grid-cols-[1fr_auto] gap-2">
                <div className="space-y-2">
                  <input
                    className={input + " w-full font-mono"}
                    placeholder="Pasta (C:\repo\projeto ou /home/...)"
                    value={r.path}
                    spellCheck={false}
                    onChange={(e) => editR(i, { path: e.target.value })}
                  />
                  <textarea className={area} placeholder="Instruções para este repositório" value={r.text} maxLength={8000} onChange={(e) => editR(i, { text: e.target.value })} />
                </div>
                <button
                  type="button"
                  className="self-start rounded p-1.5 text-text-2 hover:bg-bg-hover hover:text-status-err"
                  title="Apagar"
                  onClick={() => (setRepos((xs) => xs.filter((_, j) => j !== i)), setDirty(true))}
                >
                  <Trash2 size={14} />
                </button>
              </SettingsPanel>
            ))}
          </div>
          <div className="flex flex-wrap gap-2">
            <SettingsBtn onClick={() => (setRepos((xs) => [...xs, { path: "", text: "" }]), setDirty(true))}>
              <Plus size={12} className="mr-1 inline" />
              Novo repositório
            </SettingsBtn>
            <SettingsBtn tone="accent" disabled={!dirty} onClick={() => save({}, "Papéis salvos")}>
              Salvar papéis
            </SettingsBtn>
          </div>
        </>
      )}
      {err && <div className="text-status-err">{err}</div>}
    </div>
  );
}

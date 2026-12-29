import { useCallback, useEffect, useState } from "react";
import { ChevronDown, ChevronRight, Loader2, Plus } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import {
  affectedText,
  defaultSide,
  formFromCatalog,
  formFromProvider,
  keyStatus,
  MODEL_TIP,
  parseTokens,
  type CstCatalogItem,
  type CstForm,
  type CstProvider,
  type CstView,
  type KeyTone,
} from "@/lib/claudeStudio";
import { cstRefresh } from "@/lib/claudeStudioHook";
import { formatTokens } from "@/lib/chatContext";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel } from "./settings/SettingsUI";

// Configurações > Claude Studio (claude_studio_api.go).

const field = "h-7 w-full min-w-0 bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
const TONE: Record<KeyTone, string> = { ok: "text-status-ok", bad: "text-status-err", none: "text-status-warn", idle: "text-text-3" };

type ApiError = Error & { data?: { code?: string } };

export function ClaudeStudioSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<CstView | null>(null);
  const [err, setErr] = useState("");
  const [picked, setPicked] = useState("");
  const [busy, setBusy] = useState("");
  const [choosing, setChoosing] = useState(false);
  const [confirm, setConfirm] = useState<string | null>(null);
  const [fail, setFail] = useState<{ id: string; msg: string; code?: string } | null>(null);
  const [form, setForm] = useState<CstForm | null>(null);
  const [removing, setRemoving] = useState("");

  useEffect(() => {
    let alive = true;
    conn
      .api<CstView>("/api/claude-studio")
      .then((v) => {
        if (!alive) return;
        setView(v);
        // o saldo vem depois, para não segurar a página
        if (v.providers.some((p) => p.has_key))
          conn
            .api<CstView>("/api/claude-studio/balance", {})
            .then((b) => alive && setView((cur) => (cur ? { ...cur, providers: cur.providers.map((p) => ({ ...p, balance: b.providers.find((x) => x.id === p.id)?.balance ?? p.balance })) } : b)))
            .catch(() => undefined);
      })
      .catch((e: Error) => alive && setErr(e.message));
    return () => {
      alive = false;
    };
  }, [conn]);

  const call = useCallback(
    async (path: string, body: unknown, tag: string): Promise<CstView | null> => {
      setBusy(tag);
      setErr("");
      try {
        const v = await conn.api<CstView>(`/api/claude-studio/${path}`, body);
        setView(v);
        cstRefresh(conn);
        return v;
      } finally {
        setBusy("");
      }
    },
    [conn],
  );

  if (!view) return err ? <SettingsHint className="text-status-err">Não consegui ler o Claude Studio: {err}</SettingsHint> : <SettingsHint>Lendo o perfil…</SettingsHint>;

  const sideId = view.sides.some((s) => s.id === picked) ? picked : defaultSide(view.sides);
  const side = view.sides.find((s) => s.id === sideId);
  const inUse = view.providers.find((p) => p.id === side?.provider);
  const ready = !!side && side.running && !side.error;
  const report = (e: unknown) => setErr((e as Error).message);

  const use = async (p: CstProvider, force = false) => {
    setFail(null);
    try {
      await call("use", { id: p.id, side: sideId, force }, "use");
      setConfirm(null);
      setChoosing(false);
      onMessage(`Claude Studio: ${p.name} em uso`);
    } catch (e) {
      setFail({ id: p.id, msg: (e as Error).message, code: (e as ApiError).data?.code });
    }
  };
  const test = async (p: CstProvider) => {
    setFail(null);
    try {
      await call("test", { id: p.id, side: sideId }, `test:${p.id}`);
    } catch (e) {
      report(e);
    }
  };
  const confirmBox = (p: CstProvider) => (
    <div className="mt-2 space-y-2 rounded-md border border-border bg-bg-panel p-2.5 text-[12px] text-text-2">
      <div>
        Usar <b className="text-text-1">{p.name}</b> em <b className="text-text-1">{side?.label}</b>? {affectedText(side?.terminals.length ?? 0)}
      </div>
      {fail?.id === p.id && (
        <div className="text-status-err" role="alert">
          Nada mudou. {fail.msg}
        </div>
      )}
      <div className="flex flex-wrap gap-1.5">
        <SettingsBtn tone="accent" disabled={!!busy} onClick={() => void use(p)}>
          {busy === "use" ? "Testando…" : "Testar e trocar"}
        </SettingsBtn>
        {fail?.id === p.id && fail.code === "nao_verificado" && (
          <SettingsBtn disabled={!!busy} onClick={() => void use(p, true)}>
            Trocar sem testar
          </SettingsBtn>
        )}
        <SettingsBtn
          disabled={!!busy}
          onClick={() => {
            setConfirm(null);
            setFail(null);
          }}
        >
          Cancelar
        </SettingsBtn>
      </div>
    </div>
  );

  return (
    <div className="space-y-3">
      {view.sides.length > 1 && (
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="Onde o Claude roda">
          {view.sides.map((s) => (
            <button
              key={s.id}
              type="button"
              aria-pressed={s.id === sideId}
              className={cn("bt-settings-btn", s.id === sideId && "bt-settings-btn--accent")}
              onClick={() => {
                setPicked(s.id);
                setConfirm(null);
                setFail(null);
              }}
            >
              {s.label}
            </button>
          ))}
        </div>
      )}

      <SettingsPanel>
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <div className="text-[11.5px] text-text-3">Em uso{side ? ` · ${side.label}` : ""}</div>
            <div className="truncate text-[16px] font-semibold text-text-1">{inUse?.name ?? "Nenhum provedor"}</div>
            {inUse && (
              <div className="truncate text-[12px] text-text-2">
                {side?.model}
                {side?.context ? `, contexto de ${formatTokens(side.context)}` : ""}
              </div>
            )}
            <div className="text-[12px] text-text-3">
              {side?.error || (side && !side.running ? "Desligado agora. Ligue para trocar." : affectedText(side?.terminals.length ?? 0).replace(/ muda.*$/, " neste perfil."))}
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap justify-end gap-1.5">
            {side?.can_undo && (
              <SettingsBtn
                disabled={!!busy || !ready}
                title="Volta ao provedor de antes da última troca"
                onClick={() => void call("undo", { side: sideId }, "undo").then(() => onMessage("Claude Studio: voltou ao provedor anterior"), report)}
              >
                Voltar ao anterior
              </SettingsBtn>
            )}
            <SettingsBtn tone="accent" disabled={!!busy || !ready || view.providers.length === 0} onClick={() => setChoosing(!choosing)}>
              Trocar
            </SettingsBtn>
          </div>
        </div>
        {side?.stale && inUse && (
          <div className="mt-2 flex items-center gap-2 text-[12px] text-status-warn">
            <span className="flex-1">Você editou este provedor depois da troca; o Claude ainda usa a versão anterior.</span>
            <SettingsBtn disabled={!!busy || !ready} onClick={() => (setChoosing(true), setConfirm(inUse.id))}>
              Aplicar
            </SettingsBtn>
          </div>
        )}
        {choosing && !confirm && (
          <div className="mt-2 flex flex-wrap gap-1.5">
            {view.providers
              .filter((p) => p.id !== inUse?.id)
              .map((p) => {
                const none = keyStatus(p, sideId).tone === "none";
                return (
                  <SettingsBtn key={p.id} disabled={none} title={none ? "Sem chave: digite em Editar" : p.main} onClick={() => setConfirm(p.id)}>
                    {p.name}
                  </SettingsBtn>
                );
              })}
            {view.providers.every((p) => p.id === inUse?.id) && <SettingsHint>Adicione outro provedor abaixo.</SettingsHint>}
          </div>
        )}
        {choosing && confirm && view.providers.filter((p) => p.id === confirm).map((p) => <div key={p.id}>{confirmBox(p)}</div>)}
      </SettingsPanel>
      <SettingsHint>O Claude de sempre (~/.claude) nunca é alterado. {MODEL_TIP}</SettingsHint>
      {(err || view.error) && <SettingsHint className="text-status-err">{err || view.error}</SettingsHint>}

      <SettingsSectionLabel>Provedores</SettingsSectionLabel>
      {view.providers.length > 0 && (
        <SettingsGroup>
          {view.providers.map((p) => {
            const k = keyStatus(p, sideId);
            const cur = p.id === inUse?.id;
            return (
              <div key={p.id}>
                <SettingsRow
                  label={
                    <span className="flex flex-wrap items-center gap-x-2">
                      {p.name}
                      <span className={cn("text-[11px] font-normal", TONE[k.tone])}>{k.text}</span>
                      {cur && <span className="text-[11px] font-normal text-accent-text">em uso</span>}
                    </span>
                  }
                  hint={
                    <>
                      <span className="break-all">{p.main}</span>
                      {p.balance && <span> · {p.balance}</span>}
                      {p.test && !p.test.ok && k.tone !== "none" && <span className="block text-status-err">{p.test.msg}</span>}
                    </>
                  }
                >
                  <span className="flex flex-wrap justify-end gap-1.5">
                    {!cur && (
                      <SettingsBtn disabled={!!busy || !ready || k.tone === "none"} onClick={() => (setChoosing(true), setFail(null), setConfirm(p.id))}>
                        Usar
                      </SettingsBtn>
                    )}
                    <SettingsBtn disabled={!!busy || !ready || k.tone === "none"} title="Uma pergunta curta a cada modelo" onClick={() => void test(p)}>
                      {busy === `test:${p.id}` ? <Loader2 size={12} className="animate-spin motion-reduce:animate-none" /> : "Testar"}
                    </SettingsBtn>
                    <SettingsBtn disabled={!!busy} onClick={() => (setRemoving(""), setForm(form?.id === p.id ? null : formFromProvider(p)))}>
                      Editar
                    </SettingsBtn>
                  </span>
                </SettingsRow>
                {form?.id === p.id && (
                  <div className="px-3.5 pb-3">
                    <ProviderForm
                      key={p.id}
                      start={form}
                      item={view.catalog.find((c) => c.id === p.catalog)}
                      hasKey={p.has_key || p.helper_sides.length > 0}
                      busy={!!busy}
                      onCancel={() => setForm(null)}
                      onSave={async (provider, key) => {
                        await call("save", { provider, key }, "save");
                        setForm(null);
                      }}
                    />
                    {!cur && (
                      <div className="mt-2 flex gap-1.5">
                        {removing === p.id ? (
                          <>
                            <SettingsBtn tone="danger" disabled={!!busy} onClick={() => void call("remove", { id: p.id }, "remove").then(() => setForm(null), report)}>
                              Remover mesmo, com a chave
                            </SettingsBtn>
                            <SettingsBtn onClick={() => setRemoving("")}>Não</SettingsBtn>
                          </>
                        ) : (
                          <SettingsBtn onClick={() => setRemoving(p.id)}>Remover provedor</SettingsBtn>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </SettingsGroup>
      )}
      {form && !form.id ? (
        <SettingsPanel>
          <div className="mb-2 flex flex-wrap gap-1.5" role="group" aria-label="Provedor">
            {[...view.catalog, undefined].map((c) => (
              <button
                key={c?.id ?? "outro"}
                type="button"
                aria-pressed={form.catalog === (c?.id ?? "")}
                className={cn("bt-settings-btn", form.catalog === (c?.id ?? "") && "bt-settings-btn--accent")}
                onClick={() => setForm(formFromCatalog(c))}
              >
                {c?.name ?? "Outro endereço"}
              </button>
            ))}
          </div>
          <ProviderForm
            key={form.catalog || "outro"}
            start={form}
            item={view.catalog.find((c) => c.id === form.catalog)}
            hasKey={false}
            busy={!!busy}
            onCancel={() => setForm(null)}
            onSave={async (provider, key) => {
              const v = await call("save", { provider, key }, "save");
              setForm(null);
              const p = v?.providers.find((x) => x.id === v.id);
              if (p?.has_key && ready) void test(p);
            }}
          />
        </SettingsPanel>
      ) : (
        <SettingsBtn disabled={!!busy} onClick={() => setForm(formFromCatalog(view.catalog[0]))}>
          <Plus size={12} /> Adicionar provedor
        </SettingsBtn>
      )}

      <SettingsSectionLabel>Comando claude-studio</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Abrir o Claude com este provedor"
          hint={
            side?.command === "other"
              ? "Já existe um claude-studio em ~/.local/bin que não é do Studio. Ele não será alterado."
              : side?.command === "ours"
                ? `Digite claude-studio em ${side.label}. Usa a pasta ${side.profile}.`
                : `Cria o comando em ~/.local/bin (${side?.label ?? ""}). Usa a pasta ${side?.profile ?? ""}, com as sessões que já estão nela.`
          }
        >
          {side?.command === "ours" ? (
            <SettingsBtn
              tone="accent"
              disabled={!!busy || !ready}
              onClick={() => {
                setErr("");
                conn.api("/api/claude-studio/open", { side: sideId }).then(() => onMessage("Terminal aberto com o claude-studio: está na barra lateral"), report);
              }}
            >
              Abrir terminal
            </SettingsBtn>
          ) : (
            <SettingsBtn
              disabled={!!busy || !ready || side?.command === "other"}
              onClick={() => void call("install", { side: sideId }, "install").then(() => onMessage("Comando claude-studio instalado"), report)}
            >
              Instalar comando
            </SettingsBtn>
          )}
        </SettingsRow>
      </SettingsGroup>
    </div>
  );
}

function ProviderForm({
  start,
  item,
  hasKey,
  busy,
  onSave,
  onCancel,
}: {
  start: CstForm;
  item?: CstCatalogItem;
  hasKey: boolean;
  busy: boolean;
  onSave: (f: CstForm, key: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [f, setF] = useState(start);
  const [key, setKey] = useState("");
  const [more, setMore] = useState(false);
  const [err, setErr] = useState("");
  const set = (p: Partial<CstForm>) => setF((cur) => ({ ...cur, ...p }));
  const custom = !item;
  const list = `cst-models-${start.id || start.catalog || "outro"}`;
  const model = (k: "main" | "opus" | "sonnet" | "haiku" | "fable" | "small", label: string, hint: string) => (
    <label className="block text-[11.5px] text-text-2">
      {label}
      <input className={field} list={list} spellCheck={false} value={f[k] ?? ""} placeholder={hint} onChange={(e) => set({ [k]: e.target.value.trim() })} />
    </label>
  );
  const url = (
    <label className="block text-[11.5px] text-text-2">
      Endereço da API (formato do Claude)
      <input className={field} spellCheck={false} value={f.base_url} placeholder="https://…" onChange={(e) => set({ base_url: e.target.value })} />
    </label>
  );
  const save = () => {
    setErr("");
    onSave(f, key.trim()).catch((e: Error) => setErr(e.message));
  };
  return (
    <div className="space-y-2">
      {item?.privacy && <p className="rounded-md border border-status-warn/40 px-2 py-1.5 text-[11.5px] text-status-warn">{item.privacy}</p>}
      {item?.note && <p className="text-[11.5px] text-text-3">{item.note}</p>}
      <datalist id={list}>
        {(item?.suggestions ?? []).map((m) => (
          <option key={m} value={m} />
        ))}
      </datalist>
      {custom && (
        <>
          <label className="block text-[11.5px] text-text-2">
            Nome
            <input className={field} value={f.name} onChange={(e) => set({ name: e.target.value })} />
          </label>
          {url}
        </>
      )}
      <label className="block text-[11.5px] text-text-2">
        Chave
        <input
          className={field}
          type="password"
          autoComplete="off"
          value={key}
          placeholder={hasKey ? "Guardada. Digite só para trocar" : (item?.key_hint ?? "Cole a chave")}
          onChange={(e) => setKey(e.target.value)}
        />
      </label>
      {model("main", "Modelo", "nome do modelo no provedor")}
      <button type="button" className="flex items-center gap-1 text-[12px] text-text-2 hover:text-text-1" aria-expanded={more} onClick={() => setMore(!more)}>
        {more ? <ChevronDown size={12} /> : <ChevronRight size={12} />} Avançado
      </button>
      {more && (
        <div className="grid gap-2 md:grid-cols-2">
          {!custom && (
            <>
              <label className="block text-[11.5px] text-text-2">
                Nome
                <input className={field} value={f.name} onChange={(e) => set({ name: e.target.value })} />
              </label>
              {url}
            </>
          )}
          {model("opus", "Opus", "igual ao modelo principal")}
          {model("sonnet", "Sonnet", "igual ao modelo principal")}
          {model("haiku", "Haiku", "igual ao modelo principal")}
          {model("fable", "Fable", "igual ao Opus")}
          {model("small", "Tarefas pequenas", "igual ao Haiku")}
          <label className="block text-[11.5px] text-text-2">
            Contexto (tokens)
            <input className={field} inputMode="numeric" value={f.context || ""} placeholder="o Claude decide" onChange={(e) => set({ context: parseTokens(e.target.value) })} />
          </label>
          <label className="block text-[11.5px] text-text-2">
            Resposta máxima (tokens)
            <input className={field} inputMode="numeric" value={f.output || ""} placeholder="o Claude decide" onChange={(e) => set({ output: parseTokens(e.target.value) })} />
          </label>
        </div>
      )}
      {err && (
        <p className="text-[11.5px] text-status-err" role="alert">
          {err}
        </p>
      )}
      <div className="flex gap-1.5">
        <SettingsBtn tone="accent" disabled={busy || !f.main || !f.base_url || !f.name} onClick={save}>
          Salvar
        </SettingsBtn>
        <SettingsBtn onClick={onCancel}>Cancelar</SettingsBtn>
      </div>
      <p className="text-[11px] text-text-3">A chave fica no cofre do Studio neste PC e não volta para esta tela.</p>
    </div>
  );
}

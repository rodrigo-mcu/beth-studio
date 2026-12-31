import { useCallback, useEffect, useState } from "react";
import { ChevronDown, ChevronRight, ExternalLink, Loader2, Plus } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import {
  affectedText,
  API_OPTIONS,
  balanceText,
  COMPACT_LABEL,
  COMPACT_TIP,
  compactHint,
  defaultSide,
  formFromCatalog,
  formFromProvider,
  isOpenAI,
  keyStatus,
  MODEL_TIP,
  openText,
  parseTokens,
  peakText,
  permissionModes,
  providerHost,
  providerOrder,
  providerSite,
  requestsText,
  sentence,
  setApi,
  type CstApi,
  type CstCatalogItem,
  type CstForm,
  type CstProvider,
  type CstUsageView,
  type CstView,
  type KeyTone,
} from "@/lib/claudeStudio";
import { cstRefresh } from "@/lib/claudeStudioHook";
import { formatTokens } from "@/lib/chatContext";
import { openExternal } from "@/lib/links";
import { ageText } from "@/lib/usageLimits";
import { AccountIcon } from "./AiAccounts";
import { ClaudeStudioRouter } from "./ClaudeStudioRouter";
import { SpendHost, SpendName } from "./ProviderSpend";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsRow, SettingsSectionLabel, SettingsSwitch } from "./settings/SettingsUI";

// Configurações > Claude Studio (claude_studio_api.go): um cartão por provedor, no
// mesmo desenho dos cartões de Provedores de IA; o que está em uso vem primeiro.

const field = "h-7 w-full min-w-0 bt-field bg-bg-term px-2 text-[12px] text-text-1 outline-none";
const BADGE = "rounded px-1.5 py-[1px] text-[10.5px]";
const TONE: Record<KeyTone, string> = {
  ok: "bg-status-ok/15 font-semibold text-status-ok",
  bad: "bg-status-err/15 font-semibold text-status-err",
  none: "bg-status-warn/15 font-semibold text-status-warn",
  idle: "bg-bg-hover text-text-2",
};

function withBalance(p: CstProvider, v: CstView): CstProvider {
  const n = v.providers.find((x) => x.id === p.id);
  return n ? { ...p, balance: n.balance, balance_note: n.balance_note } : p;
}

type ApiError = Error & { data?: { code?: string } };

export function ClaudeStudioSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [view, setView] = useState<CstView | null>(null);
  const [err, setErr] = useState("");
  const [picked, setPicked] = useState("");
  const [busy, setBusy] = useState("");
  const [confirm, setConfirm] = useState<string | null>(null);
  const [fail, setFail] = useState<{ id: string; msg: string; code?: string } | null>(null);
  const [form, setForm] = useState<CstForm | null>(null);
  // o cadastro abre com o cursor na chave (veio de "Trocar a chave")
  const [keyFirst, setKeyFirst] = useState(false);
  // muda a cada chave salva: o Router lê a lista de novo com ela
  const [keySaved, setKeySaved] = useState(0);
  const [removing, setRemoving] = useState("");
  const [usage, setUsage] = useState<CstUsageView | "lendo" | "erro">("lendo");
  // com o Beth Studio Router ligado, quem escolhe o provedor é ele
  const [routed, setRouted] = useState(false);
  // o provedor cuja lista de modelos a aba Modelos deve mostrar
  const [goal, setGoal] = useState<{ provider: string; n: number } | null>(null);
  const showModels = (provider: string) => setGoal((cur) => ({ provider, n: (cur?.n ?? 0) + 1 }));

  useEffect(() => {
    let alive = true;
    conn
      .api<CstView>("/api/claude-studio")
      .then((v) => {
        if (!alive) return;
        setView(v);
        // o saldo vem depois, para não segurar a página
        if (v.providers.some((p) => p.has_key || p.helper_sides.length > 0))
          conn
            .api<CstView>("/api/claude-studio/balance", {})
            .then((b) => alive && setView((cur) => (cur ? { ...cur, providers: cur.providers.map((p) => withBalance(p, b)) } : b)))
            .catch(() => undefined);
      })
      .catch((e: Error) => alive && setErr(e.message));
    return () => {
      alive = false;
    };
  }, [conn]);

  // o ritmo muda a cada minuto: conta de novo enquanto a página está aberta e visível
  useEffect(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (!document.hidden) {
        try {
          const u = await conn.api<CstUsageView>("/api/claude-studio/usage");
          if (alive) setUsage(u);
        } catch {
          if (alive) setUsage((cur) => (typeof cur === "string" ? "erro" : cur));
        }
      }
      if (alive) timer = setTimeout(() => void read(), 20_000);
    };
    void read();
    return () => {
      alive = false;
      clearTimeout(timer);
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
  const siteButton = (p: { catalog?: string; base_url: string }, label: string) => {
    const url = providerSite(p, view.catalog);
    return (
      url && (
        <SettingsBtn title={`${url} (abre no navegador)`} onClick={() => void openExternal(conn, url).catch(report)}>
          <span className="flex items-center gap-1">
            <ExternalLink size={12} aria-hidden /> {label}
          </span>
        </SettingsBtn>
      )
    );
  };
  const confirmBox = (p: CstProvider) => (
    <div className="mt-2 space-y-2 border-t border-border pt-2 text-[12px] text-text-2">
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

  const card = (p: CstProvider) => {
    const k = keyStatus(p, sideId);
    const cur = p.id === inUse?.id;
    const openai = isOpenAI(p);
    const editing = form?.id === p.id;
    const model = (cur && side?.model) || p.main;
    const context = (cur && side?.context) || p.context;
    const used = typeof usage === "string" ? undefined : usage.providers[p.id];
    return (
      <div
        key={p.id}
        data-testid="cst-card"
        className={cn("rounded-md border bg-bg-panel p-2.5", cur ? "border-accent/60" : "border-border", editing && "md:col-span-2")}
      >
        <div className="flex items-start gap-2">
          <ProviderIcon p={p} />
          <div className="min-w-0 flex-1">
            <div className="truncate text-[13px] font-semibold text-text-1" title={p.name}>
              <SpendName id={p.id} icon>
                {p.name}
              </SpendName>
            </div>
            <div className="truncate text-[11px] text-text-3" title={p.base_url}>
              {providerHost(p.base_url)}
            </div>
          </div>
          <div className="flex shrink-0 flex-col items-end gap-1">
            {cur && <span className={cn(BADGE, "bg-accent/15 font-semibold text-accent")}>em uso</span>}
            {openai && <span className={cn(BADGE, TONE.idle)}>API OpenAI</span>}
            <span className={cn(BADGE, TONE[k.tone])}>{k.text}</span>
          </div>
        </div>
        <dl className="mt-2 grid grid-cols-[76px_1fr] gap-x-2 gap-y-1 text-[11.5px]">
          {model && (
            <>
              <dt className="text-text-2">Modelo</dt>
              <dd className="break-all text-text-1">{model}</dd>
            </>
          )}
          {!!context && (
            <>
              <dt className="text-text-2">Contexto</dt>
              <dd className="text-text-1">{formatTokens(context)}</dd>
            </>
          )}
          {(p.balance || p.balance_note) && (
            <>
              <dt className="text-text-2">Saldo</dt>
              <dd className={p.balance ? "text-text-1" : "text-text-3"}>{p.balance ? balanceText(p.balance) : p.balance_note}</dd>
            </>
          )}
          {used && typeof usage !== "string" && (
            <>
              <dt className="text-text-2">Requisições</dt>
              <dd className="text-text-1">
                {requestsText(used)} <span className="text-text-3">em {usage.days} dias</span>
              </dd>
            </>
          )}
          {cur && (
            <>
              <dt className="text-text-2">Terminais</dt>
              <dd className="text-text-1">{openText(side?.terminals.length ?? 0)}</dd>
            </>
          )}
        </dl>
        {p.test && !p.test.ok && k.tone !== "none" && <p className="mt-2 break-words text-[11.5px] text-status-err">{p.test.msg}</p>}
        {p.test && k.tone !== "none" && k.tone !== "idle" && <div className="mt-2 text-[10.5px] text-text-3">Testado {ageText(p.test.at, Math.floor(Date.now() / 1000))}</div>}
        {openai && !routed && <p className="mt-2 text-[11.5px] text-text-3">Só pelo Beth Studio Router: o claude-studio sozinho não fala a API da OpenAI.</p>}
        {cur && !openai && side?.stale && confirm !== p.id && (
          <div className="mt-2 flex items-center gap-2 text-[11.5px] text-status-warn">
            <span className="flex-1">A configuração deste provedor mudou depois da troca; o Claude ainda usa a anterior.</span>
            <SettingsBtn disabled={!!busy || !ready} onClick={() => (setFail(null), setConfirm(p.id))}>
              Aplicar
            </SettingsBtn>
          </div>
        )}
        {confirm === p.id ? (
          confirmBox(p)
        ) : (
          !editing && (
            <div className="mt-2 flex flex-wrap gap-1.5">
              {!cur && !routed && !openai && (
                <SettingsBtn
                  tone="accent"
                  disabled={!!busy || !ready || k.tone === "none"}
                  title={k.tone === "none" ? "Sem chave: digite em Editar" : undefined}
                  onClick={() => (setFail(null), setForm(null), setConfirm(p.id))}
                >
                  Usar
                </SettingsBtn>
              )}
              <SettingsBtn disabled={!!busy || !ready || k.tone === "none"} title="Uma pergunta curta a cada modelo" onClick={() => void test(p)}>
                {busy === `test:${p.id}` ? <Loader2 size={12} className="animate-spin motion-reduce:animate-none" /> : "Testar"}
              </SettingsBtn>
              <SettingsBtn disabled={!!busy} onClick={() => (setRemoving(""), setConfirm(null), setKeyFirst(false), setForm(formFromProvider(p)))}>
                Editar
              </SettingsBtn>
              {routed && (
                <SettingsBtn title="Marcar quais modelos deste provedor aparecem no /model" onClick={() => showModels(p.id)}>
                  Escolher modelos
                </SettingsBtn>
              )}
              {siteButton(p, "Abrir site")}
            </div>
          )
        )}
        {editing && form && (
          <div className="mt-3 border-t border-border pt-2.5">
            <ProviderForm
              key={p.id}
              start={form}
              item={view.catalog.find((c) => c.id === p.catalog)}
              hasKey={p.has_key || p.helper_sides.length > 0}
              keyFirst={keyFirst}
              busy={!!busy}
              routed={routed}
              onCancel={() => setForm(null)}
              onSave={async (provider, key) => {
                const v = await call("save", { provider, key }, "save");
                setForm(null);
                if (key) setKeySaved((n) => n + 1);
                if (routed && key && !p.has_key) showModels(p.id);
                const now = v?.providers.find((x) => x.id === p.id);
                if (key && now?.main && ready) void test(now); // a chave nova vale?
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
  };

  const sideSeg = view.sides.length > 1 && (
              <div className="bt-term-grid-seg" role="group" aria-label="Onde o Claude roda">
                {view.sides.map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    aria-pressed={s.id === sideId}
                    className={cn("bt-term-grid-seg__btn", s.id === sideId && "bt-term-grid-seg__btn--on")}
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
            );

  const cards = (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        {!routed && sideSeg}
        {side?.can_undo && !routed && (
          <SettingsBtn
            disabled={!!busy || !ready}
            title="Volta ao provedor de antes da última troca"
            onClick={() => void call("undo", { side: sideId }, "undo").then(() => onMessage("Claude Studio: voltou ao provedor anterior"), report)}
          >
            Voltar ao anterior
          </SettingsBtn>
        )}
      </div>
      {side && !ready && <SettingsHint className="text-status-warn">{side.error || `${side.label} está desligado agora. Ligue para trocar.`}</SettingsHint>}
      {ready && !inUse && !routed && view.providers.some((p) => !isOpenAI(p)) && <SettingsHint>Nenhum provedor em uso em {side?.label}. Clique em Usar num dos cartões.</SettingsHint>}
      {(err || view.error) && <SettingsHint className="text-status-err">{err || view.error}</SettingsHint>}

      <div className="grid grid-cols-1 items-start gap-2 md:grid-cols-2" data-testid="cst-cards">
        {providerOrder(view.providers, inUse?.id).map(card)}
        {form && !form.id ? (
          <div className="rounded-md border border-border bg-bg-panel p-2.5 md:col-span-2">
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
            {view.catalog
              .filter((c) => c.id === form.catalog)
              .map((c) => (
                <div key={c.id} className="mb-2">
                  {siteButton({ catalog: c.id, base_url: c.base_url }, "Abrir site para criar conta ou pegar a chave")}
                </div>
              ))}
            <ProviderForm
              key={form.catalog || "outro"}
              start={form}
              item={view.catalog.find((c) => c.id === form.catalog)}
              hasKey={false}
              busy={!!busy}
              routed={routed}
              onCancel={() => setForm(null)}
              onSave={async (provider, key) => {
                const v = await call("save", { provider, key }, "save");
                setForm(null);
                const p = v?.providers.find((x) => x.id === v.id);
                if (p && routed) showModels(p.id);
                if (p?.has_key && p.main && ready) void test(p);
              }}
            />
          </div>
        ) : (
          <button
            type="button"
            disabled={!!busy}
            className="flex min-h-[92px] flex-col items-center justify-center gap-0.5 rounded-md border border-dashed border-border-strong p-2.5 text-text-2 hover:bg-bg-hover hover:text-text-1 focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent disabled:opacity-60"
            onClick={() => (setConfirm(null), setForm(formFromCatalog(view.catalog[0])))}
          >
            <span className="flex items-center gap-1.5 text-[13px] font-semibold">
              <Plus size={14} /> Adicionar provedor
            </span>
            <span className="text-[11px] text-text-3">Da lista pronta ou outro endereço</span>
          </button>
        )}
      </div>
    </>
  );
  const sessions = (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <SettingsSectionLabel>Comando claude-studio</SettingsSectionLabel>
        {sideSeg}
      </div>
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
        {ready && side?.options && (
          <>
            <SettingsRow label="Permissões" hint="Vale para as sessões abertas daqui em diante. No bypass o Claude age sem perguntar; os bloqueios do perfil continuam valendo.">
              <select
                className={cn(field, "w-auto")}
                aria-label="Permissões"
                disabled={!!busy}
                value={side.options.mode}
                onChange={(e) => void call("options", { side: sideId, mode: e.target.value }, "options").catch(report)}
              >
                {permissionModes(side.options.mode).map(([id, name]) => (
                  <option key={id} value={id}>
                    {name}
                  </option>
                ))}
              </select>
            </SettingsRow>
            <SettingsRow label="Claude sem mouse" hint="O Claude não captura o mouse: selecionar, copiar e rolar ficam com o terminal. Vale para as sessões abertas daqui em diante.">
              <SettingsSwitch
                label="Claude sem mouse"
                on={side.options.no_mouse}
                disabled={!!busy}
                onChange={(v) => void call("options", { side: sideId, no_mouse: v }, "options").catch(report)}
              />
            </SettingsRow>
          </>
        )}
      </SettingsGroup>
      <SettingsHint>O Claude de sempre (~/.claude) nunca é alterado. {MODEL_TIP}</SettingsHint>

    </>
  );
  const usagePart = (
    <>
      <SettingsSectionLabel>Uso gravado nas conversas</SettingsSectionLabel>
      {typeof usage !== "string" && <UsageTable usage={usage} providers={view.providers} />}
      {view.providers.length > 0 && (
        <SettingsHint>
          {usage === "lendo"
            ? "Contando as requisições…"
            : usage === "erro"
              ? "Não consegui contar as requisições."
              : `Requisições e tokens são das conversas gravadas neste computador, no Windows e no WSL; erros e testes não entram.${usage.other.total.requests ? ` Sem provedor identificado: ${requestsText(usage.other)}.` : ""}${usage.missing.length ? ` Não deu para ler: ${usage.missing.join(", ")}.` : ""}`}
        </SettingsHint>
      )}
    </>
  );

  return (
    <SpendHost conn={conn} providers={view.providers}>
      <ClaudeStudioRouter
        conn={conn}
        providers={view.providers}
        onMessage={onMessage}
        onChange={(on, reload) => {
          setRouted(on);
          if (reload) conn.api<CstView>("/api/claude-studio").then(setView, report);
        }}
        cards={cards}
        sessions={sessions}
        usage={usagePart}
        goal={goal}
        keySaved={keySaved}
        onEdit={(id) => {
          const p = view.providers.find((x) => x.id === id);
          if (!p) return;
          setRemoving("");
          setConfirm(null);
          setKeyFirst(true);
          setForm(formFromProvider(p));
        }}
      />
    </SpendHost>
  );
}

/** Requisições e tokens de cada provedor, lado a lado. */
function UsageTable({ usage, providers }: { usage: CstUsageView; providers: CstProvider[] }) {
  const n = (v: number) => v.toLocaleString("pt-BR");
  const rows = providers.filter((p) => usage.providers[p.id]?.total.requests);
  if (!rows.length) return null;
  return (
    <div className="bt-settings-panel bt-cst-usage">
      <table>
        <thead>
          <tr>
            <th scope="col">Provedor</th>
            <th scope="col">Hoje</th>
            <th scope="col">{usage.days} dias</th>
            <th scope="col">Última hora</th>
            <th scope="col">Maior hora</th>
            <th scope="col">Maior minuto</th>
            <th scope="col">Entrada</th>
            <th scope="col">Saída</th>
            <th scope="col">Lido do cache</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((p) => {
            const u = usage.providers[p.id];
            return (
              <tr key={p.id}>
                <th scope="row">
                  <SpendName id={p.id} icon>
                    {p.name}
                  </SpendName>
                </th>
                <td>{n(u.today.requests)}</td>
                <td>{n(u.total.requests)}</td>
                <td>{n(u.last_hour)}</td>
                <td title={peakText(u)}>{n(u.peak_hour.requests)}</td>
                <td title={peakText(u)}>{n(u.peak_minute.requests)}</td>
                <td>{formatTokens(u.total.input)}</td>
                <td>{formatTokens(u.total.output)}</td>
                <td>{formatTokens(u.total.cache_read)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/** A marca do OpenCode, que o Studio já tem; os outros levam a inicial do nome. */
function ProviderIcon({ p }: { p: CstProvider }) {
  if (p.catalog?.startsWith("opencode"))
    return (
      <span className="mt-0.5 shrink-0">
        <AccountIcon tool="opencode" size={16} />
      </span>
    );
  return (
    <span aria-hidden className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded bg-text-2 text-[10px] font-bold leading-none text-bg-panel">
      {p.name.trim().charAt(0).toUpperCase() || "?"}
    </span>
  );
}

function ProviderForm({
  start,
  item,
  hasKey,
  keyFirst,
  busy,
  routed,
  onSave,
  onCancel,
}: {
  start: CstForm;
  item?: CstCatalogItem;
  hasKey: boolean;
  keyFirst?: boolean;
  busy: boolean;
  /** com o Router ligado, os modelos se escolhem depois, na lista do provedor */
  routed: boolean;
  onSave: (f: CstForm, key: string) => Promise<void>;
  onCancel: () => void;
}) {
  const [f, setF] = useState(start);
  const [key, setKey] = useState("");
  const [more, setMore] = useState(false);
  const [err, setErr] = useState("");
  const set = (p: Partial<CstForm>) => setF((cur) => ({ ...cur, ...p }));
  const custom = !item;
  const isNew = !start.id;
  // o formato se escolhe só no endereço próprio; quem já tem um definido continua podendo trocar
  const withApi = custom || !!start.api;
  const fixedApi = !!item?.api; // o servidor só tem um formato: nada para escolher
  const openai = isOpenAI(f);
  const list = `cst-models-${start.id || start.catalog || "outro"}`;
  const model = (k: "main" | "opus" | "sonnet" | "haiku" | "fable" | "small", label: string, hint: string) => (
    <label className="block text-[11.5px] text-text-2">
      {label}
      <input className={field} list={list} spellCheck={false} value={f[k] ?? ""} placeholder={hint} onChange={(e) => set({ [k]: e.target.value.trim() })} />
    </label>
  );
  const url = (
    <label className="block text-[11.5px] text-text-2">
      Endereço da API ({(API_OPTIONS.find((o) => o.value === (f.api ?? "")) ?? API_OPTIONS[0]).url})
      <input className={field} spellCheck={false} value={f.base_url} placeholder={openai ? "https://api.openai.com/v1" : "https://…"} onChange={(e) => set({ base_url: e.target.value })} />
      {openai && <span className="block text-[11px] text-text-3">Com ou sem /v1.</span>}
    </label>
  );
  const apiPick = withApi && (
    <>
      {!fixedApi && (
        <label className="block text-[11.5px] text-text-2">
          Formato da API
          <select className={field} value={f.api ?? ""} onChange={(e) => setF((cur) => setApi(cur, e.target.value as CstApi))}>
            {API_OPTIONS.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </select>
        </label>
      )}
      {openai && (
        <p className="rounded-md border border-status-warn/40 px-2 py-1.5 text-[11.5px] text-status-warn">
          Experimental: só funciona com o Beth Studio Router ligado, e a busca na web do Claude não funciona nele.
        </p>
      )}
    </>
  );
  const save = () => {
    setErr("");
    onSave(f, key.trim()).catch((e: Error) => setErr(sentence(e.message)));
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
          {apiPick}
          {url}
        </>
      )}
      {!custom && apiPick}
      <label className="block text-[11.5px] text-text-2">
        Chave
        <input
          className={field}
          type="password"
          autoComplete="off"
          autoFocus={keyFirst}
          value={key}
          placeholder={hasKey ? "Guardada. Digite só para trocar" : (item?.key_hint ?? "Cole a chave")}
          onChange={(e) => setKey(e.target.value)}
        />
      </label>
      {!routed && model("main", "Modelo", "nome do modelo no provedor")}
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
          {routed && model("main", "Modelo principal", "vazio: escolhido pela lista do provedor")}
          {model("opus", "Opus", "igual ao modelo principal")}
          {model("sonnet", "Sonnet", "igual ao modelo principal")}
          {model("haiku", "Haiku", "igual ao modelo principal")}
          {model("fable", "Fable", "igual ao Opus")}
          {model("small", "Tarefas pequenas", "igual ao Haiku")}
          <label className="block text-[11.5px] text-text-2">
            Contexto (tokens)
            <input className={field} inputMode="numeric" value={f.context || ""} placeholder="o Claude decide" onChange={(e) => set({ context: parseTokens(e.target.value) })} />
            {openai && !fixedApi && <span className="block text-[11px] text-text-3">Convém preencher: a OpenAI não informa o tamanho.</span>}
          </label>
          <label className="block text-[11.5px] text-text-2" title={COMPACT_TIP}>
            {COMPACT_LABEL}
            <input className={field} inputMode="numeric" value={f.compact || ""} placeholder={compactHint()} onChange={(e) => set({ compact: parseTokens(e.target.value) })} />
          </label>
          <label className="block text-[11.5px] text-text-2">
            Resposta máxima (tokens)
            <input className={field} inputMode="numeric" value={f.output || ""} placeholder="o Claude decide" onChange={(e) => set({ output: parseTokens(e.target.value) })} />
          </label>
          {openai && !fixedApi && (
            <label className="block text-[11.5px] text-text-2">
              O modelo raciocina
              <select className={field} value={f.reasons ?? ""} onChange={(e) => set({ reasons: e.target.value as CstForm["reasons"] })}>
                <option value="">Automático</option>
                <option value="yes">Sim</option>
                <option value="no">Não</option>
              </select>
            </label>
          )}
        </div>
      )}
      {err && (
        <p className="text-[11.5px] text-status-err" role="alert">
          {err}
        </p>
      )}
      <div className="flex gap-1.5">
        <SettingsBtn tone="accent" disabled={busy || (!routed && !f.main) || !f.base_url || !f.name || (isNew && !key.trim())} title={isNew && !key.trim() ? "Cole a chave do provedor" : undefined} onClick={save}>
          {!isNew ? "Salvar" : busy ? "Conectando…" : "Conectar"}
        </SettingsBtn>
        <SettingsBtn onClick={onCancel}>Cancelar</SettingsBtn>
      </div>
      {isNew && routed && <p className="text-[11px] text-text-3">Depois de conectar, você marca os modelos na lista do provedor.</p>}
      <p className="text-[11px] text-text-3">A chave fica no cofre do Studio neste PC e não volta para esta tela.</p>
    </div>
  );
}

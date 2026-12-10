import { useCallback, useEffect, useState } from "react";
import type { Connection } from "@/lib/connection";
import { isMacOS } from "@/lib/windowFrame";
import { SettingsBtn, SettingsGroup, SettingsHint, SettingsPanel, SettingsRow, SettingsSectionLabel } from "./settings/SettingsUI";

// Configurações > Sessões e processos. Um servidor MCP para todos os agentes.

interface Server {
  name: string;
  command: string;
  args: string[];
  env?: Record<string, string>;
}

interface View {
  servers: Server[];
  distros: string[];
}

const empty = (): Server => ({ name: "", command: "", args: [], env: {} });

function envText(env: Record<string, string> | undefined): string {
  return Object.entries(env ?? {})
    .map(([k, v]) => `${k}=${v}`)
    .join("\n");
}

function parseEnv(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const t = line.trim();
    if (!t) continue;
    const i = t.indexOf("=");
    if (i <= 0) continue;
    out[t.slice(0, i).trim()] = t.slice(i + 1);
  }
  return out;
}

export function McpCatalogSection({ conn, onMessage }: { conn: Connection; onMessage: (m: string) => void }) {
  const [servers, setServers] = useState<Server[]>([]);
  const [draft, setDraft] = useState<Server>(empty());
  const [editing, setEditing] = useState<string | null>(null);
  const [env, setEnv] = useState("");
  const [args, setArgs] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [lines, setLines] = useState<string[] | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [distros, setDistros] = useState<string[]>([]);

  const load = useCallback(() => {
    conn
      .api<View>("/api/mcp-catalog")
      .then((v) => {
        setServers(v.servers ?? []);
        setDistros(v.distros ?? []);
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)));
  }, [conn]);
  useEffect(load, [load]);

  const save = (next: Server[]) => {
    setBusy("save");
    setErr(null);
    conn
      .api<{ servers: Server[] }>("/api/mcp-catalog/save", { servers: next })
      .then((r) => {
        setServers(r.servers ?? []);
        setDraft(empty());
        setEditing(null);
        setEnv("");
        setArgs("");
        onMessage("Cadastro salvo. Ainda não foi aplicado nos agentes.");
      })
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(null));
  };

  const add = () => {
    const item: Server = {
      name: draft.name.trim(),
      command: draft.command.trim(),
      args: args.split("\n").map((s) => s.replace(/\s+$/u, "")).filter((s) => s !== ""),
      env: parseEnv(env),
    };
    save([...servers.filter((s) => s.name !== item.name && s.name !== editing), item]);
  };

  const apply = (action: "add" | "remove") => {
    setBusy(action);
    setErr(null);
    setLines(null);
    conn
      .api<{ lines: string[] }>("/api/mcp-catalog/apply", { action })
      .then((r) => setLines(r.lines ?? []))
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(null));
  };

  const where = isMacOS() ? "neste Mac" : distros.length ? `no Windows e no WSL (${distros.join(", ")})` : "no Windows";

  return (
    <div className="space-y-2 text-[13px] text-text-1">
      <SettingsSectionLabel>Servidores MCP para todos os agentes</SettingsSectionLabel>
      <SettingsHint>
        Um servidor cadastrado aqui é gravado no Claude, Codex, Grok, Cursor, Muse Code e OpenCode, {where}. A ponte não é mexida. Uma entrada com o
        mesmo nome que você fez à mão fica como está. Cada arquivo ganha uma cópia <code className="font-mono">.beth-mcp.bak</code> na primeira vez.
        Vale para sessões abertas depois de aplicar. Desligado até você aplicar: salvar só guarda a lista neste PC.
      </SettingsHint>
      {servers.length > 0 && (
        <SettingsGroup>
          {servers.map((s) => (
            <SettingsRow key={s.name} label={s.name} hint={`${s.command} ${s.args.join(" ")}`.trim()}>
              <SettingsBtn
                disabled={busy !== null}
                onClick={() => {
                  setEditing(s.name);
                  setDraft(s);
                  setArgs(s.args.join("\n"));
                  setEnv(envText(s.env));
                }}
              >
                Editar
              </SettingsBtn>
              <SettingsBtn disabled={busy !== null} onClick={() => save(servers.filter((x) => x.name !== s.name))}>
                Tirar da lista
              </SettingsBtn>
            </SettingsRow>
          ))}
        </SettingsGroup>
      )}
      <SettingsPanel className="space-y-2">
        <div className="flex flex-wrap gap-2">
          <input
            className="w-36 rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px]"
            placeholder="nome"
            spellCheck={false}
            value={draft.name}
            onChange={(e) => setDraft({ ...draft, name: e.target.value })}
          />
          <input
            className="min-w-0 flex-1 rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px]"
            placeholder="comando (npx, uvx, caminho)"
            spellCheck={false}
            value={draft.command}
            onChange={(e) => setDraft({ ...draft, command: e.target.value })}
          />
        </div>
        <textarea
          className="h-16 w-full rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px]"
          placeholder={"argumentos, um por linha"}
          spellCheck={false}
          value={args}
          onChange={(e) => setArgs(e.target.value)}
        />
        <textarea
          className="h-16 w-full rounded border border-border bg-bg-term px-2 py-1 font-mono text-[12px]"
          placeholder={"variáveis, uma por linha: NOME=valor"}
          spellCheck={false}
          value={env}
          onChange={(e) => setEnv(e.target.value)}
        />
        <div className="flex flex-wrap gap-2">
          <SettingsBtn tone="accent" disabled={busy !== null || !draft.name.trim() || !draft.command.trim()} onClick={add}>
            {draft.name && servers.some((s) => s.name === draft.name.trim()) ? "Atualizar na lista" : "Pôr na lista"}
          </SettingsBtn>
          <SettingsBtn disabled={busy !== null || servers.length === 0} onClick={() => apply("add")}>
            Aplicar nos agentes
          </SettingsBtn>
          <SettingsBtn disabled={busy !== null || servers.length === 0} onClick={() => apply("remove")}>
            Tirar dos agentes
          </SettingsBtn>
        </div>
      </SettingsPanel>
      {err && <div className="text-status-err">{err}</div>}
      {lines && (
        <div className="whitespace-pre-wrap break-words rounded bg-bg-term p-2 font-mono text-[11px] text-text-2">{lines.join("\n")}</div>
      )}
    </div>
  );
}

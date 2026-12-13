// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/paneInfo.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Um terminal na lista que o Go manda (evento "list" da ponte, patch 0171).
// Compartilhado com o app nativo (bethstudio-mobile/src/shared, copiado por
// `npm run sync:shared`): só tipos, sem import.

export interface PaneSize {
  rows: number;
  cols: number;
  pixel_width?: number;
  pixel_height?: number;
  dpi?: number;
}

export interface PaneInfo {
  window_id: number;
  tab_id: number;
  pane_id: number;
  workspace: string;
  size: PaneSize;
  title: string;
  cwd: string;
  cursor_x: number;
  cursor_y: number;
  tab_title: string;
  window_title: string;
  is_active: boolean;
  is_zoomed: boolean;
  /** tipo do terminal (panekind.go): wsl | powershell | pwsh | cmd | gitbash | mobaxterm | other | unknown */
  kind?: string;
  kind_label?: string;
  distro?: string;
  /** so' SSH: host remoto (user@host:port ou host solto) */
  ssh_host?: string;
  /** so' SSH salvo: id hex do ssh-hosts.json (abre janela SFTP) */
  ssh_host_id?: string;
  /** titulo de agente (Claude Code etc.) */
  agent?: boolean;
  /** agente que roda no terminal, pelo processo (agent_ident.go): claude | codex | opencode | cursor | grok | gemini | muse */
  agent_name?: string;
  /** aberto pela ponte que comanda agentes (ponte_comanda.go): quem abriu */
  opened_by?: string;
  /** shell de administrador (admin_shell_windows.go), pelo processo */
  admin?: boolean;
  /** grok | cursor | claude | codex | opencode | muse, quando o pane é uma dessas ferramentas */
  tool?: string;
  kind_source?: "gui" | "web" | "heuristic";
  /** roda dentro do WSL (kind wsl, ou agente/outro com cwd Linux) — panekind.go */
  wsl?: boolean;
  /** distro do WSL deste pane (argv, cwd UNC ou a distro padrão do registro) */
  wsl_distro?: string;
}

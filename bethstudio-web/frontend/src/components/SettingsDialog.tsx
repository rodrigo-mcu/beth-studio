import { useEffect, useState, type ReactNode } from "react";
import {
  Archive,
  ArrowDown,
  ArrowLeftRight,
  ArrowUp,
  Cable,
  CircleDollarSign,
  Eraser,
  Database,
  FolderOpen,
  History,
  Info,
  Keyboard,
  KeyRound,
  LayoutGrid,
  MessageSquare,
  Mic,
  Monitor,
  Network,
  PanelLeft,
  ShieldCheck,
  Settings,
  Volume2,
  Smartphone,
  TerminalSquare,
} from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo, SettingsEvent } from "@/lib/types";
import { setDefault, type Catalog } from "@/lib/appearance";
import type { UIColors } from "@/lib/uiTheme";
import type { NotifyPrefs } from "@/lib/notify";
import { cn } from "@/lib/utils";
import { KIND_LABEL, moveItem, visibleKindOrder } from "@/lib/kinds";
import { homeOnStart, setHomeOnStart } from "@/lib/home";
import { saveTabHighlight, useTabHighlight } from "@/lib/tabHighlight";
import { GeneralAppearance } from "./GeneralAppearance";
import { ShortcutsSection } from "./ShortcutsSection";
import { WslInitSettings } from "./WslInitSettings";
import { WslMemorySettings } from "./WslMemorySettings";
import { WslPanelSection } from "./WslPanelSection";
import { PenguinIcon } from "./PenguinIcon";
import { VoiceSettingsDialog } from "./VoiceSettingsDialog";
import { AIUsageSection } from "./AIUsage";
import { DbAssistSettings } from "./DbAssistSettings";
import { PhoneSettingsPage } from "./PhoneSettingsPage";
import { UpdateSection } from "./UpdateSection";
import { PerformanceSection } from "./PerformanceSection";
import { AntivirusSection } from "./AntivirusSection";
import { TempCleanSection } from "./TempCleanSection";
import { BackupsSection } from "./BackupsSection";
import { PonteSection } from "./PonteSection";
import { PonteRedeSection } from "./PonteRedeSection";
import { McpCatalogSection } from "./McpCatalogSection";
import { PapeisSection } from "./PapeisSection";
import { GitTasksSection } from "./GitTasksSection";
import { AgentResumeSection } from "./AgentResumeSection";
import { MsgQueueSection } from "./MsgQueueSection";
import { QuestionsSection } from "./QuestionsSection";
import { AutomationsSection } from "./AutomationsSection";
import { DiffCommentsSection } from "./DiffCommentsSection";
import { ChatSection } from "./ChatSection";
import { ClaudeStudioSection } from "./ClaudeStudioSection";
import { PausaSection } from "./PausaSection";
import { CpuHogsSection } from "./CpuHogsSection";
import { HibernateSection } from "./HibernateSection";
import { isRemote } from "@/lib/remote";
import { isMacOS } from "@/lib/windowFrame";
import {
  SettingsBtn,
  SettingsChoice,
  SettingsGroup,
  SettingsHint,
  SettingsNavGroup,
  SettingsNavItem,
  SettingsPage,
  SettingsPanel,
  SettingsRow,
  SettingsSectionLabel,
  SettingsSwitch,
} from "./settings/SettingsUI";
import { FloatingDialog } from "./settings/FloatingDialog";
import { reloadInterface } from "@/lib/settingsWindow";
import { settingsPage, type SettingsSection, type SettingsTarget } from "@/lib/settingsSection";

export interface SidebarPrefs {
  collapsed: boolean;
  width: number;
  view?: string;
  kinds?: string[];
  kind_order?: string[];
  split_by_kind?: boolean;
  look?: "flush" | "card";
  editor?: "window" | "separate" | "docked";
}

interface Props {
  conn: Connection;
  catalog: Catalog;
  settings: SettingsEvent | null;
  panes: PaneInfo[] | null;
  defaultThemeId: string;
  onPreviewUI: (c: UIColors | null) => void;
  onMessage: (m: string) => void;
  notify: NotifyPrefs;
  onNotify: (p: NotifyPrefs) => void;
  sidebar: SidebarPrefs;
  saveSidebar: (p: Partial<SidebarPrefs>) => void;
  initialSection?: SettingsTarget;
  /** muda a cada pedido de abrir: com a janela solta, outro botão leva à página dele */
  openedAt?: number;
  /** abre "Terminais parados" (idle_panes.go; só no PC) */
  onIdle?: () => void;
  /** abre a janela "Reiniciar com pausa combinada" (só no PC) */
  onPausa?: () => void;
  /** "Abrir em janela separada", na seção que está aberta (só no Studio em janela própria do Windows) */
  onDetach?: (sec: SettingsSection) => void;
  /** a janela separada: sem a caixa em volta (SettingsWindowApp.tsx) */
  standalone?: boolean;
  /** a seção aberta mudou */
  onSection?: (sec: SettingsSection) => void;
  onClose: () => void;
}

type NavItem = { id: SettingsSection; label: string; icon: ReactNode; macHide?: boolean };

const NAV_GROUPS: { label: string; items: NavItem[] }[] = [
  {
    label: "Geral",
    items: [
      { id: "aparencia", label: "Aparência", icon: <Monitor size={14} /> },
      { id: "atalhos", label: "Atalhos", icon: <Keyboard size={14} /> },
      { id: "barra", label: "Barra lateral", icon: <PanelLeft size={14} /> },
    ],
  },
  {
    label: "Terminais",
    items: [
      { id: "terminais", label: "Terminais", icon: <TerminalSquare size={14} /> },
      { id: "wsl", label: "WSL2", icon: <PenguinIcon size={14} />, macHide: true },
      { id: "retomar", label: "Sessões e processos", icon: <History size={14} /> },
      { id: "temp", label: "Arquivos temporários", icon: <Eraser size={14} /> },
      { id: "antivirus", label: "Antivírus", icon: <ShieldCheck size={14} />, macHide: true },
    ],
  },
  {
    label: "IA e voz",
    items: [
      { id: "ouvir", label: "Ouvir respostas", icon: <Volume2 size={14} /> },
      { id: "ditado", label: "Ditado", icon: <Mic size={14} /> },
      { id: "provedores", label: "Provedores de IA", icon: <KeyRound size={14} /> },
      { id: "claude-studio", label: "Claude Studio", icon: <ArrowLeftRight size={14} /> },
      { id: "chat", label: "Chat do agente", icon: <MessageSquare size={14} /> },
      { id: "ponte", label: "Ponte de agentes", icon: <Cable size={14} /> },
      { id: "ponte-rede", label: "Ponte entre PCs", icon: <Network size={14} /> },
      { id: "uso", label: "Uso e custos", icon: <CircleDollarSign size={14} /> },
    ],
  },
  {
    label: "Conexões",
    items: [
      { id: "celular", label: "Celular", icon: <Smartphone size={14} /> },
      { id: "banco", label: "Banco de dados", icon: <Database size={14} /> },
    ],
  },
  {
    label: "Sobre",
    items: [
      { id: "copias", label: "Cópias das configurações", icon: <Archive size={14} /> },
      { id: "sobre", label: "Sobre", icon: <Info size={14} /> },
    ],
  },
];

const PAGE_TITLE: Record<SettingsSection, { title: string; subtitle?: string }> = {
  aparencia: { title: "Aparência", subtitle: "Tema da interface, material da barra e padrões dos terminais." },
  atalhos: { title: "Atalhos", subtitle: "Teclas do Studio neste computador." },
  terminais: { title: "Terminais", subtitle: "Tamanho, colar imagem, avisos e desempenho." },
  wsl: { title: "WSL2", subtitle: "Estado de cada distro; iniciar, parar, desligar e reiniciar o WSL." },
  celular: { title: "Celular", subtitle: "Acesso remoto pelo telefone e Studio no navegador." },
  ouvir: { title: "Ouvir respostas", subtitle: "O Studio lê em voz alta a resposta do agente, pelo botão do alto-falante." },
  ditado: { title: "Ditado", subtitle: "Você fala e o Studio escreve." },
  provedores: { title: "Provedores de IA", subtitle: "Suas assinaturas e o consumo de cada uma, e as chaves usadas pelo Studio." },
  "claude-studio": { title: "Claude Studio", subtitle: "Troque o provedor de API de um Claude Code separado, com a sessão aberta." },
  chat: { title: "Chat do agente", subtitle: "A conversa do Claude Code em mensagens." },
  ponte: { title: "Ponte de agentes", subtitle: "Os agentes deste computador conversando entre si." },
  "ponte-rede": { title: "Ponte entre PCs", subtitle: "Os agentes deste PC e os de outro PC da rede local." },
  retomar: { title: "Sessões e processos", subtitle: "Retomar o que ficou aberto depois de uma queda." },
  antivirus: { title: "Antivírus", subtitle: "Pastas que o Windows Defender deixa de examinar, para o PC não ficar lento." },
  temp: { title: "Arquivos temporários", subtitle: "Limpeza automática de colagens e ditados." },
  banco: { title: "Banco de dados", subtitle: "Assistente e opções das conexões." },
  uso: { title: "Uso e custos", subtitle: "Histórico e gasto das chamadas de IA." },
  barra: { title: "Barra lateral", subtitle: "Visão, filtros e ordem dos tipos de terminal." },
  copias: { title: "Cópias das configurações", subtitle: "Versões guardadas, para voltar atrás depois de uma perda." },
  sobre: { title: "Sobre", subtitle: "Versão, atualizações e pastas deste Studio." },
};

function settingsNavGroups() {
  const mac = isMacOS();
  return NAV_GROUPS.map((g) => ({
    ...g,
    items: g.items.filter((n) => !(mac && n.macHide)),
  })).filter((g) => g.items.length > 0);
}

/** Tela unica de Configuracoes, com navegacao lateral por secoes. */
export function SettingsDialog(p: Props) {
  const [sec, setSec] = useState<SettingsSection>(settingsPage(p.initialSection));
  useEffect(() => setSec(settingsPage(p.initialSection)), [p.initialSection, p.openedAt]);
  useEffect(() => p.onSection?.(sec), [sec]);
  const page = PAGE_TITLE[sec];
  const common = {
    conn: p.conn,
    catalog: p.catalog,
    settings: p.settings,
    panes: p.panes,
    defaultThemeId: p.defaultThemeId,
    onPreviewUI: p.onPreviewUI,
    onClose: p.onClose,
    onMessage: p.onMessage,
    notify: p.notify,
    onNotify: p.onNotify,
    onProviders: () => setSec("provedores"),
    embedded: true as const,
  };
  const remoteOnly = (msg: string) => (
    <SettingsPage title={page.title} subtitle={page.subtitle}>
      <SettingsGroup>
        <SettingsRow label={msg} />
      </SettingsGroup>
    </SettingsPage>
  );

  const body = (
        <div className="bt-settings__body">
          <nav className="bt-settings-nav" aria-label="Seções">
            {settingsNavGroups().map((g) => (
              <SettingsNavGroup key={g.label} label={g.label}>
                {g.items.map((n) => (
                  <SettingsNavItem key={n.id} active={sec === n.id} icon={n.icon} label={n.label} onClick={() => setSec(n.id)} />
                ))}
              </SettingsNavGroup>
            ))}
          </nav>
          <div className="bt-settings__content">
            {sec === "aparencia" && (
              <GeneralAppearance
                {...common}
                sections={["ui", "terminals"]}
                pageTitle={page.title}
                pageSubtitle={page.subtitle}
                before={<InterfaceStyle sidebar={p.sidebar} save={p.saveSidebar} />}
              />
            )}
            {sec === "atalhos" && (
              <SettingsPage title={page.title} subtitle={page.subtitle}>
                <ShortcutsSection conn={p.conn} saved={p.settings?.shortcuts} onMessage={p.onMessage} />
                <HomeOnStartRow />
              </SettingsPage>
            )}
            {sec === "terminais" && (
              <SettingsPage title={page.title} subtitle={page.subtitle}>
                <TerminalsSection conn={p.conn} settings={p.settings} onMessage={p.onMessage} />
                <PerformanceSection conn={p.conn} onMessage={p.onMessage} />
                {!isRemote() && !isMacOS() && <WslInitSettings conn={p.conn} onMessage={p.onMessage} />}
                {!isRemote() && !isMacOS() && <WslMemorySettings conn={p.conn} onMessage={p.onMessage} />}
                {!isRemote() && isMacOS() && (
                  <div>
                    <SettingsSectionLabel>Apple Container</SettingsSectionLabel>
                    <SettingsGroup>
                      <SettingsRow
                        label="Containers no Mac"
                        hint={
                          <>
                            No Mac o Studio usa{" "}
                            <a className="underline" href="https://github.com/apple/container" target="_blank" rel="noreferrer">
                              Apple Container
                            </a>{" "}
                            no lugar do WSL. Em Novo terminal aparecem os containers em execução ou as imagens. Se o serviço estiver parado:{" "}
                            <code>container system start</code>.
                          </>
                        }
                      />
                    </SettingsGroup>
                  </div>
                )}
                <GeneralAppearance {...common} sections={["notify"]} />
              </SettingsPage>
            )}
            {sec === "wsl" &&
              (isRemote() ? (
                remoteOnly("O WSL se controla só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <WslPanelSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "celular" &&
              (isRemote() ? (
                remoteOnly("O celular e o acesso remoto se configuram só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <PhoneSettingsPage conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {(sec === "ouvir" || sec === "ditado") && (
              <SettingsPage key={sec} title={page.title} subtitle={page.subtitle}>
                <VoiceSettingsDialog conn={p.conn} page={sec} onProviders={() => setSec("provedores")} />
              </SettingsPage>
            )}
            {sec === "provedores" && (
              <SettingsPage title={page.title} subtitle={page.subtitle}>
                <VoiceSettingsDialog conn={p.conn} page="provedores" onProviders={() => undefined} />
              </SettingsPage>
            )}
            {sec === "claude-studio" &&
              (isRemote() ? (
                remoteOnly("O Claude Studio se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <ClaudeStudioSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "chat" &&
              (isRemote() ? (
                remoteOnly("O chat do agente se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <ChatSection conn={p.conn} onMessage={p.onMessage} />
                  <QuestionsSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "ponte" &&
              (isRemote() ? (
                remoteOnly("A ponte de agentes se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <PonteSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "ponte-rede" &&
              (isRemote() ? (
                remoteOnly("A ponte entre PCs se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <PonteRedeSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "retomar" &&
              (isRemote() ? (
                remoteOnly("Retomar sessões se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <AgentResumeSection conn={p.conn} onMessage={p.onMessage} />
                  <McpCatalogSection conn={p.conn} onMessage={p.onMessage} />
                  <PapeisSection conn={p.conn} onMessage={p.onMessage} />
                  <MsgQueueSection conn={p.conn} onMessage={p.onMessage} />
                  <AutomationsSection conn={p.conn} onMessage={p.onMessage} />
                  <GitTasksSection conn={p.conn} onMessage={p.onMessage} />
                  <DiffCommentsSection onMessage={p.onMessage} />
                  <SettingsGroup>
                    <SettingsRow label="Chat do agente" hint="Visão, estilo do chat e perguntas do Claude em painel agora têm uma página própria.">
                      <SettingsBtn onClick={() => setSec("chat")}>Abrir</SettingsBtn>
                    </SettingsRow>
                  </SettingsGroup>
                  {p.onIdle && (
                    <SettingsPanel className="flex items-center gap-3">
                      <SettingsHint className="min-w-0 flex-1">
                        <b>Terminais parados.</b> Cada terminal, há quanto tempo está parado e quantos processos e consoles segura, para hibernar
                        ou fechar o que sobrou.
                      </SettingsHint>
                      <SettingsBtn onClick={p.onIdle}>Ver terminais parados</SettingsBtn>
                    </SettingsPanel>
                  )}
                  <CpuHogsSection conn={p.conn} onMessage={p.onMessage} />
                  <HibernateSection conn={p.conn} onMessage={p.onMessage} />
                  {p.onPausa && <PausaSection onOpen={p.onPausa} />}
                </SettingsPage>
              ))}
            {sec === "antivirus" &&
              (isRemote() ? (
                remoteOnly("O antivírus se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <AntivirusSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "temp" &&
              (isRemote() ? (
                remoteOnly("A limpeza de temporários se configura só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <TempCleanSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "copias" &&
              (isRemote() ? (
                remoteOnly("As cópias das configurações ficam só no Studio do PC.")
              ) : (
                <SettingsPage title={page.title} subtitle={page.subtitle}>
                  <BackupsSection conn={p.conn} onMessage={p.onMessage} />
                </SettingsPage>
              ))}
            {sec === "banco" && (
              <SettingsPage title={page.title} subtitle={page.subtitle}>
                <DbAssistSettings conn={p.conn} onProviders={() => setSec("provedores")} />
              </SettingsPage>
            )}
            {sec === "uso" && (
              <SettingsPage title={page.title} subtitle={page.subtitle}>
                <AIUsageSection conn={p.conn} onMessage={p.onMessage} />
              </SettingsPage>
            )}
            {sec === "barra" && <SidebarSection sidebar={p.sidebar} save={p.saveSidebar} title={page.title} subtitle={page.subtitle} />}
            {sec === "sobre" && <AboutSection conn={p.conn} onMessage={p.onMessage} title={page.title} subtitle={page.subtitle} />}
          </div>
        </div>
  );
  if (p.standalone) return <div className="bt-settings bt-settings-window">{body}</div>;
  return (
    <FloatingDialog
      title="Configurações"
      icon={<Settings size={15} className="text-accent-text" />}
      className="bt-settings"
      onClose={p.onClose}
      onDetach={p.onDetach && (() => p.onDetach?.(sec))}
    >
      {body}
    </FloatingDialog>
  );
}

function TerminalsSection({ conn, settings, onMessage }: { conn: Connection; settings: SettingsEvent | null; onMessage: (m: string) => void }) {
  const mode = settings?.default?.size_mode || "fit";
  const pastePreview = settings?.paste_image_preview === true;
  const set = (m: "fit" | "host") =>
    void setDefault(conn, { size_mode: m })
      .then(() => onMessage("Padrão de tamanho salvo"))
      .catch((e: Error) => onMessage(`Erro: ${e.message}`));
  const setPastePreview = (on: boolean) =>
    void conn
      .api<SettingsEvent>("/api/settings/paste-image-preview", { enabled: on })
      .then((s) => {
        conn.setSettings(s);
        onMessage(on ? "Pré-visualização de imagem ligada" : "Pré-visualização de imagem desligada");
      })
      .catch((e: Error) => onMessage(`Erro: ${e.message}`));
  return (
    <>
      <div>
        <SettingsSectionLabel>Colar imagem</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label="Pré-visualizar antes de colar"
            hint="Ao colar ou soltar uma imagem no terminal, mostra a miniatura — como no Ghostty. Desligado cola na hora."
          >
            <SettingsSwitch on={pastePreview} onChange={setPastePreview} label="Pré-visualizar imagem antes de colar" />
          </SettingsRow>
        </SettingsGroup>
      </div>
      <div>
        <SettingsSectionLabel>Tamanho dos terminais</SettingsSectionLabel>
        <SettingsHint className="mb-2">
          Padrão para terminais sozinhos na aba. Cada um pode mudar no cabeçalho. Em split usam “Manter tamanho do terminal”.
        </SettingsHint>
        <div className="bt-settings-choice-grid">
          <SettingsChoice
            on={mode === "fit"}
            onClick={() => set("fit")}
            title="Ajustar à janela"
            sub="muda colunas×linhas para caber aqui"
          />
          <SettingsChoice
            on={mode === "host"}
            onClick={() => set("host")}
            title="Manter tamanho do terminal"
            sub="mantém as colunas × linhas; a fonte se ajusta"
          />
        </div>
      </div>
      <div>
        <SettingsSectionLabel>Fonte e clique</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label="Fonte"
            hint="Em “Manter tamanho do terminal” a fonte é automática, a não ser que você fixe o tamanho com A−/A+. Família e tamanho padrão ficam em Aparência."
          />
          <SettingsRow
            label="Clique num terminal"
            hint="Se já está numa aba, abre essa aba; senão abre numa aba nova. Fechar uma aba nunca encerra o terminal."
          />
        </SettingsGroup>
      </div>
    </>
  );
}

function SidebarSection({
  sidebar,
  save,
  title,
  subtitle,
}: {
  sidebar: SidebarPrefs;
  save: (p: Partial<SidebarPrefs>) => void;
  title: string;
  subtitle?: string;
}) {
  const view = sidebar.view || "web";
  return (
    <SettingsPage title={title} subtitle={subtitle}>
      <div>
        <SettingsSectionLabel>Visão</SettingsSectionLabel>
        <div className="bt-settings-choice-grid">
          <SettingsChoice on={view === "web"} onClick={() => save({ view: "web" })} title="Minha organização" sub="abas do web e não organizados" />
          <SettingsChoice on={view === "host"} onClick={() => save({ view: "host" })} title="Como no Beth Studio" sub="janela → aba → terminal" />
          <SettingsChoice
            on={view === "kind"}
            onClick={() => save({ view: "kind" })}
            title="Por tipo"
            sub={isMacOS() ? "Container, SSH…" : "WSL, PowerShell, cmd…"}
          />
          <SettingsChoice on={view === "folder"} onClick={() => save({ view: "folder" })} title="Por pasta" sub="agrupa pela pasta atual" />
        </div>
      </div>
      <div>
        <SettingsSectionLabel>Filtro por tipo</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label={sidebar.kinds?.length ? `Filtrando: ${sidebar.kinds.join(", ")}` : "Sem filtro"}
            hint="Os filtros ficam nos botões abaixo da busca, na barra lateral."
          >
            {!!sidebar.kinds?.length && <SettingsBtn onClick={() => save({ kinds: [] })}>Limpar</SettingsBtn>}
          </SettingsRow>
        </SettingsGroup>
      </div>
      <div>
        <SettingsSectionLabel>Tipos de terminal</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow label="Separar por tipo" hint="Em “Não organizados” e “Como no Beth Studio”.">
            <SettingsSwitch
              on={sidebar.split_by_kind !== false}
              onChange={(on) => save({ split_by_kind: on })}
              label="Separar por tipo"
            />
          </SettingsRow>
        </SettingsGroup>
        <SettingsHint className="mb-2 mt-3">Ordem dos grupos (listas, “Por tipo” e filtros):</SettingsHint>
        <SettingsGroup>
          {visibleKindOrder(sidebar.kind_order).map((k, i, all) => (
            <SettingsRow key={k} label={`${i + 1}. ${KIND_LABEL[k]}`}>
              <SettingsBtn disabled={i === 0} title="Subir" onClick={() => save({ kind_order: moveItem(all, i, i - 1) })}>
                <ArrowUp size={13} />
              </SettingsBtn>
              <SettingsBtn
                disabled={i === all.length - 1}
                title="Descer"
                onClick={() => save({ kind_order: moveItem(all, i, i + 1) })}
              >
                <ArrowDown size={13} />
              </SettingsBtn>
            </SettingsRow>
          ))}
        </SettingsGroup>
        {!!sidebar.kind_order?.length && (
          <div className="mt-2">
            <SettingsBtn onClick={() => save({ kind_order: [] })}>Ordem padrão</SettingsBtn>
          </div>
        )}
      </div>
      <div>
        <SettingsSectionLabel>Largura e visibilidade</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow label="Barra lateral">
            <SettingsBtn onClick={() => save({ collapsed: !sidebar.collapsed })}>
              {sidebar.collapsed ? "Mostrar" : "Recolher"}
            </SettingsBtn>
            <SettingsBtn onClick={() => save({ width: 288 })}>Padrão ({sidebar.width}px)</SettingsBtn>
          </SettingsRow>
        </SettingsGroup>
        <SettingsHint>Arraste a borda direita da barra para mudar a largura.</SettingsHint>
      </div>
    </SettingsPage>
  );
}

interface About {
  version: string;
  api_level?: number;
  ui_version?: string;
  ui_override?: boolean;
  ui_note?: string;
  build_time: string;
  exe: string;
  exe_time: string;
  go: string;
  bridge_exe: string;
  bridge_time: string;
  data_dir: string;
  read_only: boolean;
  files: { id: string; label: string; path: string; exists: boolean }[];
}

function AboutSection({
  conn,
  onMessage,
  title,
  subtitle,
}: {
  conn: Connection;
  onMessage: (m: string) => void;
  title: string;
  subtitle?: string;
}) {
  const [a, setA] = useState<About | null>(null);
  useEffect(() => {
    void conn
      .api<About>("/api/about")
      .then(setA)
      .catch((e: Error) => onMessage(`Erro: ${e.message}`));
  }, [conn, onMessage]);
  const fmt = (t: string) => (t ? new Date(t).toLocaleString("pt-BR") : "—");
  if (!a) {
    return (
      <SettingsPage title={title} subtitle={subtitle}>
        <SettingsHint>Carregando…</SettingsHint>
      </SettingsPage>
    );
  }
  return (
    <SettingsPage title={title} subtitle={subtitle}>
      <div>
        <SettingsSectionLabel>Beth Studio</SettingsSectionLabel>
        <SettingsGroup>
          <SettingsRow
            label="Versão"
            hint={`${a.version} · build ${fmt(a.build_time || a.exe_time)} · ${a.go}${a.read_only ? " · somente leitura" : ""}`}
          />
          <SettingsRow
            label="Interface"
            hint={
              <>
                {a.ui_override ? `pacote ${a.ui_version}` : "embutida no executável"}
                {a.api_level != null && ` · API ${a.api_level}`}
                {a.ui_note && ` · pacote ignorado: ${a.ui_note}`}
              </>
            }
          >
            <SettingsBtn title="Recarrega a interface sem reiniciar o Studio" onClick={reloadInterface}>
              Recarregar
            </SettingsBtn>
          </SettingsRow>
          <SettingsRow label="Executável" hint={<span className="break-all font-mono text-[11px]">{a.exe}</span>} />
          <SettingsRow
            label="Ponte"
            hint={
              <span className="break-all font-mono text-[11px]">
                {a.bridge_exe} · {fmt(a.bridge_time)}
              </span>
            }
          />
          <SettingsRow label="Pasta de dados" hint={<span className="break-all font-mono text-[11px]">{a.data_dir}</span>} />
        </SettingsGroup>
      </div>
      <UpdateSection conn={conn} readOnly={a.read_only} />
      <div>
        <SettingsSectionLabel>Arquivos</SettingsSectionLabel>
        <SettingsGroup>
          {a.files.map((f) => (
            <SettingsRow
              key={f.id}
              label={f.label}
              hint={
                <span className={cn("break-all font-mono text-[11px]", f.exists ? "" : "opacity-70")} title={f.path}>
                  {f.path}
                  {!f.exists && " (ainda não existe)"}
                </span>
              }
            >
              <SettingsBtn onClick={() => void conn.api("/api/about", { id: f.id }).catch((e: Error) => onMessage(`Erro: ${e.message}`))}>
                <FolderOpen size={12} /> Abrir
              </SettingsBtn>
            </SettingsRow>
          ))}
        </SettingsGroup>
      </div>
      <p className="flex items-center gap-1.5 text-[11px] text-text-3">
        <LayoutGrid size={11} />{" "}
        {isMacOS()
          ? "Chaves de API ficam guardadas só neste Mac e nunca aparecem aqui."
          : "Chaves de API ficam cifradas pelo Windows (DPAPI) e nunca aparecem aqui."}
      </p>
    </SettingsPage>
  );
}

/**
 * Estilo da interface (guardado em sidebar.look): "Beth Studio" ("flush",
 * o visual original, inclusive desta janela de Configurações) = barra lateral
 * e terminal colados, sem margens; "Mac" = barra e terminal em cartões, com
 * margem e cantos. Sem escolha: Beth Studio, no Windows e no Mac.
 */
function InterfaceStyle({ sidebar, save }: { sidebar: SidebarPrefs; save: (p: Partial<SidebarPrefs>) => void }) {
  const look = sidebar.look || "flush";
  return (
    <div>
      <SettingsSectionLabel>Estilo da interface</SettingsSectionLabel>
      <div className="bt-settings-choice-grid mb-4">
        <SettingsChoice
          on={look === "flush"}
          onClick={() => save({ look: "flush" })}
          title="Beth Studio"
          sub="o visual original: barra lateral e terminal colados, Configurações em lista simples (padrão)"
        />
        <SettingsChoice
          on={look === "card"}
          onClick={() => save({ look: "card" })}
          title="Mac"
          sub="barra lateral e terminal em cartões, vidro e Configurações no jeito do macOS"
        />
      </div>
      <TabHighlightChoice />
      <EditorMode sidebar={sidebar} save={save} />
    </div>
  );
}

/** Quanto a aba selecionada se destaca das outras (lib/tabHighlight): só neste computador. */
function TabHighlightChoice() {
  const v = useTabHighlight();
  return (
    <div>
      <SettingsSectionLabel>Aba selecionada</SettingsSectionLabel>
      <div className="bt-settings-choice-grid mb-4">
        <SettingsChoice
          on={v === "strong"}
          onClick={() => saveTabHighlight("strong")}
          title="Destacada"
          sub="uma linha no topo e um tom leve, na cor do tema (padrão)"
        />
        <SettingsChoice on={v === "soft"} onClick={() => saveTabHighlight("soft")} title="Discreta" sub="só o contorno, como era antes" />
      </div>
    </div>
  );
}

/**
 * Onde o editor de arquivos abre (guardado em sidebar.editor): janela solta
 * dentro do Studio, que se arrasta e maximiza (como na 0.4.1), janela
 * separada do Windows (só no Windows) ou no painel da direita. Sem escolha: janela solta no Windows, painel lateral no Mac.
 */
function EditorMode({ sidebar, save }: { sidebar: SidebarPrefs; save: (p: Partial<SidebarPrefs>) => void }) {
  const mode = sidebar.editor || (isMacOS() ? "docked" : "window");
  return (
    <div>
      <SettingsSectionLabel>Editor de arquivos</SettingsSectionLabel>
      <div className="bt-settings-choice-grid mb-4">
        <SettingsChoice
          on={mode === "window"}
          onClick={() => save({ editor: "window" })}
          title="Janela solta"
          sub="abre por cima, arrasta e maximiza (padrão no Windows)"
        />
        {!isMacOS() && (
          <SettingsChoice
            on={mode === "separate"}
            onClick={() => save({ editor: "separate" })}
            title="Janela separada"
            sub="cada arquivo numa janela própria do Windows, que sai do Beth Studio (outro monitor)"
          />
        )}
        <SettingsChoice
          on={mode === "docked"}
          onClick={() => save({ editor: "docked" })}
          title="Painel lateral"
          sub="abre no painel da direita, ao lado do terminal (padrão no Mac)"
        />
      </div>
    </div>
  );
}

/** Aba Início junto com o Studio: opção deste computador, desligada por padrão. */
function HomeOnStartRow() {
  const [on, setOn] = useState(() => homeOnStart());
  return (
    <div>
      <SettingsSectionLabel>Aba Início</SettingsSectionLabel>
      <SettingsGroup>
        <SettingsRow
          label="Abrir a aba Início ao iniciar o Studio"
          hint="A aba mostra o PC, o WSL, terminais e agentes, avisos e uso de IA. Sem isto ela abre pelo atalho acima, por Nova aba ou pelo menu de uma aba."
        >
          <SettingsSwitch
            on={on}
            label="Abrir a aba Início ao iniciar"
            onChange={(v) => {
              setHomeOnStart(v);
              setOn(v);
            }}
          />
        </SettingsRow>
      </SettingsGroup>
    </div>
  );
}

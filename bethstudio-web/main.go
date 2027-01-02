// bethstudio-web: Go backend + React UI for the terminals that live
// in the running Beth Studio host.
//
// The Go side spawns ONE `bethstudio` cli bridge child (JSON lines over
// stdin/stdout, see upstream-wezterm/patches/0171-cli-bridge.md), serves the
// embedded React build on 127.0.0.1:<random port>, and relays bridge events to
// every browser connection over a WebSocket. The window is WebView2 on
// Windows and WKWebView (WebKit) on macOS.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func main() {
	// Terminais de ferramenta (bethstudio-tool.exe --ssh|--serial <id>) rodando
	// no pane do host. Antes de tudo: sem log, sem porta, sem janela.
	if code, ok := toolHelperMain(os.Args[1:]); ok {
		os.Exit(code)
	}
	// Processo auxiliar do Gerenciador de tarefas (sysmon): le titulos de
	// console e sai. Antes de tudo (sem log, sem porta, sem janela).
	if len(os.Args) == 3 && os.Args[1] == consoleTitlesFlag {
		os.Exit(consoleTitlesHelperMain(os.Args[2]))
	}
	// Antes do bridge: os terminais que ele cria herdam este ambiente (agentenv.go).
	droppedEnv := dropAgentEnv()
	var (
		exeFlag     = flag.String("bethstudio", "", "caminho do bethstudio.exe (padrao: env BETHSTUDIO_EXE, ao lado deste exe ou o build do repo)")
		noWindow    = flag.Bool("no-window", false, "nao abre a janela WebView2; so imprime a URL")
		readOnly    = flag.Bool("read-only", false, "recusa send/paste (so list/watch) — para testes")
		port        = flag.Int("port", 0, "porta fixa em 127.0.0.1 (0 = aleatoria)")
		devtools    = flag.Bool("devtools", false, "habilita DevTools no WebView2")
		devOrig     = flag.String("dev-origin", "", "origem extra aceita (ex. http://127.0.0.1:5181 do vite dev)")
		openIDs     = flag.String("open", "", "panes para abrir na UI, ex. 9 ou 9,10")
		winSize     = flag.String("window-size", "1440x900", "tamanho inicial da janela, LxA")
		diag        = flag.Bool("diag", false, "a UI manda diagnosticos (fonte efetiva etc.) para o log")
		sftpHost    = flag.String("sftp", "", "abre so' a janela SFTP do host salvo (id hex de 16 digitos)")
		dbWindow    = flag.Bool("db", false, "abre só a janela Banco de dados (barra de tarefas própria)")
		tasksWindow = flag.Bool("tasks", false, "abre só o Gerenciador de tarefas (janela própria)")
		settingsUI  = flag.Bool("settings", false, "abre só a janela de Configurações (aberta pelo Studio)")
		supervise   = flag.Bool("supervise", false, "liga a supervisão do host mesmo com --no-window (testes)")
		editorFile  = flag.String("editor", "", "abre só o editor deste arquivo numa janela própria (aberta pelo Studio)")
		editorEdit  = flag.Bool("editor-edit", false, "com --editor: já abre editando")
		termPane    = flag.Int("term", -1, "abre só a janela destacada do terminal <pane> (aberta pelo Studio)")
		afterPID    = flag.Int("after-pid", 0, "espera este processo (o Studio anterior) terminar antes de abrir: Reiniciar Beth Studio")
		serverFlag  = flag.Bool("server", false, "modo servidor: sem janela e sem bandeja, com o supervisor do host; a página abre pelo navegador (padrão no Linux)")
	)
	flag.Parse()
	// Modo servidor (studio_server.go): no Linux é o padrão, porque lá não há janela.
	// --no-window sem --server continua sendo o modo dos testes (sem supervisor).
	serverMode := *serverFlag || (runtime.GOOS == "linux" && !*noWindow)
	if serverMode {
		*noWindow, *supervise = true, true
	}
	// Um AppUserModelID fixo para o Studio e as janelas que ele abre (terminal destacado,
	// editor, SFTP), antes de qualquer janela: os avisos do Windows saem como "Beth Studio"
	// mesmo com o exe renomeado (app_identity_windows.go). Banco de dados e Gerenciador
	// de tarefas trocam pelo ID próprio deles.
	setStudioAppID()

	if id := strings.TrimSpace(*sftpHost); id != "" {
		runSFTPMode(id, *noWindow, *devtools, *port, *winSize, *devOrig)
		return
	}
	if p := strings.TrimSpace(*editorFile); p != "" {
		runEditorMode(p, *editorEdit, *devtools, *port, "", *devOrig)
		return
	}
	if *termPane >= 0 {
		runTermMode(*termPane, *devtools, *winSize)
		return
	}
	if *settingsUI {
		runSettingsMode(*devtools)
		return
	}
	if *dbWindow {
		runDBMode(*noWindow, *devtools, *port, *winSize, *devOrig)
		return
	}
	if *tasksWindow {
		runTasksMode(*noWindow, *devtools, *port, *winSize, *devOrig)
		return
	}

	attachParentConsole()
	logClose := setupLog()
	defer logClose()
	// Nome e ícone fixos nos avisos do Windows, mesmo com o exe renomeado (app_identity_windows.go)
	if !*noWindow {
		go func() {
			if n, err := registerStudioAppID(dataDir()); err != nil {
				log.Printf("identidade do app: %v", err)
			} else if n > 0 {
				log.Printf("identidade do app: %d atalhos com o ID %s", n, studioAppID)
			}
		}()
	}

	// Reiniciar Beth Studio (studio_restart_windows.go): o anterior ainda está saindo.
	if *afterPID > 0 {
		waitStudioGone(*afterPID)
	}
	// Um Studio só (startup_windows.go): o segundo clique traz a janela aberta.
	if !*noWindow && !claimSingleStudio() {
		return
	}
	if serverMode && !claimSingleStudio() {
		log.Printf("bethstudio-web: já há um Beth Studio rodando com estes dados (%s)", dataDir())
		return
	}

	exe := resolveExe(*exeFlag)
	token := randomToken()
	if serverMode {
		token = serverToken(dataDir()) // o mesmo endereço depois de reiniciar o serviço
	}

	ln, err := listenUI(dataDir(), "", *port, !*noWindow || serverMode, true) // ui_origin.go: a mesma porta de antes
	if err != nil {
		fatal("não foi possível abrir a porta local: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	base := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)
	url := fmt.Sprintf("%s/?t=%s", base, token)
	if v := strings.TrimSpace(*openIDs); v != "" {
		url += "&open=" + neturl.QueryEscape(v)
	}
	if *diag {
		url += "&diag=1"
	}

	settings.load(dataDir())
	importWSLDistrosFile(dataDir(), settings) // migra o wsl-distros.json antigo para a tela de Configurações
	secrets.load(dataDir())
	configBackups.start(dataDir()) // histórico de cópias das configurações
	// Scan themes and fonts in the background so the first menu opens fast.
	go func() {
		themes.get(false)
		fonts.get(false)
	}()

	hub := newHub(*readOnly)
	settings.onChg = func(s SettingsSnapshot) { hub.broadcast(s) }
	// Studio remoto (remote_auth.go): sessões, registro de acessos.
	remoteLogDir = appDataDir()
	remote.load()
	remote.onDrop = hub.dropRemote
	phone.onDrop = func(alive func(id string) bool) {
		hub.dropPhone(alive)
		iaDropDevices(alive) // phone_ia.go: o aparelho revogado não continua gastando
	}
	br := newBridge(exe, hub)
	hub.bridge = br
	// Chat nativo (chat_api.go): opcional; sem ninguém pedindo não há leitor nenhum.
	hub.chat = newHubChat(func() map[int]string {
		m := map[int]string{}
		for _, p := range hub.sysmonPanes() {
			m[p.ID] = p.Title
		}
		return m
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// O Studio sobe e vigia o host (supervisor.go). Nos testes com
	// --no-window só com --supervise, para nao mexer no host de ninguem.
	if !*noWindow || *supervise {
		ctl := newHostCtl()
		hub.sup = newSupervisor(ctl, newRestartLimiter(3, 10*time.Minute), time.Now, hub.setHost)
		hub.sup.onRunning = newHostWatch().ensure
		// Retomadas pendentes (agent_resume_queue.go): o Studio reaberto continua de onde
		// parou. Antes do supervisor e da restauração, que entregam a fila nova.
		hub.resumeQ = newHubResumeQueue(hub)
		go hub.sup.Run(ctx)
		// Restauracao dos terminais depois de uma queda (restore*.go) e gate do WSL.
		hub.wslGate = newWSLGate(execRunner)
		hub.restore = newHubRestore(hub)
		// Comando `bethstudio-tool restaurar` pelo canal local do usuário (restore_ctl.go).
		if err := ctlListen(ctx, hub.ctlServeConn); err != nil {
			log.Printf("restaurar: canal local não abriu: %v", err)
			eventsLog.note("studio", "COMANDO_LOCAL canal_nao_abriu motivo=%s", oneLine(err.Error()))
		}
		// Grupos de agentes (agent_groups.go): sem grupo criado, só confere se o arquivo existe.
		hub.groups = newHubGroups(ctx, hub)
		go hub.runResumeQueue(ctx) // depois dos grupos: a fila precisa saber quem espera o clique
		// Reiniciar com pausa combinada (pausa.go): estado persistido e respostas pela ponte.
		hub.pausa = newHubPausa(hub)
		go hub.runPausa(ctx)
		// Fila de mensagens ao agente (msg_queue.go): opcional, desligada por padrão.
		hub.msgq = newHubMsgQueue(hub)
		// Hibernar agentes parados (hibernate.go): opcional, desligado por padrão.
		hub.hib = newHubHibernate(hub)
		go hub.runHibernate(ctx)
		// Ponte: o estado do terminal de quem leu e não respondeu (ponte_destino.go).
		ponte.setDest(hub.ponteDest)
		go hub.runPonteUnanswered(ctx) // opcional, desligado por padrão
		go hub.runPonteLeia(ctx)       // "leia a ponte" sozinho (ponte_leia.go)
		go hub.runLimitAuto(ctx)       // fechar o menu de limite: opcional, desligado por padrão (limit_continue.go)
		// Automações agendadas (automations.go): opcional, desligadas por padrão.
		hub.autos = newHubAutomations(hub)
		// Ponte que abre e comanda agentes (ponte_comanda.go): opcional, desligada por padrão.
		ponteCmd = newHubPonteCmd(hub)
		go hub.runAutomations(ctx)
		// Bandeja do Studio (tray_windows.go): só sobe se a GUI antiga não estiver cuidando dela.
		// Sem janela (--no-window --supervise, só nos testes): sem ícone na bandeja.
		if !*noWindow {
			go runTrayWhenFree(ctx, hub, hub.sup, ctl)
		}
		// Processos deixados pelos agentes (agent_procs.go): um retrato por minuto.
		go hub.runAgentProcs(ctx)
		// Limite de CPU dos terminais (cpu_limit.go): reaplica e desfaz no prazo.
		hub.publishCPULimit()
		go hub.runCPULimit(ctx)
		hub.publishRAMLimit()
		go hub.runRAMLimit(ctx)
	}
	go br.run(ctx)
	if !*noWindow || *supervise {
		go hub.runFreezeWatch(ctx) // freeze_watch.go
	}
	// Tipos dos terminais: pane-commands.json da GUI pode mudar sem a lista
	// mudar (a GUI grava o comando logo depois de criar o pane).
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				hub.refreshKinds(false)
			}
		}
	}()

	web := newServer(token, addr.Port, *devOrig, hub)
	srv := &http.Server{
		Handler:           web,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go web.(*server).runPhoneLink(ctx)
	go web.(*server).runPhoneCloudflare(ctx)
	// Caixa de entrada da ponte (ponte_caixa.go): lida antes do primeiro pedido.
	ponte.ttl = ponteTTLFromEnv()
	ponte.late = ponteLateFromEnv()
	ponte.logf = func(format string, args ...any) { eventsLog.note("studio", format, args...) }
	if err := ponte.openStore(filepath.Join(dataDir(), ponteStoreName), nil); err != nil {
		eventsLog.note("studio", "PONTE caixa: %v", err)
	}
	if err := ponte.openHist(filepath.Join(dataDir(), ponteHistName), func() bool { return !settings.ponte().SemHistorico }); err != nil {
		eventsLog.note("studio", "PONTE historico: %v", err)
	}
	go runPonteStore(ctx, ponte)
	// Ponte entre PCs na rede local (ponte_rede.go): opcional, desligada por
	// padrão; a porta só escuta com a opção ligada.
	ponteRedeSvc = newPonteRede(ponte, filepath.Join(dataDir(), ponteRedeFileName))
	ponteRedeSvc.cfg = ponteRedeCfgFromSettings
	ponteRedeSvc.logf = func(format string, args ...any) { eventsLog.note("studio", format, args...) }
	ponteRedeSvc.notice = noteNotice
	ponteRedeSvc.terms = ponteRedeTerms
	ponteRedeSvc.paneOf = ponteRedePaneOf
	go ponteRedeSvc.run(ctx)
	if !*noWindow || *supervise {
		cstMigrateCompact()         // uma vez por provedor (claude_studio_compact.go)
		go hub.runClaudeRouter(ctx) // Beth Studio Router (claude_router_studio.go): opcional, desligado por padrão
	}
	go web.(*server).runPonteWSL(ctx) // ponte dos agentes do WSL pela placa do WSL
	go runPonteNames(ctx)             // nome atual das sessões (/rename) na ponte
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("http: %v", err)
		}
	}()

	log.Printf("bethstudio-web: bridge exe=%s read_only=%v", exe, *readOnly)
	// install_log.go: qual Studio abriu (versão, build, exe) no host-life.log
	studioStarted := time.Now()
	closeMark := func() {}
	if !*noWindow || *supervise {
		lifeLog(studioStartText())
		log.Print(studioStartText())
		closeMark = startStudioMark(ctx, dataDir()) // studio_mark.go
	}
	if len(droppedEnv) > 0 {
		log.Printf("bethstudio-web: variáveis de sessão de agente fora dos terminais: %s", strings.Join(droppedEnv, ", "))
	}
	log.Printf("bethstudio-web: servindo em %s", base)
	// Ponte de agentes (ponte.go): publica <dados>\ponte.json se estiver ligada.
	ponteSetAddr(dataDir(), base, web.(*server).ponteToken) // o token dos agentes, não o da janela
	// confere o registro da ponte no Claude (só lê; reparo por clique): ponte_registro.go
	go ponteRegStartupCheck(ctx)
	startTempClean()
	go kokoro.sweep() // download da voz interrompido
	startStaleCopiesClean() // stale_copies.go: *.running / *.exe.old da instalação
	defer ponteUnpublish()
	defer iaClose() // phone_ia.go: os programas das conversas com IA
	defer func() { _ = ponte.flush(); _ = ponte.flushHist(true) }()
	if serverMode {
		// O token não vai para o journal: o endereço completo fica num arquivo só do usuário.
		if p, err := writeServerURL(dataDir(), url); err != nil {
			log.Printf("bethstudio-web: não foi possível gravar o endereço da página: %v", err)
		} else {
			log.Printf("bethstudio-web: modo servidor; endereço da página (com o token) em %s", p)
		}
		defer removeServerURL(dataDir())
	} else {
		fmt.Fprintln(os.Stdout, url)
	}

	if *noWindow {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
	} else {
		w, h := 1440, 900
		if _, err := fmt.Sscanf(*winSize, "%dx%d", &w, &h); err != nil || w < 400 || h < 300 {
			w, h = 1440, 900
		}
		if err := openWindow(url, *devtools, w, h); err != nil {
			hint := "Instale o Microsoft Edge WebView2 Runtime ou rode com --no-window e abra a URL no navegador."
			if runtime.GOOS == "darwin" {
				hint = "Rode com --no-window e abra a URL no navegador."
			}
			messageBox(appTitle, "Não foi possível abrir a janela:\n\n"+err.Error()+"\n\n"+hint)
		}
	}

	log.Printf("bethstudio-web: encerrando")
	if !*noWindow || *supervise {
		lifeLog(studioExitText(time.Since(studioStarted)))
	}
	closeMark()
	stopTray()
	hub.settingsWin.close()
	hub.statsWin.close()
	hub.term.CloseAll() // só as janelas destacadas; os terminais seguem no host
	cancel()
	br.stop()
	settings.flush()
	freezeLog.flush(500 * time.Millisecond)
	eventsLog.flush(500 * time.Millisecond)
	shutCtx, c2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer c2()
	_ = srv.Shutdown(shutCtx)
}

func resolveExe(flagVal string) string {
	if v := strings.TrimSpace(flagVal); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("BETHSTUDIO_EXE")); v != "" {
		return v
	}
	// ao lado deste exe (instalacao) ou no build de desenvolvimento do repo
	name := cliExeName()
	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		for _, c := range []string{
			filepath.Join(dir, name),
			filepath.Join(dir, "..", "upstream-wezterm", "target", "release", name),
		} {
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c
			}
		}
	}
	return name // no PATH
}

func cliExeName() string {
	if runtime.GOOS == "windows" {
		return "bethstudio.exe"
	}
	return "bethstudio"
}

func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// setupLog writes to %LOCALAPPDATA%\bethstudio-web\bethstudio-web.log and to
// stderr (when there is one: windowsgui builds have none unless launched from
// a shell that redirects it, or the parent console was attached).
func setupLog() func() {
	dir := appDataDir()
	var writers []io.Writer
	var f *os.File
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			p := filepath.Join(dir, "bethstudio-web.log")
			if st, err := os.Stat(p); err == nil && st.Size() > 4<<20 {
				_ = os.Rename(p, p+".old")
			}
			f, _ = os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if f != nil {
				writers = append(writers, f)
			}
		}
	}
	// stderr last: io.MultiWriter stops at the first failing writer.
	if stdioOK {
		writers = append(writers, os.Stderr)
	}
	if len(writers) == 0 {
		writers = append(writers, io.Discard)
	}
	log.SetOutput(io.MultiWriter(writers...))
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	// Several instances may share this log (installed copy + tests).
	log.SetPrefix(fmt.Sprintf("[%d %s] ", os.Getpid(), studioSession))
	return func() {
		if f != nil {
			_ = f.Close()
		}
	}
}

func appDataDir() string {
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		return filepath.Join(la, "bethstudio-web")
	}
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Logs", "bethstudio-web")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "state", "bethstudio-web")
	}
	return ""
}

func fatal(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
	messageBox(appTitle, msg)
	os.Exit(1)
}

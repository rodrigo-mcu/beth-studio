//go:build windows

package main

// Nome atual da sessão na ponte (defeito de 2026-11-29): depois de um /rename
// a ponte mostrava o nome velho (BACKUP, hoje MCUT-INFRA-CLOUD) ou o da pasta
// (wsl-agents-skills, hoje COORDENADOR), e ponte_enviar(para="COORDENADOR")
// não achava ninguém. O Studio relê o nome no registro do Claude.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNames: nomes de sessão por id de agente, trocados pelo teste.
type fakeNames struct {
	mu sync.Mutex
	m  map[string]ponteNameInfo
}

func (f *fakeNames) set(id, name string, user bool) {
	f.mu.Lock()
	f.m[id] = ponteNameInfo{Name: name, User: user}
	f.mu.Unlock()
}

func stubPonteNames(t *testing.T) *fakeNames {
	t.Helper()
	f := &fakeNames{m: map[string]ponteNameInfo{}}
	old := ponteLookupName
	ponteLookupName = func(r ponteNameReq) ponteNameInfo {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.m[r.ID]
	}
	t.Cleanup(func() { ponteLookupName = old })
	return f
}

func agentByID(h *ponteHub, id string) ponteAgent {
	for _, a := range h.list() {
		if a.ID == id {
			return a
		}
	}
	return ponteAgent{}
}

// /rename muda o nome exibido sem o agente entrar de novo na ponte; o nome
// velho vira apelido e um servidor antigo que volta com ele não o desfaz.
func TestPonteRenameUpdatesNameWithoutRejoin(t *testing.T) {
	f := stubPonteNames(t)
	h := newPonteHub()
	a := h.register("cc-33accf28-2dcc", "wsl-agents-skills", "wsl", "/usr/local/mcu/repo/agents-skills", 2711867)

	f.set(a.ID, "COORDENADOR", true)
	h.refreshNames(true)
	got := agentByID(h, a.ID)
	if got.Name != "COORDENADOR" || !got.hasAliasLocked("wsl-agents-skills") {
		t.Fatalf("depois do /rename: %q apelidos %v", got.Name, got.Aliases)
	}

	f.set(a.ID, "COORD-2", true)
	h.refreshNames(true)
	got = agentByID(h, a.ID)
	if got.Name != "COORD-2" || !got.hasAliasLocked("COORDENADOR") || !got.hasAliasLocked("wsl-agents-skills") {
		t.Fatalf("segundo /rename: %q apelidos %v", got.Name, got.Aliases)
	}

	// servidor antigo entra de novo (Studio reiniciou o laço) com o nome velho
	again := h.register(a.ID, "wsl-agents-skills", "wsl", "/usr/local/mcu/repo/agents-skills", 2711867)
	if again.Name != "COORD-2" {
		t.Fatalf("nome velho voltou: %q", again.Name)
	}
	again = h.register(a.ID, "COORDENADOR", "wsl", "/usr/local/mcu/repo/agents-skills", 2711867)
	if again.Name != "COORD-2" {
		t.Fatalf("apelido voltou como nome: %q", again.Name)
	}
	// servidor novo manda o nome atual: vale
	again = h.register(a.ID, "COORD-3", "wsl", "/usr/local/mcu/repo/agents-skills", 2711867)
	if again.Name != "COORD-3" || !again.hasAliasLocked("COORD-2") {
		t.Fatalf("nome novo do servidor: %q %v", again.Name, again.Aliases)
	}
}

// Nome automático do Claude não troca um nome escolhido; o da pessoa troca.
func TestPonteRenamePriority(t *testing.T) {
	f := stubPonteNames(t)
	h := newPonteHub()
	chosen := h.register("cc-a", "MEU-NOME", "windows", `C:\x`, 1)
	folder := h.register("cc-b", "windows-mobi", "windows", `C:\mcu\repo\mobi`, 2)
	f.set(chosen.ID, "x-a5", false)
	f.set(folder.ID, "mobi-a5", false)
	h.refreshNames(true)
	if n := agentByID(h, chosen.ID).Name; n != "MEU-NOME" {
		t.Fatalf("nome automático trocou o escolhido: %q", n)
	}
	if n := agentByID(h, folder.ID).Name; n != "mobi-a5" {
		t.Fatalf("nome automático não trocou o da pasta: %q", n)
	}
	f.set(chosen.ID, "MOBI-WIN", true)
	f.set(folder.ID, "OUTRO", true)
	h.refreshNames(true)
	if n := agentByID(h, chosen.ID).Name; n != "MOBI-WIN" {
		t.Fatalf("/rename não valeu: %q", n)
	}
	if n := agentByID(h, folder.ID).Name; n != "OUTRO" {
		t.Fatalf("/rename não valeu sobre o automático: %q", n)
	}
	// sem nome no registro: nada muda
	f.set(folder.ID, "", false)
	h.refreshNames(true)
	if n := agentByID(h, folder.ID).Name; n != "OUTRO" {
		t.Fatalf("nome sumiu: %q", n)
	}
}

// ponte_enviar acha pelo nome novo (qualquer caixa), pelo velho, pela pasta
// e pelo id da sessão; com dois donos do mesmo apelido, devolve a lista.
func TestPonteSendFindsRenamedAgent(t *testing.T) {
	f := stubPonteNames(t)
	h := newPonteHub()
	me := h.register("cc-me", "BETH-STUDIO", "windows", `C:\beth`, 1)
	coord := h.register("cc-33accf28-2dcc-490a", "wsl-agents-skills", "wsl", "/usr/local/mcu/repo/agents-skills", 2)
	f.set(coord.ID, "COORDENADOR", true)
	h.refreshNames(true)
	for _, to := range []string{"COORDENADOR", "coordenador", "wsl-agents-skills", "agents-skills", "cc-33accf28-2dcc-490a", "33accf28-2dcc-490a"} {
		m, err := h.send(me.ID, to, "oi")
		if err != nil {
			t.Fatalf("para=%q: %v", to, err)
		}
		if m.To != "COORDENADOR" {
			t.Fatalf("para=%q entregue a %q", to, m.To)
		}
	}

	// dois agentes que já se chamaram BACKUP
	b1 := h.register("cc-b1", "BACKUP", "wsl", "/x/infra", 3)
	b2 := h.register("cc-b2", "BACKUP", "wsl", "/y/infra", 4) // vira "BACKUP 2"
	f.set(b1.ID, "MCUT-INFRA-CLOUD", true)
	f.set(b2.ID, "MCUT-INFRA-NETWORK", true)
	h.refreshNames(true)
	if n := agentByID(h, b2.ID); n.Name != "MCUT-INFRA-NETWORK" {
		t.Fatalf("b2: %q", n.Name)
	}
	if m, err := h.send(me.ID, "mcut-infra-cloud", "x"); err != nil || m.To != "MCUT-INFRA-CLOUD" {
		t.Fatalf("nome novo: %v %v", m, err)
	}
	// "BACKUP" é apelido só de b1 (o de b2 era "BACKUP 2")
	if m, err := h.send(me.ID, "BACKUP", "x"); err != nil || m.To != "MCUT-INFRA-CLOUD" {
		t.Fatalf("nome antigo: %v %v", m, err)
	}
	// os dois com o mesmo apelido: ninguém recebe, volta a lista
	h.mu.Lock()
	h.agents[b2.ID].addAliasLocked("BACKUP")
	h.mu.Unlock()
	_, err := h.send(me.ID, "BACKUP", "x")
	se, ok := err.(*ponteSendErr)
	if !ok || len(se.names) != 2 || !strings.Contains(se.msg, "mais de um agente") {
		t.Fatalf("ambiguidade: %v", err)
	}
}

// Pelo Studio (HTTP): o envio que não acha ninguém relê os nomes e tenta de
// novo, e o registro já devolve o nome atual da sessão.
func TestPonteHTTPSendRereadsNames(t *testing.T) {
	f := stubPonteNames(t)
	startPonteStudio(t)
	me := postPonte(t, "/register", map[string]any{"id": "cc-eu", "name": "BETH", "side": "windows", "cwd": `C:\b`, "pid": 11})
	f.set("cc-outro", "ACESSO-CPP", true)
	o := postPonte(t, "/register", map[string]any{"id": "cc-outro", "name": "wsl-acesso", "side": "wsl", "cwd": "/usr/local/mcu/repo/acesso", "pid": 12})
	if o["name"] != "ACESSO-CPP" {
		t.Fatalf("registro não trouxe o nome da sessão: %v", o["name"])
	}
	// /rename agora: o envio pelo nome novo acha (relê na hora; o intervalo
	// mínimo entre releituras não vale para o teste)
	ponte.namesMu.Lock()
	ponte.namesAt = time.Time{}
	ponte.namesMu.Unlock()
	f.set("cc-outro", "ACESSO-NOVO", true)
	m := postPonte(t, "/send", map[string]any{"id": me["id"], "to": "acesso-novo", "text": "oi"})
	if m["to"] != "ACESSO-NOVO" {
		t.Fatalf("envio pelo nome novo: %v", m)
	}
	m = postPonte(t, "/send", map[string]any{"id": me["id"], "to": "ACESSO-CPP", "text": "oi"})
	if m["to"] != "ACESSO-NOVO" {
		t.Fatalf("envio pelo nome antigo: %v", m)
	}
	l := postPonte(t, "/agents", map[string]any{"id": me["id"]})
	b, _ := json.Marshal(l)
	if !strings.Contains(string(b), `"aliases":["wsl-acesso","ACESSO-CPP"]`) {
		t.Fatalf("lista sem os apelidos: %s", b)
	}
}

// Studio reiniciado: todos os servidores pelo interop entram juntos. Cada um
// acha o pid do Claude pela mesma varredura de /proc, inclusive a sessão
// retomada cujo id do agente (f2ab…) não é mais o da sessão (de3a…, M4013),
// sem confundir com o outro agente da mesma pasta (M3962).
func TestPonteInteropLookupsTogether(t *testing.T) {
	sess := t.TempDir()
	write := func(pid int, sid, name string) {
		b, _ := json.Marshal(map[string]any{"pid": pid, "sessionId": sid, "name": name, "nameSource": "user"})
		if err := os.WriteFile(filepath.Join(sess, itoa(pid)+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(215220, "de3ab502-atual", "M4013")
	write(15542, "813b4f75-x", "M3962")
	var mu sync.Mutex
	scans := 0
	oldScan, oldDirs, oldHomes := ponteScanFn, ponteWSLDirsFn, agentHomes
	ponteScanFn = func(root string) map[string]int {
		mu.Lock()
		scans++
		mu.Unlock()
		time.Sleep(100 * time.Millisecond) // varredura lenta: os outros chegam no meio
		return map[string]int{"f2ab761a-test": 215220, "813b4f75-x": 15542}
	}
	ponteWSLDirsFn = func(string) []string { return []string{sess} }
	agentHomes = func(string, string) []string { return nil }
	t.Cleanup(func() { ponteScanFn, ponteWSLDirsFn, agentHomes = oldScan, oldDirs, oldHomes })
	ponteNames.mu.Lock()
	delete(ponteNames.scanAt, "PonteTeste")
	ponteNames.mu.Unlock()

	cwd := `\\wsl.localhost\PonteTeste\mnt\kingston\mcu\repo\controladoras`
	reqs := []ponteNameReq{
		{ID: "cc-f2ab761a-test", Side: "wsl", Cwd: cwd, PID: 55872},
		{ID: "cc-813b4f75-x", Side: "wsl", Cwd: cwd, PID: 73936},
	}
	got := make([]ponteNameInfo, len(reqs))
	var wg sync.WaitGroup
	for i, r := range reqs {
		wg.Add(1)
		go func(i int, r ponteNameReq) {
			defer wg.Done()
			got[i] = ponteSessionLookup(r)
		}(i, r)
	}
	wg.Wait()
	if got[0].Name != "M4013" || got[1].Name != "M3962" {
		t.Fatalf("nomes: %+v", got)
	}
	if scans != 1 {
		t.Fatalf("varreduras: %d", scans)
	}
}

// O registro do Claude no Windows: o claude.exe é o pai do servidor da ponte.
func TestPonteSessionLookupWindowsRegistry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	sess := filepath.Join(dir, ".claude", "sessions")
	if err := os.MkdirAll(sess, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, source string) {
		b, _ := json.Marshal(map[string]any{"pid": os.Getppid(), "sessionId": "s-atual", "name": name, "nameSource": source,
			"formerNames": []map[string]any{{"name": "MOBI VMS", "sessionId": "s-atual"}}})
		if err := os.WriteFile(filepath.Join(sess, itoa(os.Getppid())+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("MOBI-WIN", "user")
	r := ponteNameReq{ID: "cc-46f95e62-lookup", Side: "windows", Cwd: `C:\mcu\repo\mobi`, PID: os.Getpid()}
	if got := ponteSessionLookup(r); got.Name != "MOBI-WIN" || !got.User {
		t.Fatalf("lookup: %+v", got)
	}
	// /rename de novo: o pid do Claude fica em cache e o nome é relido
	write("MOBI-WIN-2", "user")
	if got := ponteSessionLookup(r); got.Name != "MOBI-WIN-2" {
		t.Fatalf("depois do rename: %+v", got)
	}
}

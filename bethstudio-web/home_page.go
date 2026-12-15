package main

// home_page.go — GET /api/home: o que a aba Início mostra e só o Studio sabe,
// sem consulta nova ao Windows nem ao WSL.
//
//   - processos e consoles do Windows, memória comprometida e os programas que
//     mais usam memória: guardados pela varredura de processos que já roda
//     (agent_procs_windows.go, a cada 15 s), não por uma leitura nova;
//   - os avisos recentes que foram para a bandeja (trayBalloon): o mesmo texto,
//     com a hora, desde que o Studio abriu;
//   - celular: aparelhos pareados, o último uso e os Studios remotos conectados.
//
// CPU e RAM ao vivo vêm de /api/sysmon/lite; o estado do WSL de /api/wsl/panel
// (só ao abrir a aba ou a pedido, porque roda wsl.exe); a restauração de
// /api/start.

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	homeNoticesMax = 30
	homeTopMemN    = 6
	// travamento de 29/11 (cpu_hogs.go): 676 processos e 122 consoles
	homeCrashProcs    = 676
	homeCrashConsoles = 122
	// a contagem não vale mais depois disso (a varredura parou)
	homeScanStale = 2 * time.Minute
)

type homeTopProc struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Bytes uint64 `json:"bytes"`
}

type homeNotice struct {
	At    string `json:"at"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type homePC struct {
	Measured    bool          `json:"measured"`
	At          string        `json:"at,omitempty"`
	Procs       int           `json:"procs"`
	Consoles    int           `json:"consoles"`
	CommitUsed  uint64        `json:"commit_used"`
	CommitLimit uint64        `json:"commit_limit"`
	RAMAvail    uint64        `json:"ram_avail"`
	RAMTotal    uint64        `json:"ram_total"`
	TopMem      []homeTopProc `json:"top_mem"`
}

type homeLimits struct {
	ProcsWarn      int `json:"procs_warn"`
	ConsolesWarn   int `json:"consoles_warn"`
	ProcsUrgent    int `json:"procs_urgent"`
	ConsolesUrgent int `json:"consoles_urgent"`
	CrashProcs     int `json:"crash_procs"`
	CrashConsoles  int `json:"crash_consoles"`
	CommitWarnPct  int `json:"commit_warn_pct"`
}

type homePhone struct {
	Configured bool   `json:"configured"`
	Devices    int    `json:"devices"`
	LastUsed   string `json:"last_used,omitempty"`
	LastName   string `json:"last_name,omitempty"`
	Connected  int    `json:"connected"` // páginas do celular conectadas agora
	Remote     int    `json:"remote"`    // Studios remotos (navegador) conectados agora
}

type homeView struct {
	PC      homePC       `json:"pc"`
	Limits  homeLimits   `json:"limits"`
	Notices []homeNotice `json:"notices"`
	Phone   homePhone    `json:"phone"`
}

var homeState struct {
	mu      sync.Mutex
	pc      homePC
	scanAt  time.Time
	notices []homeNotice
}

// homeNoteScan: chamado pela varredura de processos do Windows com o que ela já leu.
func homeNoteScan(win []apNode, procs map[int]*procInfo, st SysStat, now time.Time) {
	consoles := 0
	for _, n := range win {
		if n.Name == "conhost" || n.Name == "openconsole" {
			consoles++
		}
	}
	pc := homePC{
		Measured:    true,
		At:          now.Format(time.RFC3339),
		Procs:       len(win),
		Consoles:    consoles,
		CommitUsed:  st.CommitUsed,
		CommitLimit: st.CommitLimit,
		RAMAvail:    st.RAMAvail,
		RAMTotal:    st.RAMTotal,
		TopMem:      homeTopMem(procs, homeTopMemN),
	}
	homeState.mu.Lock()
	homeState.pc, homeState.scanAt = pc, now
	homeState.mu.Unlock()
}

// homeTopMem: os programas com mais memória privada, somados por nome (como memTop).
func homeTopMem(procs map[int]*procInfo, n int) []homeTopProc {
	by := map[string]*homeTopProc{}
	for _, p := range procs {
		if p == nil {
			continue
		}
		k := strings.ToLower(p.Name)
		a := by[k]
		if a == nil {
			a = &homeTopProc{Name: p.Name}
			by[k] = a
		}
		a.Bytes += p.Private
		a.Count++
	}
	out := make([]homeTopProc, 0, len(by))
	for _, a := range by {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// noteNotice: guarda um aviso da bandeja para a lista "Avisos recentes".
func noteNotice(title, text string) {
	noteNoticeAt(title, text, time.Now())
}

func noteNoticeAt(title, text string, now time.Time) {
	if strings.TrimSpace(title) == "" && strings.TrimSpace(text) == "" {
		return
	}
	homeState.mu.Lock()
	defer homeState.mu.Unlock()
	homeState.notices = append(homeState.notices, homeNotice{At: now.Format(time.RFC3339), Title: title, Text: text})
	if len(homeState.notices) > homeNoticesMax {
		homeState.notices = append([]homeNotice(nil), homeState.notices[len(homeState.notices)-homeNoticesMax:]...)
	}
}

// homeSnapshot: a parte que não depende do servidor (testada sem hub).
func homeSnapshot(now time.Time) homeView {
	homeState.mu.Lock()
	pc := homeState.pc
	if !homeState.scanAt.IsZero() && now.Sub(homeState.scanAt) > homeScanStale {
		pc = homePC{}
	}
	pc.TopMem = append([]homeTopProc{}, pc.TopMem...)
	notices := make([]homeNotice, 0, len(homeState.notices))
	for i := len(homeState.notices) - 1; i >= 0; i-- { // o mais novo primeiro
		notices = append(notices, homeState.notices[i])
	}
	homeState.mu.Unlock()
	return homeView{
		PC: pc,
		Limits: homeLimits{
			ProcsWarn: procsWarn, ConsolesWarn: consolesWarn,
			ProcsUrgent: procsUrgent, ConsolesUrgent: consolesUrgent,
			CrashProcs: homeCrashProcs, CrashConsoles: homeCrashConsoles,
			CommitWarnPct: memWarnPct,
		},
		Notices: notices,
	}
}

func (s *server) serveHome(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "use GET", http.StatusMethodNotAllowed)
		return
	}
	v := homeSnapshot(time.Now())
	_, v.Phone.Configured = phone.configured()
	devs := phone.deviceViews()
	v.Phone.Devices = len(devs)
	var last time.Time
	for _, d := range devs {
		if d.LastUsed.After(last) {
			last, v.Phone.LastName = d.LastUsed, d.Name
		}
	}
	if !last.IsZero() {
		v.Phone.LastUsed = last.Format(time.RFC3339)
	}
	if s.hub != nil {
		v.Phone.Connected = s.hub.phoneCount()
		v.Phone.Remote = s.hub.remoteCount()
	}
	writeJSON(w, http.StatusOK, v)
}

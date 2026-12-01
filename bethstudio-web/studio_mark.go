package main

// studio_mark.go — o encerramento anterior foi limpo? Uma marca (studio-running.json) é
// gravada ao abrir e retirada ao sair; a data dela é renovada a cada minuto. Ao abrir, a
// marca que sobrou, a hora em que o Windows ligou e o host que está no ar separam três
// casos que pareciam iguais: o PC travou ou reiniciou, só o Studio caiu, só o host caiu.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type studioMark struct {
	PID     int    `json:"pid"`
	Session string `json:"session"`
	Started string `json:"started"`
	Host    string `json:"host_id,omitempty"`
}

func studioMarkPath(dir string) string { return filepath.Join(dir, "studio-running.json") }

// previousStudio descreve o encerramento anterior a partir da marca que sobrou.
func previousStudio(dir string, boot, now time.Time, alive func(pid int) bool) (text string, prev studioMark, left bool) {
	p := studioMarkPath(dir)
	st, err := os.Stat(p)
	if err != nil {
		return "anterior=limpo", studioMark{}, false
	}
	if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &prev) != nil {
		// ilegível (só zeros): a marca existia, então não foi limpo
		prev = studioMark{}
	}
	last := st.ModTime()
	what := fmt.Sprintf("sessao_anterior=%s pid_anterior=%d ultimo_sinal=%s", orDash(prev.Session), prev.PID, last.Format("2006-01-02 15:04:05"))
	switch {
	case !boot.IsZero() && last.Before(boot):
		return "anterior=PC_REINICIOU (travou, reiniciou ou desligou com o Studio aberto) " + what, prev, true
	case prev.PID > 0 && alive(prev.PID):
		return "anterior=AINDA_ABERTO (ou o pid foi reaproveitado) " + what, prev, true
	}
	return "anterior=STUDIO_CAIU (encerrou sem avisar, com o PC ligado) " + what, prev, true
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// hostAfter: o host de agora comparado com o da marca.
func hostAfter(prev studioMark, left bool, host string) string {
	switch {
	case host == "":
		return "host=nenhum_no_ar"
	case !left || prev.Host == "":
		return "host=" + host
	case prev.Host == host:
		return "host=o_mesmo_de_antes"
	}
	return "host=outro (o de antes, " + prev.Host + ", acabou)"
}

func bootText(boot time.Time) string {
	if boot.IsZero() {
		return "boot=?"
	}
	return "boot=" + boot.Format("2006-01-02 15:04:05")
}

// startStudioMark registra como foi o encerramento anterior e deixa a marca desta
// execução, renovada a cada minuto até ctx acabar. stop tira a marca (saída limpa).
func startStudioMark(ctx context.Context, dir string) (stop func()) {
	if dir == "" {
		return func() {}
	}
	host := hostIDIn(dir)
	noteHostID(host)
	text, prev, left := previousStudio(dir, bootTime(), time.Now(), processAlive)
	eventsLog.note("studio", "INICIO %s %s %s", text, hostAfter(prev, left, host), bootText(bootTime()))
	if left {
		lifeLog("o Studio anterior não saiu de forma limpa: " + text + "; " + hostAfter(prev, left, host) + "; " + bootText(bootTime()))
	}
	p := studioMarkPath(dir)
	write := func(host string) {
		m := studioMark{PID: os.Getpid(), Session: studioSession, Started: time.Now().Format(time.RFC3339), Host: host}
		if b, err := json.Marshal(m); err == nil {
			// sem fsync de propósito: uma marca meio gravada também diz "não foi limpo"
			_ = os.WriteFile(p, b, 0o644)
		}
	}
	write(host)
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case now := <-t.C:
				if h := hostIDText(); h != "-" && h != host {
					host = h
					write(host)
				} else {
					_ = os.Chtimes(p, now, now)
				}
			}
		}
	}()
	return func() {
		close(done)
		_ = os.Remove(p)
		eventsLog.note("studio", "FIM limpo")
	}
}

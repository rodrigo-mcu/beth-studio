package main

// freeze_watch.go — o que o próprio Studio nota de parada, no freeze.log:
//
//   - VIGIA ATRASADO: nem uma goroutine com relógio rodou no prazo (o processo ou o PC
//     inteiro parou); SUSPENSO quando o PC dormiu;
//   - LENTO INICIO / LENTO FIM: uma etapa que pode travar (escrita na ponte e na página,
//     pedido HTTP, trava do hub e das configurações) passou do limite. O início sai durante
//     a espera.

import (
	"context"
	"fmt"
	"time"
)

const (
	slowStep = time.Second
	slowHTTP = 2 * time.Second
)

// slowOp cronometra uma etapa; a função devolvida a encerra. O INICIO sai sozinho quando o
// limite passa, mesmo que a etapa nunca termine.
func slowOp(limit time.Duration, format string, args ...any) func() {
	start := time.Now()
	t := time.AfterFunc(limit, func() {
		freezeLog.note("studio", "LENTO INICIO inicio=%s ms=%d %s", start.Format(diagStamp), time.Since(start).Milliseconds(), fmt.Sprintf(format, args...))
	})
	return func() {
		t.Stop()
		if d := time.Since(start); d >= limit {
			freezeLog.note("studio", "LENTO FIM inicio=%s ms=%d %s", start.Format(diagStamp), d.Milliseconds(), fmt.Sprintf(format, args...))
		}
	}
}

// runFreezeWatch: o relógio e as travas.
func (h *hub) runFreezeWatch(ctx context.Context) {
	const tick = 500 * time.Millisecond
	// cada trava na sua goroutine: uma presa não esconde a outra
	go watchLock(ctx, "trava_hub", func() { h.mu.Lock(); defer h.mu.Unlock() })
	go watchLock(ctx, "trava_configuracoes", func() { settings.mu.Lock(); defer settings.mu.Unlock() })
	last, lastAwake := time.Now(), awakeClock()
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now, awake := time.Now(), awakeClock()
		if msg := lateText(last, now, awake-lastAwake, lastAwake > 0, tick); msg != "" {
			freezeLog.note("studio", "%s", msg)
		}
		last, lastAwake = now, awake
	}
}

// lateText: o que dizer de uma volta que durou de last a now, com o PC acordado por `awake`.
func lateText(last, now time.Time, awake time.Duration, known bool, tick time.Duration) string {
	// Round(0) tira o relógio monotônico do Go, que pode não contar a suspensão
	total := now.Round(0).Sub(last.Round(0))
	switch {
	case known && total-awake >= 2*time.Second:
		return fmt.Sprintf("SUSPENSO inicio=%s ms=%d (o PC dormiu ou o relógio foi acertado; não é travamento)", last.Format(diagStamp), total.Milliseconds())
	case total >= tick+slowStep:
		return fmt.Sprintf("VIGIA ATRASADO inicio=%s ms=%d (nem a vigia rodou: o Studio ou o PC inteiro parou)", last.Format(diagStamp), (total - tick).Milliseconds())
	}
	return ""
}

func watchLock(ctx context.Context, name string, touch func()) {
	for ctx.Err() == nil {
		done := slowOp(slowStep, "etapa=%s", name)
		touch()
		done()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

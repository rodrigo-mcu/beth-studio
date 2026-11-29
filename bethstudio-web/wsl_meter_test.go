package main

import (
	"testing"
	"time"
)

func TestWSLLiteFrom(t *testing.T) {
	const gib = uint64(1) << 30
	mem := map[string]linuxMemInfo{
		"Debian": {Total: 20 * gib, Avail: 5 * gib},
		"Ubuntu": {Total: 20 * gib, Avail: 5 * gib},
	}
	get := func(d string) (linuxMemInfo, bool) { m, ok := mem[d]; return m, ok }

	v := wslLiteFrom(nil, get)
	if !v.Measured || v.Running || v.Load != 0 {
		t.Fatalf("parado: %+v", v)
	}
	v = wslLiteFrom([]string{"Ubuntu", "Debian"}, get)
	if !v.Running || v.Total != 20*gib || v.Used != 15*gib || v.Load != 75 {
		t.Fatalf("ligado: %+v", v)
	}
	if len(v.Distros) != 2 || v.Distros[0] != "Debian" {
		t.Fatalf("distros: %v", v.Distros)
	}
	v = wslLiteFrom([]string{"Nova"}, get)
	if !v.Running || v.Measured || v.Total != 0 {
		t.Fatalf("ligada sem leitura: %+v", v)
	}
}

func TestWSLLiteNowStale(t *testing.T) {
	now := time.Now()
	noteWSLMeter(nil, now.Add(-2*wslMeterStale))
	if v := wslLiteNow(now); v.Measured || v.Running {
		t.Fatalf("leitura velha deveria valer como não medida: %+v", v)
	}
	noteWSLMeter(nil, now)
	if v := wslLiteNow(now); !v.Measured || v.Running {
		t.Fatalf("WSL parado: %+v", v)
	}
	noteWSLMeter(nil, time.Time{})
}

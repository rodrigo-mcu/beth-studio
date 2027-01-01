package iachat

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Dinheiro em milionésimos de dólar: soma exata, sem sobra de ponto flutuante.
type micros = int64

func toUSD(m micros) float64 { return float64(m) / 1e6 }

// usage: tokens informados pelo provedor. in é o total da entrada, com o que veio do cache e o que foi
// gravado nele.
type usage struct {
	in, cached, write, out int
}

func (m *Model) rates(in int) Rates {
	if m.LongAbove > 0 && in > m.LongAbove {
		return m.Long
	}
	return m.Short
}

func (m *Model) cost(u usage) micros {
	r := m.rates(u.in)
	plain := max(0, u.in-u.cached-u.write)
	// US$ por milhão de tokens = milionésimos de dólar por token
	return micros(math.Ceil(float64(plain)*r.In + float64(u.cached)*r.Cached + float64(u.write)*r.Write + float64(u.out)*r.Out - 1e-9))
}

// maxIn: teto de tokens da entrada. Um token nunca é menor que um byte; a folga cobre as marcas de cada
// mensagem. Fica bem acima do real (uns 3 a 4 bytes por token em português), de propósito.
func maxIn(hist []turn) int {
	n := 1000 // instruções que o próprio provedor acrescenta
	for _, t := range hist {
		n += len(t.text) + 50
	}
	return n
}

// maxHistory: bytes de conversa que cabem no modelo, com a resposta inteira (uns 3 bytes por token).
func (m *Model) maxHistory() int {
	if m.Context == 0 {
		return MaxHistory
	}
	return min(MaxHistory, (m.Context-MaxOutput)*3)
}

// maxCost: o máximo que este pedido pode custar. É o que se reserva antes de chamar.
func (m *Model) maxCost(hist []turn) micros {
	in := maxIn(hist)
	r := m.rates(in)
	return micros(math.Ceil(float64(in)*max(r.In, r.Write) + float64(MaxOutput)*r.Out))
}

type reserve struct {
	Month string `json:"mes"`
	Max   micros `json:"maximo"`
}

// ledger: gasto por mês e reservas abertas (conversas-ia/gasto.json). Não guarda texto.
type ledger struct {
	Months   map[string]micros  `json:"meses"`
	Reserves map[string]reserve `json:"reservas"`
}

const ledgerFile = "gasto.json"

var errLedger = errors.New("o registro de gasto da conversa com IA está ilegível")

func readLedger(dir string) (ledger, error) {
	l := ledger{Months: map[string]micros{}, Reserves: map[string]reserve{}}
	b, err := os.ReadFile(filepath.Join(dir, ledgerFile))
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, fmt.Errorf("%w (%v)", errLedger, err)
	}
	if json.Unmarshal(b, &l) != nil {
		return l, errLedger
	}
	if l.Months == nil || l.Reserves == nil {
		return l, errLedger
	}
	return l, nil
}

func (l *ledger) clone() ledger {
	c := ledger{Months: make(map[string]micros, len(l.Months)), Reserves: make(map[string]reserve, len(l.Reserves))}
	for k, v := range l.Months {
		c.Months[k] = v
	}
	for k, v := range l.Reserves {
		c.Reserves[k] = v
	}
	return c
}

func (l *ledger) reserved() (n micros) {
	for _, r := range l.Reserves {
		n += r.Max
	}
	return n
}

func monthOf(t time.Time) string { return t.Format("2006-01") }

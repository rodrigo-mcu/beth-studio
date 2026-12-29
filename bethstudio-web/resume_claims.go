package main

// resume_claims.go — uma conversa do agente é retomada por um só de cada vez.
//
// A fila de retomadas, a faixa "Retomar", a pausa e "Abrir grupo" (agent_groups_open.go)
// digitam `claude --resume <id>`. Cada um conferia o registro do gancho antes, mas o
// registro só aparece alguns segundos depois do Enter: nesse intervalo um segundo clique,
// ou outro caminho, abria a mesma conversa em outro terminal. Aqui fica a reserva, em
// memória, tomada antes de digitar e num lugar só (hub.resumeIn):
//
//   - Reserve: "Abrir grupo" vai abrir um terminal para a sessão. Vale até Release.
//   - Typing: o comando vai ser digitado agora. Só passa sem reserva, ou no terminal para
//     o qual a sessão foi reservada. Vale resumeClaimTTL; depois disso quem diz se a
//     conversa está viva é o registro do gancho (ou a leitura dos processos). Acaba antes se
//     o host mudou, o terminal fechou ou a pessoa já saiu daquele Claude.

import (
	"errors"
	"sync"
	"time"
)

// resumeClaimTTL: quanto o Claude tem para aparecer nos registros depois do Enter.
const resumeClaimTTL = 3 * time.Minute

var errSessionClaimed = errors.New("esta conversa já está sendo retomada em outro terminal")

type resumeClaim struct {
	pane  int // -1 enquanto o terminal não abriu
	at    time.Time
	typed bool
	host  string // os terminais de outro host já não existem
}

type resumeClaims struct {
	mu  sync.Mutex
	m   map[string]resumeClaim
	now func() time.Time
	// host e over podem ser nil. over: o Claude digitado neste terminal já não vale
	host func() string
	over func(sid string, pane int, at time.Time) bool
}

func newResumeClaims(now func() time.Time) *resumeClaims {
	return &resumeClaims{m: map[string]resumeClaim{}, now: now}
}

func (c *resumeClaims) activeLocked(sid string) (resumeClaim, bool) {
	cl, ok := c.m[sid]
	if !ok {
		return cl, false
	}
	host := c.hostNow()
	stale := cl.host != "" && host != "" && cl.host != host
	if cl.typed && !stale {
		stale = c.now().Sub(cl.at) >= resumeClaimTTL || (c.over != nil && c.over(sid, cl.pane, cl.at))
	}
	if stale {
		delete(c.m, sid)
		return resumeClaim{}, false
	}
	return cl, true
}

func (c *resumeClaims) hostNow() string {
	if c.host == nil {
		return ""
	}
	return c.host()
}

// Active: alguém reservou ou acabou de retomar esta sessão.
func (c *resumeClaims) Active(sid string) (pane int, typed, ok bool) {
	if c == nil {
		return -1, false, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cl, ok := c.activeLocked(sid)
	if !ok {
		return -1, false, false
	}
	return cl.pane, cl.typed, true
}

// Reserve: false se outro já a tem.
func (c *resumeClaims) Reserve(sid string) bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, busy := c.activeLocked(sid); busy {
		return false
	}
	c.m[sid] = resumeClaim{pane: -1, at: c.now(), host: c.hostNow()}
	return true
}

// Assign: o terminal da reserva abriu.
func (c *resumeClaims) Assign(sid string, pane int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.m[sid]; ok && !cl.typed {
		cl.pane = pane
		c.m[sid] = cl
	}
}

// Release desfaz a reserva; o que já foi digitado continua valendo até o prazo.
func (c *resumeClaims) Release(sid string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.m[sid]; ok && !cl.typed {
		delete(c.m, sid)
	}
}

// Typing: o comando de retomar vai ser digitado neste terminal. false = não digite.
func (c *resumeClaims) Typing(sid string, pane int) bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, busy := c.activeLocked(sid); busy && (cl.typed || cl.pane != pane) {
		return false
	}
	c.m[sid] = resumeClaim{pane: pane, at: c.now(), typed: true, host: c.hostNow()}
	return true
}

// Drop: a digitação falhou, ou o terminal fechou: a sessão fica livre.
func (c *resumeClaims) Drop(sid string, pane int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.m[sid]; ok && cl.pane == pane {
		delete(c.m, sid)
	}
}

// Mark: esta sessão está sendo reiniciada ou acordada no próprio terminal, por quem já
// conferiu (pane_clear.go, hibernate.go), ou foi digitada antes de o Studio reabrir.
func (c *resumeClaims) Mark(sid string, pane int, at time.Time) {
	if c == nil || sid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[sid] = resumeClaim{pane: pane, at: at, typed: true, host: c.hostNow()}
}

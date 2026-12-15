package main

// ponte_rede_descoberta.go — achar os Studios com a ponte entre PCs ligada na
// rede local: broadcast UDP na porta 47931 ("BETHPONTE1?"); quem está ligado
// responde id, nome e a porta TCP. Sem biblioteca nova e igual no Windows e no
// Mac (o mDNS/Bonjour fica para depois, se precisar). Quando a rede não deixa
// passar broadcast, digita-se IP:porta.

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ponteRedeUDPPort = 47931
	ponteRedeAsk     = "BETHPONTE1?"
)

// redeFound: um Studio que respondeu na rede.
type redeFound struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	Paired bool   `json:"paired"`
}

// startUDP: responde a quem procura (só com a função ligada). Se a porta UDP
// já está em uso (outro Studio no mesmo PC, nos testes), só não responde.
func (r *ponteRede) startUDP() {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(r.bindHost), Port: ponteRedeUDPPort})
	if err != nil {
		r.log("PONTE-REDE descoberta_udp_fechada motivo=%q", oneLineShort(err.Error()))
		return
	}
	r.mu.Lock()
	r.udp = c
	r.mu.Unlock()
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if strings.TrimSpace(string(buf[:n])) != ponteRedeAsk {
				continue
			}
			on, port := r.listening()
			if !on {
				continue
			}
			r.mu.Lock()
			b, _ := json.Marshal(map[string]any{"v": 1, "id": r.f.ID, "name": r.cur.Name, "port": port})
			r.mu.Unlock()
			_, _ = c.WriteToUDP(b, from)
		}
	}()
}

// ponteRedeBroadcasts: 255.255.255.255 e o broadcast de cada placa IPv4 (o
// Windows manda o 255.255.255.255 só por uma placa).
func ponteRedeBroadcasts() []string {
	seen := map[string]bool{"255.255.255.255": true}
	out := []string{"255.255.255.255"}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || len(ipn.Mask) != 4 {
				continue
			}
			b := make(net.IP, 4)
			for i := range ip {
				b[i] = ip[i] | ^ipn.Mask[i]
			}
			if s := b.String(); !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// discover procura por `wait` e devolve quem respondeu (menos este Studio).
func (r *ponteRede) discover(ctx context.Context, wait time.Duration) ([]redeFound, error) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	for _, b := range ponteRedeBroadcasts() {
		_, _ = c.WriteToUDP([]byte(ponteRedeAsk), &net.UDPAddr{IP: net.ParseIP(b), Port: ponteRedeUDPPort})
	}
	// o próprio PC (outro Studio aqui, só para teste)
	_, _ = c.WriteToUDP([]byte(ponteRedeAsk), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: ponteRedeUDPPort})
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetReadDeadline(deadline)
	r.mu.Lock()
	me := r.f.ID
	paired := map[string]bool{}
	for _, p := range r.f.Peers {
		if p.State == redePareado {
			paired[p.ID] = true
		}
	}
	r.mu.Unlock()
	found := map[string]redeFound{}
	buf := make([]byte, 1024)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			break
		}
		var in struct {
			V    int    `json:"v"`
			ID   string `json:"id"`
			Name string `json:"name"`
			Port int    `json:"port"`
		}
		if json.Unmarshal(buf[:n], &in) != nil || in.ID == "" || in.ID == me || in.Port <= 0 || in.Port > 65535 {
			continue
		}
		f := redeFound{ID: in.ID, Name: redeCleanName(in.Name, 60), Addr: net.JoinHostPort(from.IP.String(), strconv.Itoa(in.Port)), Paired: paired[in.ID]}
		// a mesma máquina por mais de um caminho: o endereço da rede vale mais que o 127.0.0.1
		if cur, ok := found[in.ID]; ok && !strings.HasPrefix(cur.Addr, "127.") {
			continue
		}
		found[in.ID] = f
	}
	out := make([]redeFound, 0, len(found))
	for _, f := range found {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

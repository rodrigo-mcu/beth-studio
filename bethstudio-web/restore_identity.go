package main

// restore_identity.go — o terminal recriado herda o nome do antigo.
//
// O nome dado a um terminal no Studio (pane_names do web-settings.json) e a
// aparência própria dele são guardados pelo número do terminal. Uma recriação
// gera números novos: em 2026-12-15, depois da queda do WSL, ~35 terminais
// voltaram sem o nome que tinham, e os antigos ficaram com "gone_since".
//
// Agora:
//   - a receita guarda o nome do terminal e o nome da aba (paneSpec.Name e Tab);
//   - toda recriação feita com o host já em uso (WSL que caiu, lista guardada,
//     página de início, comando `restaurar`) passa o nome, a aparência e o lugar
//     na aba do terminal antigo para o novo (carryIdentity);
//   - `bethstudio-tool restaurar nomes` casa terminais já recriados com a receita
//     (sessão do agente, ou pasta + distro) e reaplica os nomes (matchRecreated).

import (
	"strconv"
	"strings"
	"time"
)

// attachPaneNames põe na receita o nome dado a cada terminal e o nome da aba onde ele está.
func attachPaneNames(specs []paneSpec, names map[string]*PaneName, layout *WebLayout) []paneSpec {
	tabOf := map[int]string{}
	if layout != nil {
		for _, t := range layout.Tabs {
			if strings.TrimSpace(t.Name) == "" {
				continue
			}
			forEachLeafOf(t.Root, func(n *LayoutNode) {
				if !n.Gone {
					if _, ok := tabOf[n.Pane]; !ok {
						tabOf[n.Pane] = t.Name
					}
				}
			})
		}
	}
	for i := range specs {
		if n := names[strconv.Itoa(specs[i].PaneID)]; n != nil && n.GoneSince == "" {
			specs[i].Name = n.Name
		}
		if t := tabOf[specs[i].PaneID]; t != "" {
			specs[i].Tab = t
		}
	}
	return specs
}

// sameOldHost: a entrada (nome, aparência ou folha) é do host da receita.
func sameOldHost(entry, oldHost string) bool {
	return entry == "" || oldHost == "" || entry == oldHost
}

// identityCarry: o que carryIdentity mudou.
type identityCarry struct {
	Names  int // nomes passados (ou recriados pela receita)
	Looks  int // aparências passadas
	Leaves int // folhas de aba que voltaram a mostrar o terminal
}

// carryIdentity passa do terminal antigo para o novo (m: antigo -> novo) o nome,
// a aparência e a folha encerrada que ele ocupava numa aba. specNames: o nome
// guardado na receita (vale quando o web-settings não tem mais o antigo).
// force: troca também o nome que o terminal novo já tem.
func (st *settingsStore) carryIdentity(oldHost, newHost string, m map[int]int, specNames map[int]string, force bool) identityCarry {
	var out identityCarry
	if len(m) == 0 {
		return out
	}
	_, _ = st.mutate(func() error {
		out = carryIdentityLocked(&st.s, oldHost, newHost, m, specNames, force, time.Now())
		if out == (identityCarry{}) {
			return nil
		}
		return st.saveLocked()
	})
	return out
}

func carryIdentityLocked(s *webSettings, oldHost, newHost string, m map[int]int, specNames map[int]string, force bool, now time.Time) identityCarry {
	var out identityCarry
	stamp := now.Format(time.RFC3339)
	live := map[int]bool{} // terminais novos que já estão numa folha viva
	forEachLeaf(s.Layout, func(n *LayoutNode) {
		if !n.Gone {
			live[n.Pane] = true
		}
	})
	for old, nid := range m {
		if old == nid {
			continue
		}
		ok, nk := strconv.Itoa(old), strconv.Itoa(nid)
		// nome
		if s.PaneNames == nil {
			s.PaneNames = map[string]*PaneName{}
		}
		if cur := s.PaneNames[nk]; cur == nil || force {
			if n := s.PaneNames[ok]; n != nil && sameOldHost(n.HostID, oldHost) {
				c := *n
				c.HostID, c.GoneSince, c.UpdatedAt = newHost, "", stamp
				s.PaneNames[nk] = &c
				delete(s.PaneNames, ok)
				out.Names++
			} else if name := strings.TrimSpace(specNames[old]); name != "" && (cur == nil || cur.Name != name) {
				s.PaneNames[nk] = &PaneName{Name: name, HostID: newHost, UpdatedAt: stamp}
				out.Names++
			}
		}
		// aparência própria
		if a := s.Panes[ok]; a != nil && sameOldHost(a.HostID, oldHost) && (s.Panes[nk] == nil || force) {
			c := *a
			c.HostID = newHost
			s.Panes[nk] = &c
			delete(s.Panes, ok)
			out.Looks++
		}
		// a folha encerrada do terminal antigo volta a mostrar o novo, no mesmo lugar
		if live[nid] {
			continue
		}
		done := false
		forEachLeaf(s.Layout, func(n *LayoutNode) {
			if done || !n.Gone || n.Pane != old || !sameOldHost(n.HostID, oldHost) {
				return
			}
			n.Pane, n.HostID, n.Gone = nid, newHost, false
			done = true
			live[nid] = true
			out.Leaves++
		})
	}
	return out
}

// specNameMap: pane antigo -> nome guardado na receita.
func specNameMap(specs []paneSpec) map[int]string {
	out := map[int]string{}
	for _, s := range specs {
		if s.Name != "" {
			out[s.PaneID] = s.Name
		}
	}
	return out
}

// matchRecreated casa os terminais da receita (old) com os vivos (live) que os
// recriaram: primeiro pela sessão do agente, depois pela mesma pasta, distro e
// tipo (com o título para desempatar). Terminal vivo com o mesmo número do antigo
// é o próprio (nada a fazer). Devolve antigo -> novo.
func matchRecreated(old, live []paneSpec) map[int]int {
	out := map[int]int{}
	used := map[int]bool{}
	liveIDs := map[int]bool{}
	for _, l := range live {
		liveIDs[l.PaneID] = true
	}
	var rest []paneSpec
	for _, o := range old {
		if liveIDs[o.PaneID] {
			used[o.PaneID] = true // ainda é o mesmo terminal
			continue
		}
		rest = append(rest, o)
	}
	// 1) a mesma sessão de agente
	var rest2 []paneSpec
	for _, o := range rest {
		found := false
		if o.Resume != nil && o.Resume.SessionID != "" {
			for _, l := range live {
				if !used[l.PaneID] && l.Resume != nil && l.Resume.SessionID == o.Resume.SessionID {
					out[o.PaneID], used[l.PaneID], found = l.PaneID, true, true
					break
				}
			}
		}
		if !found {
			rest2 = append(rest2, o)
		}
	}
	// 2) mesma pasta, distro e tipo; com mais de um, o mesmo título; sem desempate, nada
	for _, o := range rest2 {
		k := specKey(o)
		var cands []paneSpec
		for _, l := range live {
			if !used[l.PaneID] && specKey(l) == k {
				cands = append(cands, l)
			}
		}
		pick := -1
		switch {
		case len(cands) == 1:
			pick = cands[0].PaneID
		case len(cands) > 1 && titleKey(o.Title) != "":
			for _, c := range cands {
				if titleKey(c.Title) == titleKey(o.Title) {
					if pick >= 0 { // dois com o mesmo título: não dá para saber
						pick = -2
						break
					}
					pick = c.PaneID
				}
			}
		}
		if pick >= 0 {
			out[o.PaneID], used[pick] = pick, true
		}
	}
	return out
}

// fillSpecNames: terminal recriado sem nome ganha o nome guardado na receita.
func (st *settingsStore) fillSpecNames(m map[int]int, specNames map[int]string) {
	if len(m) == 0 {
		return
	}
	_, _ = st.mutate(func() error {
		host := ""
		changed := false
		for old, nid := range m {
			name := strings.TrimSpace(specNames[old])
			key := strconv.Itoa(nid)
			if name == "" || st.s.PaneNames[key] != nil {
				continue
			}
			if st.s.PaneNames == nil {
				st.s.PaneNames = map[string]*PaneName{}
			}
			if host == "" {
				host = st.hostIDLocked()
			}
			st.s.PaneNames[key] = &PaneName{Name: name, HostID: host, UpdatedAt: time.Now().Format(time.RFC3339)}
			changed = true
		}
		if !changed {
			return nil
		}
		return st.saveLocked()
	})
}

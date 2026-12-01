package main

// restore_why.go — por que restaurou ou não, e o que houve com cada terminal, no events.log.
// Só números, tipos de terminal e o nome do arquivo da receita: nenhuma pasta nem título.

import (
	"fmt"
	"time"
)

// restoreReason repete as condições de shouldRestore, uma a uma, para dizer qual valeu.
func restoreReason(f specsFile, have bool, host string, panes int, now time.Time) (restore bool, why string) {
	switch {
	case !have:
		return false, "sem_receita_legivel"
	case len(f.Specs) == 0:
		return false, "receita_vazia"
	case host == "":
		return false, "host_ainda_sem_identidade"
	case f.HostID == "":
		return false, "receita_sem_host"
	case f.HostID == host:
		return false, "mesmo_host"
	case !recentSpecs(f, now):
		return false, "receita_antiga"
	case panes != 0:
		return false, "host_ja_tem_terminais"
	}
	return true, "host_novo_e_vazio"
}

func (c *restoreCoordinator) noteWhy(panes int, host string, f specsFile, have, restore bool) {
	want, why := restoreReason(f, have, host, panes, c.d.now())
	if want != restore {
		why = "regra_diferente" // não deveria: o teste cobre as duas
	}
	decision := "nao_restaurar"
	if restore {
		decision = "restaurar"
	}
	key := fmt.Sprintf("%s %s %s %s", decision, why, host, f.HostID)
	c.mu.Lock()
	same := key == c.lastWhy
	c.lastWhy = key
	c.mu.Unlock()
	if same {
		return
	}
	eventsLog.note("studio", "RESTAURA decisao=%s motivo=%s arquivo=pane-specs.json estado=%s receita_de=%s terminais_na_receita=%d salva=%s terminais_no_host=%d",
		decision, why, map[bool]string{true: "valido", false: "ausente_ou_ilegivel"}[have], orDash(f.HostID), len(f.Specs), orDash(f.SavedAt), panes)
}

// noteRestoreResult: uma linha por terminal.
func noteRestoreResult(file specsFile, res restoreResult) {
	failed := map[int]string{}
	for _, f := range res.Failed {
		failed[f.PaneID] = f.Reason
	}
	pending := map[int]bool{}
	for _, p := range res.Pending {
		pending[p.PaneID] = true
	}
	for _, s := range file.Specs {
		out := "resultado=nao_tentado"
		if id, ok := res.Map[s.PaneID]; ok {
			out = fmt.Sprintf("resultado=recriado agora=%d", id)
		} else if why, ok := failed[s.PaneID]; ok {
			out = "resultado=falhou motivo=" + redactText(why)
		} else if pending[s.PaneID] || (s.OrigHost != "" && pending[s.OrigPane]) {
			out = "resultado=pendente motivo=a_pasta_nao_existe_ou_o_tempo_acabou"
		}
		eventsLog.note("studio", "RESTAURA terminal era=%d tipo=%s %s", s.PaneID, orDash(s.Kind), out)
	}
	eventsLog.note("studio", "RESTAURA terminou receita_de=%s terminais=%d recriados=%d falharam=%d pendentes=%d", orDash(file.HostID), len(file.Specs), len(res.Map), len(res.Failed), len(res.Pending))
}

package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Textos no formato das respostas do Claude Code (sintéticos, sem conversa real).

func cqTexts(qs []claudeQuestion) []string {
	var out []string
	for _, q := range qs {
		out = append(out, q.Text)
	}
	return out
}

func TestClaudeQuestionsNone(t *testing.T) {
	text := "Pronto. Corrigi o teste e rodei `go test ./...`: tudo passou.\n\n- `server.go`: trata o erro\n- `api.go`: novo campo\n\nCommit `abc1234` enviado."
	if qs := claudeQuestions(text); len(qs) != 0 {
		t.Fatalf("não devia achar pergunta: %+v", qs)
	}
}

func TestClaudeQuestionsIgnoresCodeURLsQuotesAndHeadings(t *testing.T) {
	text := strings.Join([]string{
		"## Por que o teste falhava?",
		"",
		"O filtro usava `foo?.bar` e a URL https://exemplo.test/busca?q=1 tinha query.",
		"",
		"```js",
		"const ok = a ? b : c; // isto funciona?",
		"```",
		"",
		"> Você perguntou: dá para ser mais rápido?",
		"",
		"| coluna | ok? |",
		"|---|---|",
		"",
		"Corrigido.",
	}, "\n")
	if qs := claudeQuestions(text); len(qs) != 0 {
		t.Fatalf("código, URL, citação, tabela e título não contam: %+v", qs)
	}
}

func TestClaudeQuestionsSimpleWithYesNo(t *testing.T) {
	text := "Terminei a migração e os testes passaram.\n\nQuer que eu faça o push agora, sim ou não?"
	qs := claudeQuestions(text)
	if len(qs) != 1 {
		t.Fatalf("qs=%+v", qs)
	}
	if qs[0].Text != "Quer que eu faça o push agora, sim ou não?" || !reflect.DeepEqual(qs[0].Options, []string{"Sim", "Não"}) {
		t.Fatalf("q=%+v", qs[0])
	}
}

func TestClaudeQuestionsPendenciasSection(t *testing.T) {
	text := strings.Join([]string{
		"Publiquei a versão 1.4 e atualizei o site.",
		"",
		"## Pendências com você",
		"",
		"1. **Assinatura no Mac**: rodar o script de assinatura na sua sessão.",
		"2. Posso apagar o branch antigo `teste/x`?",
		"3. Qual nome prefere para o instalador: a) Beth-Setup b) BethStudio-Setup?",
		"",
		"## Próximos passos",
		"",
		"- revisar o changelog",
	}, "\n")
	qs := claudeQuestions(text)
	want := []string{
		"Assinatura no Mac: rodar o script de assinatura na sua sessão.",
		"Posso apagar o branch antigo teste/x?",
		"Qual nome prefere para o instalador: a) Beth-Setup b) BethStudio-Setup?",
	}
	if !reflect.DeepEqual(cqTexts(qs), want) {
		t.Fatalf("textos=%q", cqTexts(qs))
	}
	for _, q := range qs {
		if q.Context != "Pendências com você" {
			t.Fatalf("contexto=%q", q.Context)
		}
	}
	if !reflect.DeepEqual(qs[2].Options, []string{"a) Beth-Setup", "b) BethStudio-Setup"}) {
		t.Fatalf("opções=%q", qs[2].Options)
	}
}

func TestClaudeQuestionsLeadLineWithList(t *testing.T) {
	text := strings.Join([]string{
		"Tudo pronto no código. Preciso que você decida:",
		"",
		"- se o painel abre sozinho ou só pelo selo",
		"- o limite de perguntas por resposta",
	}, "\n")
	qs := claudeQuestions(text)
	if len(qs) != 2 || qs[0].Text != "se o painel abre sozinho ou só pelo selo" || qs[0].Context != "Tudo pronto no código. Preciso que você decida" {
		t.Fatalf("qs=%+v", qs)
	}
}

func TestClaudeQuestionsNumberedOptionsAfterQuestion(t *testing.T) {
	text := strings.Join([]string{
		"O instalador ficou pronto. Como prefere seguir?",
		"",
		"1. Publicar agora",
		"2. Esperar o teste no Mac",
		"3. Cancelar",
	}, "\n")
	qs := claudeQuestions(text)
	if len(qs) != 1 || qs[0].Text != "Como prefere seguir?" {
		t.Fatalf("qs=%+v", qs)
	}
	if !reflect.DeepEqual(qs[0].Options, []string{"Publicar agora", "Esperar o teste no Mac", "Cancelar"}) {
		t.Fatalf("opções=%q", qs[0].Options)
	}
}

func TestClaudeQuestionsOrOptions(t *testing.T) {
	cases := map[string][]string{
		"A sessão caiu de novo. Continua ou sai?":                {"Continua", "Sai"},
		"Você prefere o tema claro ou escuro?":                   nil, // "o tema claro" tem 3 palavras: vale
		"Rodo agora, depois ou nunca?":                           {"Rodo agora", "Depois", "Nunca"},
		"Quer que eu abra o PR ou não?":                          {"Sim", "Não"},
		"Opção A: manter o padrão, Opção B: ligar sempre. Qual?": nil,
	}
	for in, want := range cases {
		qs := claudeQuestions(in)
		if len(qs) == 0 {
			t.Fatalf("%q: sem pergunta", in)
		}
		got := qs[len(qs)-1].Options
		if want == nil {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: opções=%q, queria %q", in, got, want)
		}
	}
	qs := claudeQuestions("Você prefere o tema claro ou escuro?")
	if !reflect.DeepEqual(qs[0].Options, []string{"O tema claro", "Escuro"}) {
		t.Fatalf("opções=%q", qs[0].Options)
	}
}

func TestClaudeQuestionsOpcaoAB(t *testing.T) {
	text := "Há dois caminhos: Opção A: manter o arquivo antigo; Opção B: migrar tudo agora. Qual você escolhe, A ou B?"
	qs := claudeQuestions(text)
	if len(qs) != 1 {
		t.Fatalf("qs=%+v", qs)
	}
	if !reflect.DeepEqual(qs[0].Options, []string{"A", "B"}) {
		t.Fatalf("opções=%q", qs[0].Options)
	}
	qs = claudeQuestions("Prefere Opção A: manter o arquivo antigo, ou Opção B: migrar tudo agora?")
	if len(qs) != 1 || !reflect.DeepEqual(qs[0].Options, []string{"Opção A: manter o arquivo antigo", "Opção B: migrar tudo agora"}) {
		t.Fatalf("qs=%+v", qs)
	}
}

func TestClaudeQuestionsManyAndShortOnes(t *testing.T) {
	text := strings.Join([]string{
		"Fiz as três mudanças. Algumas dúvidas antes de seguir:",
		"",
		"- O selo deve ficar na aba também?",
		"- E no celular?",
		"",
		"Rodei os testes. Certo?",
	}, "\n")
	qs := claudeQuestions(text)
	want := []string{"O selo deve ficar na aba também?", "E no celular?", "Rodei os testes. Certo?"}
	if !reflect.DeepEqual(cqTexts(qs), want) {
		t.Fatalf("textos=%q", cqTexts(qs))
	}
}

func TestClaudeQuestionsClipsLongText(t *testing.T) {
	long := strings.Repeat("palavra ", 60) + "certo?"
	qs := claudeQuestions(long)
	if len(qs) != 1 || len([]rune(qs[0].Text)) > cqMaxText || !strings.HasSuffix(qs[0].Text, "…") {
		t.Fatalf("qs=%+v", qs)
	}
}

// ---- API (transcrito sintético) -----------------------------------------------------

func TestClaudeQuestionsAPIOffByDefault(t *testing.T) {
	h := newChatHarness(t)
	h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"), asstBlock("a1", "u1", "m1", "end_turn", txt("Faço o push?")))
	if st := h.c.State(); st.Questions {
		t.Fatal("a opção nasce desligada")
	}
	if r := h.c.Questions(1); r.State != cqStOff || len(r.Items) != 0 {
		t.Fatalf("desligada não lê nada: %+v", r)
	}
}

func TestClaudeQuestionsAPIReadyTurn(t *testing.T) {
	h := newChatHarness(t)
	p := h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"),
		asstBlock("a1", "u1", "m1", "tool_use", txt("Vou rodar os testes."), toolUse("t1", "Bash", map[string]any{"command": "go test"})),
		toolResultLine("u2", "a1", "t1", "ok", false),
		asstBlock("a2", "u2", "m2", "end_turn", txt("Testes ok. Faço o push agora, sim ou não?")))
	if err := h.c.SetQuestions(true); err != nil {
		t.Fatal(err)
	}
	if !h.c.State().Questions {
		t.Fatal("estado não mostra a opção ligada")
	}
	r := h.c.Questions(1)
	if r.State != chatStOK || r.Phase != "ready" || r.ID != "m2" || len(r.Items) != 1 || r.Items[0].Options[0] != "Sim" {
		t.Fatalf("%+v", r)
	}
	// a pessoa respondeu: o turno anda e as perguntas somem
	writeLines(t, p, userStr("u1", "", "x"),
		asstBlock("a2", "u1", "m2", "end_turn", txt("Faço o push?")),
		userStr("u3", "a2", "sim"))
	os.Chtimes(p, time.Now().Add(-time.Minute), time.Now().Add(-time.Minute))
	if r := h.c.Questions(1); len(r.Items) != 0 || r.Phase != "busy" {
		t.Fatalf("depois da resposta: %+v", r)
	}
}

func TestClaudeQuestionsAPIBusyAndAskUserQuestion(t *testing.T) {
	h := newChatHarness(t)
	_ = h.c.SetQuestions(true)
	h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"),
		asstBlock("a1", "u1", "m1", "tool_use", txt("Qual nome você prefere?"), toolUse("t1", "AskUserQuestion", map[string]any{"questions": []any{}})))
	r := h.c.Questions(1)
	if !r.Asking || len(r.Items) != 0 {
		t.Fatalf("AskUserQuestion pendente não mostra o painel: %+v", r)
	}
	h2 := newChatHarness(t)
	_ = h2.c.SetQuestions(true)
	h2.session(t, 2, "bbbbbbbb-2222", userStr("u1", "", "x"),
		asstBlock("a1", "u1", "m1", "", txt("Será que isso funciona?")))
	if r := h2.c.Questions(2); r.Phase != "busy" || len(r.Items) != 0 {
		t.Fatalf("turno aberto: %+v", r)
	}
}

func TestClaudeQuestionsTrickyOptions(t *testing.T) {
	qs := claudeQuestions(`Coautoria nos commits: a linha "Co-Authored-By: Claude" continua ou sai?`)
	if len(qs) != 1 || !reflect.DeepEqual(qs[0].Options, []string{"Continua", "Sai"}) {
		t.Fatalf("aspas: %+v", qs)
	}
	qs = claudeQuestions("O túnel entra no mesmo Pro de US$ 9,99 ou é um plano à parte?")
	if len(qs) != 1 || (len(qs[0].Options) > 0 && qs[0].Options[0] == "99") {
		t.Fatalf("vírgula de número não separa opção: %+v", qs)
	}
	qs = claudeQuestions("## Decida\n\n1. Na web grátis, dá para enviar texto? A) não envia, B) só texto curto, até 200 caracteres, ou C) envia livre. Recomendo A ou B.")
	want := []string{"A) não envia", "B) só texto curto, até 200 caracteres", "C) envia livre"}
	if len(qs) != 1 || !reflect.DeepEqual(qs[0].Options, want) {
		t.Fatalf("opções com letra: %+v", qs)
	}
	qs = claudeQuestions("Faço com a opção (a) (lembrete no fim) ou a (b) (rascunho automático)?")
	if len(qs) != 1 || !reflect.DeepEqual(qs[0].Options, []string{"a) lembrete no fim", "b) rascunho automático"}) {
		t.Fatalf("(a) ou a (b): %+v", qs)
	}
}

func TestClaudeQuestionsLeadThatIsNotAQuestion(t *testing.T) {
	text := "Sim, é isso. A spec já está atualizada com as suas decisões:\n\n- tudo continua aberto;\n- preço semestral.\n\nFicaram perguntas para depois:\n\n- Uma assinatura vale para iOS e Android juntos?"
	qs := claudeQuestions(text)
	if len(qs) != 1 || qs[0].Text != "Uma assinatura vale para iOS e Android juntos?" {
		t.Fatalf("qs=%q", cqTexts(qs))
	}
}

func TestClaudeQuestionsImplicitYesNo(t *testing.T) {
	for _, in := range []string{"Faço?", "Posso apagar o branch antigo?", "Quer que eu publique agora?"} {
		qs := claudeQuestions("Tudo pronto. " + in)
		if len(qs) != 1 || !reflect.DeepEqual(qs[0].Options, []string{"Sim", "Não"}) {
			t.Fatalf("%q: %+v", in, qs)
		}
	}
	if qs := claudeQuestions("Qual nome você prefere para o instalador?"); len(qs) != 1 || len(qs[0].Options) != 0 {
		t.Fatalf("pergunta aberta não ganha sim/não: %+v", qs)
	}
}

package main

import "testing"

func TestUnwrapPasted(t *testing.T) {
	const a, z = `<pasted_content id="8e02">`, `</pasted_content id="8e02">`
	for _, c := range []struct{ name, in, want string }{
		{"mensagem do chat", "\n\n" + a + "\n14 - sim\n15 - não\n\n\noutra coisa\n" + z + "\n", "14 - sim\n15 - não\n\n\noutra coisa"},
		{"texto em volta", "olha isto:\n\n" + a + "\nlog\n" + z + "\no que é?", "olha isto:\nlog\no que é?"},
		{"dois trechos", a + "\num\n" + z + "\n" + `<pasted_content id="b1">` + "\ndois\n" + `</pasted_content id="b1">`, "um\ndois"},
		{"recuo mantido", a + "\n  if x {\n  }\n" + z, "  if x {\n  }"},
		{"sem fechar", a + "\nmeio", a + "\nmeio"},
		{"id diferente", a + "\nx\n" + `</pasted_content id="zz">`, a + "\nx\n" + `</pasted_content id="zz">`},
		{"citando a marca", "o que é <pasted_content>?", "o que é <pasted_content>?"},
		{"comum", "\noi\n", "\noi\n"},
	} {
		if got := unwrapPasted(c.in); got != c.want {
			t.Errorf("%s: %q, queria %q", c.name, got, c.want)
		}
	}
}

func TestPastedNeverReachesChat(t *testing.T) {
	const msg = "\n\n<pasted_content id=\"8e02\">\noi\ntudo bem?\n</pasted_content id=\"8e02\">\n"
	recs := decodeAll(t,
		userStr("u1", "", msg),
		jl(map[string]any{"type": "user", "uuid": "u2", "parentUuid": "u1", "message": map[string]any{"role": "user",
			"content": []map[string]any{{"type": "text", "text": msg}}}}),
		jl(map[string]any{"type": "queue-operation", "operation": "enqueue", "content": msg}),
		jl(map[string]any{"type": "attachment", "uuid": "u3", "parentUuid": "u2",
			"attachment": map[string]any{"type": "queued_command", "prompt": msg, "commandMode": "prompt"}}),
	)
	if len(recs) != 4 {
		t.Fatalf("%d registros", len(recs))
	}
	for i, r := range recs {
		if r.Text != "oi\ntudo bem?" {
			t.Errorf("registro %d (%s): %q", i, r.Type, r.Text)
		}
	}
}

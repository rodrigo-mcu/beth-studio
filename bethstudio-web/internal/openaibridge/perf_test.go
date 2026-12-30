package openaibridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

// bigBody monta um pedido de cerca de 4 MB, como o de uma conversa longa.
func bigBody() []byte {
	var b bytes.Buffer
	b.WriteString(`{"model":"gpt-6-sol","max_tokens":32000,"stream":true,"thinking":{"type":"adaptive"},"system":"instruções","tools":[`)
	for i := range 120 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"name":"tool_%d","description":"%s","input_schema":{"type":"object","properties":{"a":{"type":"string","description":"%s"}}}}`, i, strings.Repeat("d ", 400), strings.Repeat("p ", 100))
	}
	b.WriteString(`],"messages":[{"role":"user","content":"começo"}`)
	text, _ := json.Marshal(strings.Repeat("linha de código com \"aspas\" e acentuação\n", 80))
	img := strings.Repeat("QUJD", 50_000)
	for i := 0; b.Len() < 4<<20; i++ {
		fmt.Fprintf(&b, `,{"role":"assistant","content":[{"type":"text","text":"passo"},{"type":"tool_use","id":"toolu_%d","name":"tool_1","input":{"a":%s}}]}`, i, text)
		if i%100 == 7 {
			fmt.Fprintf(&b, `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%d","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"%s"}}]}]}`, i, img)
		} else {
			fmt.Fprintf(&b, `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%d","content":%s}]}`, i, text)
		}
	}
	b.WriteString(`]}`)
	return b.Bytes()
}

func BenchmarkConvert4MB(b *testing.B) {
	body := bigBody()
	for _, api := range []API{Responses, Chat} {
		b.Run([]string{"Responses", "Chat"}[api], func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				if _, bad := Convert(body, Options{API: api}); bad != nil {
					b.Fatal(bad)
				}
			}
		})
	}
}

func BenchmarkEstimate4MB(b *testing.B) {
	body := bigBody()
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for range b.N {
		EstimateTokens(body, Options{API: Chat})
	}
}

// BenchmarkStream: 20 mil pedaços de texto, cada um entregue como chega.
func BenchmarkStream(b *testing.B) {
	one := []byte(sse(`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"palavra ","sequence_number":7,"obfuscation":"abcdef"}`))
	b.SetBytes(int64(len(one) * 20_000))
	b.ReportAllocs()
	for range b.N {
		s := request(b, Options{}, "").NewStream()
		for range 20_000 {
			_, _ = io.Discard.Write(s.Feed(one))
		}
	}
}

// O stream não junta a resposta: depois de 64 MB de texto, quase nada fica guardado.
func TestStreamMemory(t *testing.T) {
	one := []byte(sse(`{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"` + strings.Repeat("x", 64<<10) + `"}`))
	s := request(t, Options{}, "").NewStream()
	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	s.Feed(one)
	before := heap()
	for range 1000 {
		s.Feed(one)
	}
	if after := heap(); after > before+2<<20 {
		t.Errorf("guardou %d KB", (after-before)>>10)
	}
	runtime.KeepAlive(s)
}

// Todo pedido a um provedor da Anthropic passa por aqui: sem a marca, tem de custar quase nada.
func BenchmarkStripNothing4MB(b *testing.B) {
	body := bigBody()
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for range b.N {
		StripReasoning(body)
	}
}

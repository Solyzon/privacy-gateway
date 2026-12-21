package body

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func largeHistory(turns int) []byte {
	var messages []map[string]any
	for i := range turns {
		var lines []string
		for j := range 120 {
			lines = append(lines, fmt.Sprintf("func handler%d_%d(w http.ResponseWriter) { log.Printf(\"user %%s\", \"client%d@mail-client.fr\") }", i, j, i*1000+j))
		}
		messages = append(messages,
			map[string]any{"role": "assistant", "content": []map[string]any{{"type": "tool_use", "id": fmt.Sprint("toolu_", i), "name": "Read", "input": map[string]string{"file_path": "/src/a.go"}}}},
			map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": fmt.Sprint("toolu_", i), "content": strings.Join(lines, "\n")}}})
	}
	b, _ := json.Marshal(map[string]any{"model": "m", "messages": messages})
	return b
}

func BenchmarkMaskLargeHistory(b *testing.B) {
	body := largeHistory(80)
	b.ReportMetric(float64(len(body)>>10), "KiB")
	m := masker()
	MaskRequest(body, m)
	b.ResetTimer()
	for range b.N {
		MaskRequest(body, m)
	}
}

func BenchmarkMaskLargeHistoryCold(b *testing.B) {
	body := largeHistory(80)
	for range b.N {
		MaskRequest(body, masker())
	}
}

func toolSchemas(tools int) []byte {
	var list []map[string]any
	for i := range tools {
		properties := map[string]any{}
		for j := range 15 {
			properties[fmt.Sprint("field", j)] = map[string]any{"type": "string", "description": fmt.Sprintf("Optional identifier %d of the item to read, as returned by list call number %d", j, i)}
		}
		list = append(list, map[string]any{"name": fmt.Sprint("tool", i), "description": strings.Repeat("Reads one item and returns its content. ", 12), "input_schema": map[string]any{"type": "object", "properties": properties}})
	}
	b, _ := json.Marshal(map[string]any{"model": "m", "tools": list, "messages": []map[string]any{{"role": "user", "content": "bonjour"}}})
	return b
}

func BenchmarkMaskToolSchemas(b *testing.B) {
	body := toolSchemas(200)
	b.ReportMetric(float64(len(body)>>10), "KiB")
	m := masker()
	MaskRequest(body, m)
	b.ResetTimer()
	for range b.N {
		MaskRequest(body, m)
	}
}

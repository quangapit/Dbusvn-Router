package toolguard

import "testing"

func TestInspectMessagesDetectsStalledLoopAndMissingResult(t *testing.T) {
	call := map[string]any{
		"role": "assistant",
		"tool_calls": []any{
			map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "read_file", "arguments": `{"path":"a"}`}},
		},
	}
	msgs := []map[string]any{call, call, call}
	res := InspectMessages(msgs)
	if res.Intervention == nil {
		t.Fatal("expected stalled loop intervention")
	}
	foundMissing := false
	for _, f := range res.Findings {
		if f.Signal == SignalMissingResult {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatal("expected missing tool result finding")
	}
}

func TestClassifyErrorToolAndClientShape(t *testing.T) {
	if f, ok := ClassifyError(400, "invalid tool schema"); !ok || f.Signal != SignalToolSchema {
		t.Fatalf("tool schema classify = %+v ok=%v", f, ok)
	}
	if f, ok := ClassifyError(400, "unsupported_client_by_model"); !ok || f.Signal != SignalClientShape {
		t.Fatalf("client shape classify = %+v ok=%v", f, ok)
	}
	if _, ok := ClassifyError(500, "internal error"); ok {
		t.Fatal("plain 500 must not be classified as tool/client shape")
	}
}

func TestSameToolWithDifferentResultsDoesNotIntervene(t *testing.T) {
	call := func(id string) map[string]any {
		return map[string]any{
			"role": "assistant",
			"tool_calls": []any{
				map[string]any{"id": id, "type": "function", "function": map[string]any{"name": "bash", "arguments": `{"cmd":"npm test"}`}},
			},
		}
	}
	result := func(id, text string) map[string]any {
		return map[string]any{"role": "tool", "tool_call_id": id, "content": text}
	}
	msgs := []map[string]any{
		call("1"), result("1", "fail A"),
		call("2"), result("2", "fail B"),
		call("3"), result("3", "pass C"),
	}
	res := InspectMessages(msgs)
	if res.Intervention != nil {
		t.Fatal("changing tool results should not trigger intervention")
	}
	foundWarn := false
	for _, f := range res.Findings {
		if f.Signal == SignalStalledLoop && f.Action == "warn" {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatal("expected warning finding for repeated call with progress")
	}
}

func TestStalledLoopWithSameResultsIntervenes(t *testing.T) {
	msgs := []map[string]any{}
	for i := 0; i < 3; i++ {
		id := "call_" + string(rune('a'+i))
		msgs = append(msgs,
			map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": "bash", "arguments": `{"cmd":"npm test"}`}}}},
			map[string]any{"role": "tool", "tool_call_id": id, "content": "same failure"},
		)
	}
	if res := InspectMessages(msgs); res.Intervention == nil {
		t.Fatal("identical results should trigger intervention")
	}
}

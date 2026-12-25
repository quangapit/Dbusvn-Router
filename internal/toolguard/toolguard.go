// Package toolguard protects the tool/IDE flow from malformed turns and
// stalled tool loops before the upstream can reject or penalize the account.
// It reads request history only; it does not call providers or mutate accounts.
package toolguard

import (
	"strings"

	"dbusvn/router/internal/resilience"
)

type Signal string

const (
	SignalStalledLoop   Signal = "stalled_tool_loop"
	SignalMissingResult Signal = "missing_tool_result"
	SignalOrphanResult  Signal = "orphan_tool_result"
	SignalToolSchema    Signal = "tool_schema"
	SignalClientShape   Signal = "client_shape"
)

type Finding struct {
	Signal   Signal `json:"signal"`
	Tool     string `json:"tool,omitempty"`
	Count    int    `json:"count,omitempty"`
	Message  string `json:"message"`
	Action   string `json:"action"`
	Severity string `json:"severity"`
}

type Result struct {
	Findings     []Finding
	Intervention *resilience.StalledLoopIntervention
}

// InspectMessages checks OpenAI and Claude-style message history for a stalled
// tool loop, missing/orphan tool results, and tool schema hints. A stalled loop
// produces an Intervention that the handler can send back instead of letting
// the client spin and burn the provider account.
func InspectMessages(messages []map[string]any) Result {
	res := Result{}
	uses, results, callIDs, resultText := collectToolFlow(messages)
	if i := resilience.InspectHistoryTurns(messages, resilience.DefaultStalledToolLoopThreshold); i != nil {
		if toolResultsProgressed(callIDs, resultText) {
			res.Findings = append(res.Findings, Finding{
				Signal: SignalStalledLoop, Tool: i.ToolName, Count: i.CallCount,
				Message: "repeated tool call with changing results; not intervening",
				Action:  "warn", Severity: "warning",
			})
		} else {
			res.Intervention = i
			res.Findings = append(res.Findings, Finding{
				Signal: SignalStalledLoop, Tool: i.ToolName, Count: i.CallCount,
				Message: i.Message, Action: "intervene", Severity: "critical",
			})
		}
	}
	for id := range uses {
		if !results[id] {
			res.Findings = append(res.Findings, Finding{
				Signal: SignalMissingResult, Tool: id, Message: "assistant tool call has no matching tool result", Action: "repair_history", Severity: "warning",
			})
		}
	}
	for id := range results {
		if !uses[id] {
			res.Findings = append(res.Findings, Finding{
				Signal: SignalOrphanResult, Tool: id, Message: "tool result has no matching assistant tool call", Action: "repair_history", Severity: "warning",
			})
		}
	}
	return res
}

func toolResultsProgressed(callIDs []string, resultText map[string]string) bool {
	if len(callIDs) < 3 {
		return false
	}
	last := callIDs[len(callIDs)-3:]
	first := ""
	for i, id := range last {
		text := strings.TrimSpace(resultText[id])
		if text == "" {
			return false
		}
		if i == 0 {
			first = text
		} else if text != first {
			return true
		}
	}
	return false
}

func collectToolFlow(messages []map[string]any) (map[string]bool, map[string]bool, []string, map[string]string) {
	uses := map[string]bool{}
	results := map[string]bool{}
	resultText := map[string]string{}
	var callIDs []string
	for _, m := range messages {
		if m == nil {
			continue
		}
		if rawCalls, ok := m["tool_calls"].([]any); ok {
			for _, rc := range rawCalls {
				cm, ok := rc.(map[string]any)
				if !ok {
					continue
				}
				if id, _ := cm["id"].(string); id != "" {
					uses[id] = true
					callIDs = append(callIDs, id)
				}
			}
		}
		if blocks, ok := m["content"].([]any); ok {
			for _, rb := range blocks {
				bm, ok := rb.(map[string]any)
				if !ok {
					continue
				}
				typ, _ := bm["type"].(string)
				switch typ {
				case "tool_use":
					if id, _ := bm["id"].(string); id != "" {
						uses[id] = true
						callIDs = append(callIDs, id)
					}
				case "tool_result":
					if id, _ := bm["tool_use_id"].(string); id != "" {
						results[id] = true
						resultText[id] = contentString(bm["content"])
					}
				}
			}
		}
		if role, _ := m["role"].(string); role == "tool" {
			if id, _ := m["tool_call_id"].(string); id != "" {
				results[id] = true
				resultText[id] = contentString(m["content"])
			}
		}
	}
	return uses, results, callIDs, resultText
}

func contentString(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}

// ClassifyError recognizes tool/client-shape rejections in an upstream error.
// Callers should repair the tool/client shape, not punish the provider account.
func ClassifyError(status int, errText string) (Finding, bool) {
	if status < 400 || status >= 500 || status == 401 || status == 429 {
		return Finding{}, false
	}
	lower := strings.ToLower(errText)
	for _, s := range []string{"invalid tool", "tool schema", "tools schema", "function name", "tool_choice", "tool choice", "malformed tool"} {
		if strings.Contains(lower, s) {
			return Finding{Signal: SignalToolSchema, Message: "upstream rejected tool schema: " + s, Action: "repair_tool_schema", Severity: "warning"}, true
		}
	}
	for _, s := range []string{"unsupported_client", "unsupported client", "client version", "update to the latest", "claude_code_version_too_old", "waf challenge"} {
		if strings.Contains(lower, s) {
			return Finding{Signal: SignalClientShape, Message: "upstream rejected client shape: " + s, Action: "repair_client_shape", Severity: "warning"}, true
		}
	}
	return Finding{}, false
}

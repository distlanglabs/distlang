package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestMCPProtocolAndCurrentSession(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_session_evaluation","arguments":{},"_meta":{"ai.opencode/sessionID":"ses_test"}}}`,
	}, "\n")
	var output bytes.Buffer
	var path string
	err := serveMCP(strings.NewReader(input), &output, func(p string) (json.RawMessage, error) {
		path = p
		return json.RawMessage(`{"ok":true}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/agent-debugger/v1/sessions/ses_test/evaluation" {
		t.Fatalf("path = %q", path)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 responses: %s", output.String())
	}
	for _, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatalf("invalid JSON: %s", line)
		}
	}
	if !strings.Contains(lines[1], `"readOnlyHint":true`) {
		t.Fatal(lines[1])
	}
}

func TestMCPRejectsUnsafeArguments(t *testing.T) {
	for _, input := range []string{
		`{"params":{"name":"get_session","arguments":{"session_id":"../other"}}}`,
		`{"params":{"name":"list_sessions","arguments":{"limit":1000}}}`,
		`{"params":{"name":"list_sessions","arguments":{"url":"https://evil.test"}}}`,
		`{"params":{"name":"delete_session","arguments":{}}}`,
	} {
		var request mcpRequest
		if err := json.Unmarshal([]byte(input), &request); err != nil {
			t.Fatal(err)
		}
		if _, err := mcpToolPath(request); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestMCPToolErrorDoesNotBreakProtocol(t *testing.T) {
	var output bytes.Buffer
	err := serveMCP(strings.NewReader(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`), &output, func(string) (json.RawMessage, error) { return nil, errors.New("not logged in") })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"isError":true`) {
		t.Fatal(output.String())
	}
}

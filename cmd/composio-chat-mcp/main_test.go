package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteChatAppFiles(t *testing.T) {
	dir := t.TempDir()
	files, err := writeChatAppFiles(dir, "user_test", false, "", "")
	if err != nil {
		t.Fatalf("writeChatAppFiles returned error: %v", err)
	}
	if len(files) != 4 {
		t.Fatalf("expected 4 files, got %d: %v", len(files), files)
	}

	route, err := os.ReadFile(filepath.Join(dir, "app", "api", "chat", "route.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(route), `await composio.create("user_test")`) {
		t.Fatalf("route did not contain composio.create with configured user ID:\n%s", route)
	}
	if !strings.Contains(string(route), `await session.tools()`) {
		t.Fatalf("route did not use session.tools():\n%s", route)
	}

	page, err := os.ReadFile(filepath.Join(dir, "app", "page.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "ToolCallDisplay") || !strings.Contains(string(page), "isToolUIPart") {
		t.Fatalf("page did not render tool calls:\n%s", page)
	}
}

func TestWriteChatAppFilesDoesNotOverwriteByDefault(t *testing.T) {
	dir := t.TempDir()
	if _, err := writeChatAppFiles(dir, "user_test", false, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := writeChatAppFiles(dir, "user_test", false, "", ""); err == nil {
		t.Fatal("expected an overwrite error")
	}
}

func TestServeMCPListsTools(t *testing.T) {
	var id json.RawMessage = []byte(`1`)
	input := encodeRequest(jsonrpcRequest{JSONRPC: "2.0", ID: id, Method: "tools/list"})
	var output bytes.Buffer
	if err := serveMCP(bytes.NewReader(input), &output); err != nil {
		t.Fatalf("serveMCP returned error: %v", err)
	}
	payload := output.String()
	if !strings.Contains(payload, "scaffold_composio_chat_app") || !strings.Contains(payload, "start_composio_chat_app") {
		t.Fatalf("tools/list response missing expected tools: %s", payload)
	}
}

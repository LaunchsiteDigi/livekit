package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	serverName    = "composio-chat-app-runner"
	serverVersion = "0.1.0"
)

type jsonrpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonrpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonrpcError   `json:"error,omitempty"`
}

type jsonrpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type scaffoldArgs struct {
	ProjectDir     string `json:"projectDir,omitempty"`
	PackageManager string `json:"packageManager,omitempty"`
	UserID         string `json:"userId,omitempty"`
	RunCreateNext  *bool  `json:"runCreateNext,omitempty"`
	InstallDeps    *bool  `json:"installDeps,omitempty"`
	Overwrite      *bool  `json:"overwrite,omitempty"`
	ComposioAPIKey string `json:"composioApiKey,omitempty"`
	OpenAIAPIKey   string `json:"openaiApiKey,omitempty"`
}

type startArgs struct {
	ProjectDir     string `json:"projectDir,omitempty"`
	PackageManager string `json:"packageManager,omitempty"`
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	LogFile        string `json:"logFile,omitempty"`
}

func main() {
	if err := serveMCP(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
}

func serveMCP(r io.Reader, w io.Writer) error {
	reader := bufio.NewReader(r)
	for {
		payload, err := readMessage(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}

		var req jsonrpcRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			continue
		}
		if len(req.ID) == 0 {
			continue
		}

		resp := handleRequest(req)
		if err := writeMessage(w, resp); err != nil {
			return err
		}
	}
}

func handleRequest(req jsonrpcRequest) jsonrpcResponse {
	resp := jsonrpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    serverName,
				"version": serverVersion,
			},
		}
	case "tools/list":
		resp.Result = map[string]any{"tools": []any{scaffoldToolDefinition(), startToolDefinition()}}
	case "tools/call":
		result, err := callTool(req.Params)
		if err != nil {
			resp.Error = &jsonrpcError{Code: -32000, Message: err.Error()}
			break
		}
		resp.Result = result
	default:
		resp.Error = &jsonrpcError{Code: -32601, Message: "method not found"}
	}
	return resp
}

func scaffoldToolDefinition() map[string]any {
	return map[string]any{
		"name":        "scaffold_composio_chat_app",
		"description": "Create or update a Next.js Composio chat app from the /cookbooks/chat-app tutorial. Optionally runs create-next-app and installs dependencies before writing the backend, UI, tool-call display, and env example files.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectDir":     map[string]any{"type": "string", "description": "Target directory for the Next.js app.", "default": "composio-chat"},
				"packageManager": map[string]any{"type": "string", "enum": []string{"bun", "npm"}, "default": "bun"},
				"userId":         map[string]any{"type": "string", "description": "Composio user ID to pass to composio.create(user_id).", "default": "user_123"},
				"runCreateNext":  map[string]any{"type": "boolean", "description": "Run create-next-app when the target does not contain package.json.", "default": true},
				"installDeps":    map[string]any{"type": "boolean", "description": "Install @composio/core, @composio/vercel, @ai-sdk/openai, ai, and @ai-sdk/react.", "default": true},
				"overwrite":      map[string]any{"type": "boolean", "description": "Overwrite existing cookbook files if present.", "default": false},
				"composioApiKey": map[string]any{"type": "string", "description": "Optional COMPOSIO_API_KEY to write into .env.local."},
				"openaiApiKey":   map[string]any{"type": "string", "description": "Optional OPENAI_API_KEY to write into .env.local."},
			},
		},
	}
}

func startToolDefinition() map[string]any {
	return map[string]any{
		"name":        "start_composio_chat_app",
		"description": "Start the generated Composio chat app dev server in the background and return the PID and log file path.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"projectDir":     map[string]any{"type": "string", "description": "Directory containing the generated Next.js app.", "default": "composio-chat"},
				"packageManager": map[string]any{"type": "string", "enum": []string{"bun", "npm"}, "default": "bun"},
				"host":           map[string]any{"type": "string", "default": "127.0.0.1"},
				"port":           map[string]any{"type": "integer", "default": 3000},
				"logFile":        map[string]any{"type": "string", "description": "File for stdout/stderr. Defaults to <projectDir>/.composio-chat-app.log."},
			},
		},
	}
}

func callTool(params json.RawMessage) (map[string]any, error) {
	var call toolCallParams
	if err := json.Unmarshal(params, &call); err != nil {
		return nil, err
	}
	switch call.Name {
	case "scaffold_composio_chat_app":
		var args scaffoldArgs
		if len(call.Arguments) != 0 {
			if err := json.Unmarshal(call.Arguments, &args); err != nil {
				return nil, err
			}
		}
		return toolText(scaffoldChatApp(context.Background(), args))
	case "start_composio_chat_app":
		var args startArgs
		if len(call.Arguments) != 0 {
			if err := json.Unmarshal(call.Arguments, &args); err != nil {
				return nil, err
			}
		}
		return toolText(startChatApp(args))
	default:
		return nil, fmt.Errorf("unknown tool %q", call.Name)
	}
}

func toolText(text string, err error) (map[string]any, error) {
	if err != nil {
		return map[string]any{
			"isError": true,
			"content": []map[string]string{{"type": "text", "text": err.Error()}},
		}, nil
	}
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}, nil
}

func scaffoldChatApp(ctx context.Context, args scaffoldArgs) (string, error) {
	args = defaultScaffoldArgs(args)
	if err := validatePackageManager(args.PackageManager); err != nil {
		return "", err
	}
	projectDir, err := filepath.Abs(args.ProjectDir)
	if err != nil {
		return "", err
	}

	var log strings.Builder
	if _, err := os.Stat(filepath.Join(projectDir, "package.json")); errors.Is(err, os.ErrNotExist) {
		if !boolDefault(args.RunCreateNext, true) {
			return "", fmt.Errorf("%s does not contain package.json; rerun with runCreateNext=true", projectDir)
		}
		cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if args.PackageManager == "bun" {
			if err := runLogged(cmdCtx, &log, filepath.Dir(projectDir), "bunx", "create-next-app", filepath.Base(projectDir), "--yes"); err != nil {
				return log.String(), err
			}
		} else {
			if err := runLogged(cmdCtx, &log, filepath.Dir(projectDir), "npx", "create-next-app@latest", filepath.Base(projectDir), "--yes"); err != nil {
				return log.String(), err
			}
		}
	} else if err != nil {
		return "", err
	}

	if boolDefault(args.InstallDeps, true) {
		cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		if args.PackageManager == "bun" {
			if err := runLogged(cmdCtx, &log, projectDir, "bun", "add", "@composio/core", "@composio/vercel", "@ai-sdk/openai", "ai", "@ai-sdk/react"); err != nil {
				return log.String(), err
			}
		} else {
			if err := runLogged(cmdCtx, &log, projectDir, "npm", "install", "@composio/core", "@composio/vercel", "@ai-sdk/openai", "ai", "@ai-sdk/react"); err != nil {
				return log.String(), err
			}
		}
	}

	files, err := writeChatAppFiles(projectDir, args.UserID, boolDefault(args.Overwrite, false), args.ComposioAPIKey, args.OpenAIAPIKey)
	if err != nil {
		return log.String(), err
	}

	fmt.Fprintf(&log, "\nComposio chat app is ready in %s\n", projectDir)
	fmt.Fprintf(&log, "Wrote files:\n")
	for _, file := range files {
		fmt.Fprintf(&log, "- %s\n", file)
	}
	fmt.Fprintf(&log, "\nSet COMPOSIO_API_KEY and OPENAI_API_KEY in .env.local, then run the start_composio_chat_app tool or `%s dev`.\n", args.PackageManager)
	return log.String(), nil
}

func defaultScaffoldArgs(args scaffoldArgs) scaffoldArgs {
	if args.ProjectDir == "" {
		args.ProjectDir = "composio-chat"
	}
	if args.PackageManager == "" {
		args.PackageManager = "bun"
	}
	if args.UserID == "" {
		args.UserID = "user_123"
	}
	return args
}

func boolDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func writeChatAppFiles(projectDir, userID string, overwrite bool, composioAPIKey, openAIAPIKey string) ([]string, error) {
	files := map[string]string{
		"app/api/chat/route.ts":          chatRouteTS(userID),
		"components/ToolCallDisplay.tsx": toolCallDisplayTSX(),
		"app/page.tsx":                   pageTSX(),
		".env.local.example":             envExample(),
	}
	if composioAPIKey != "" || openAIAPIKey != "" {
		files[".env.local"] = fmt.Sprintf("COMPOSIO_API_KEY=%s\nOPENAI_API_KEY=%s\n", composioAPIKey, openAIAPIKey)
	}

	written := make([]string, 0, len(files))
	for rel, contents := range files {
		path := filepath.Join(projectDir, filepath.FromSlash(rel))
		if !overwrite {
			if _, err := os.Stat(path); err == nil {
				return nil, fmt.Errorf("%s already exists; rerun with overwrite=true to replace it", path)
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if rel == ".env.local" || rel == ".env.local.example" {
			mode = 0o600
		}
		if err := os.WriteFile(path, []byte(contents), mode); err != nil {
			return nil, err
		}
		written = append(written, rel)
	}
	return written, nil
}

func startChatApp(args startArgs) (string, error) {
	if args.ProjectDir == "" {
		args.ProjectDir = "composio-chat"
	}
	if args.PackageManager == "" {
		args.PackageManager = "bun"
	}
	if args.Host == "" {
		args.Host = "127.0.0.1"
	}
	if args.Port == 0 {
		args.Port = 3000
	}
	if err := validatePackageManager(args.PackageManager); err != nil {
		return "", err
	}
	projectDir, err := filepath.Abs(args.ProjectDir)
	if err != nil {
		return "", err
	}
	if args.LogFile == "" {
		args.LogFile = filepath.Join(projectDir, ".composio-chat-app.log")
	}
	if err := os.MkdirAll(filepath.Dir(args.LogFile), 0o755); err != nil {
		return "", err
	}
	logFile, err := os.OpenFile(args.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}

	cmdName := args.PackageManager
	cmdArgs := []string{"dev", "--hostname", args.Host, "--port", strconv.Itoa(args.Port)}
	if args.PackageManager == "npm" {
		cmdArgs = []string{"run", "dev", "--", "--hostname", args.Host, "--port", strconv.Itoa(args.Port)}
	}
	cmd := exec.Command(cmdName, cmdArgs...)
	cmd.Dir = projectDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return "", err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	_ = logFile.Close()
	return fmt.Sprintf("Started %s dev server at http://%s:%d (pid %d). Logs: %s", serverName, args.Host, args.Port, pid, args.LogFile), nil
}

func validatePackageManager(packageManager string) error {
	switch packageManager {
	case "bun", "npm":
		return nil
	default:
		return fmt.Errorf("unsupported packageManager %q; use bun or npm", packageManager)
	}
}

func runLogged(ctx context.Context, log *strings.Builder, dir, name string, args ...string) error {
	fmt.Fprintf(log, "$ (cd %s && %s %s)\n", dir, name, strings.Join(args, " "))
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	log.Write(output)
	if err != nil {
		return fmt.Errorf("command %s failed: %w", name, err)
	}
	return nil
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	tp := textproto.NewReader(r)
	headers, err := tp.ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	lengthHeader := headers.Get("Content-Length")
	if lengthHeader == "" {
		return nil, errors.New("missing Content-Length header")
	}
	length, err := strconv.Atoi(lengthHeader)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, length)
	_, err = io.ReadFull(r, payload)
	return payload, err
}

func writeMessage(w io.Writer, resp jsonrpcResponse) error {
	payload, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(payload), payload)
	return err
}

func chatRouteTS(userID string) string {
	return fmt.Sprintf(`import { openai } from "@ai-sdk/openai";
import { Composio } from "@composio/core";
import { VercelProvider } from "@composio/vercel";
import {
  convertToModelMessages,
  generateId,
  stepCountIs,
  streamText,
  type UIMessage,
} from "ai";

const composio = new Composio({ provider: new VercelProvider() });

// In production, store session IDs per user in your database.
let sessionId: string | null = null;

export async function POST(req: Request) {
  const { messages }: { messages: UIMessage[] } = await req.json();

  const session = sessionId
    ? await composio.use(sessionId)
    : await composio.create(%q);
  sessionId = session.sessionId;

  const tools = await session.tools();

  const result = streamText({
    model: openai("gpt-5.4"),
    system: "You are a helpful assistant. Use Composio tools to help the user.",
    messages: await convertToModelMessages(messages),
    tools,
    stopWhen: stepCountIs(10),
  });

  return result.toUIMessageStreamResponse({
    originalMessages: messages,
    generateMessageId: () => generateId(),
  });
}
`, userID)
}

func toolCallDisplayTSX() string {
	return `"use client";

import { useState } from "react";

export function ToolCallDisplay({
  toolName,
  input,
  output,
  isLoading,
}: {
  toolName: string;
  input: unknown;
  output?: unknown;
  isLoading: boolean;
}) {
  const [expanded, setExpanded] = useState(false);

  return (
    <div className="my-1">
      <button
        type="button"
        onClick={() => setExpanded(!expanded)}
        className={[
          "inline-flex items-center gap-2 rounded-md border px-3 py-1.5 text-xs transition-colors",
          isLoading
            ? "border-gray-200 bg-gray-50 text-gray-500 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-400"
            : "border-gray-200 bg-gray-50 text-gray-700 hover:bg-gray-100 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-300 dark:hover:bg-gray-800",
        ].join(" ")}
      >
        {isLoading ? (
          <span className="inline-block h-3 w-3 animate-spin rounded-full border border-gray-300 border-t-gray-600 dark:border-gray-600 dark:border-t-gray-300" />
        ) : (
          <span className="text-green-600 dark:text-green-400">✓</span>
        )}
        <code className="font-mono">{toolName}</code>
        {!isLoading && <span className="text-gray-400">{expanded ? "▴" : "▾"}</span>}
      </button>

      {expanded && !isLoading && (
        <pre className="mt-1 ml-1 max-h-40 max-w-full overflow-auto whitespace-pre-wrap break-words rounded-md border border-gray-200 bg-gray-50 p-2 text-xs text-gray-600 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-400">
          {output != null
            ? String(JSON.stringify(output, null, 2))
            : String(JSON.stringify(input, null, 2))}
        </pre>
      )}
    </div>
  );
}
`
}

func pageTSX() string {
	return `"use client";

import { useState } from "react";
import { useChat } from "@ai-sdk/react";
import { DefaultChatTransport, getToolName, isToolUIPart } from "ai";
import { ToolCallDisplay } from "../components/ToolCallDisplay";

export default function Chat() {
  const [input, setInput] = useState("");
  const { messages, sendMessage, status } = useChat({
    transport: new DefaultChatTransport({ api: "/api/chat" }),
  });

  const isLoading = status === "streaming" || status === "submitted";

  return (
    <main className="mx-auto flex min-h-screen max-w-2xl flex-col p-6">
      <h1 className="mb-6 text-2xl font-bold">Composio Chat</h1>

      <section className="mb-6 flex-1 space-y-4">
        {messages.length === 0 && (
          <p className="py-12 text-center text-gray-400">
            Try: &quot;Star the composio repo on GitHub&quot;
          </p>
        )}

        {messages.map((message) => (
          <div key={message.id} className="flex gap-3 rounded-lg border border-gray-200 p-3 dark:border-gray-800">
            <span className="shrink-0 font-semibold">
              {message.role === "user" ? "You:" : "Agent:"}
            </span>
            <div className="min-w-0 flex-1 whitespace-pre-wrap break-words">
              {message.parts.map((part, index) => {
                if (part.type === "text") {
                  return (
                    <span key={index}>
                      {String(part.text)
                        .split(/(https?:\/\/[^\s)]+)/g)
                        .map((segment, segmentIndex) =>
                          segment.match(/^https?:\/\//) ? (
                            <a
                              key={segmentIndex}
                              href={segment}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="text-blue-600 underline"
                            >
                              {segment}
                            </a>
                          ) : (
                            segment
                          ),
                        )}
                    </span>
                  );
                }

                if (isToolUIPart(part)) {
                  return (
                    <ToolCallDisplay
                      key={index}
                      toolName={getToolName(part)}
                      input={"input" in part ? part.input : undefined}
                      output={"output" in part ? part.output : undefined}
                      isLoading={part.state !== "output-available"}
                    />
                  );
                }

                return null;
              })}
            </div>
          </div>
        ))}

        {isLoading && <p className="text-sm text-gray-400">Thinking...</p>}
      </section>

      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (!input.trim()) return;
          sendMessage({ text: input });
          setInput("");
        }}
        className="flex gap-2"
      >
        <input
          value={input}
          onChange={(event) => setInput(event.target.value)}
          placeholder="Ask me anything..."
          disabled={isLoading}
          className="flex-1 rounded-lg border border-gray-300 p-3 disabled:opacity-50"
        />
        <button
          type="submit"
          disabled={isLoading}
          className="rounded-lg bg-white px-6 py-3 font-medium text-black transition-colors hover:bg-gray-200 disabled:opacity-50"
        >
          Send
        </button>
      </form>
    </main>
  );
}
`
}

func envExample() string {
	return "COMPOSIO_API_KEY=your_composio_api_key\nOPENAI_API_KEY=your_openai_api_key\n"
}

func encodeRequest(req jsonrpcRequest) []byte {
	payload, _ := json.Marshal(req)
	var buf bytes.Buffer
	_, _ = fmt.Fprintf(&buf, "Content-Length: %d\r\n\r\n", len(payload))
	buf.Write(payload)
	return buf.Bytes()
}

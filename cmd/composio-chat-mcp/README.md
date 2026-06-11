# Composio Chat App MCP

This command exposes a small [Model Context Protocol](https://modelcontextprotocol.io/) server over stdio for creating and running the Composio `/cookbooks/chat-app` Next.js example.

## Build

```bash
go build ./cmd/composio-chat-mcp
```

## Client configuration

Point an MCP-compatible client at the built binary. For example:

```json
{
  "mcpServers": {
    "composio-chat-app": {
      "command": "/absolute/path/to/composio-chat-mcp"
    }
  }
}
```

## Tools

- `scaffold_composio_chat_app`: runs `create-next-app` when needed, installs `@composio/core`, `@composio/vercel`, `@ai-sdk/openai`, `ai`, and `@ai-sdk/react`, and writes the cookbook backend/UI files.
- `start_composio_chat_app`: starts the generated app's development server in the background and returns the PID, URL, and log file.

The generated app follows the current Composio session pattern: `composio.create(user_id)`, `session.tools()`, and a `VercelProvider` for Vercel AI SDK tool calls.

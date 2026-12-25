// Command tool is a stand-in for a katbyte MCP server, built by the tests of acctest's Binary: it serves one tool over stdio or HTTP, says where
// home is, and refuses anything else.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/katbyte/go-kt/mcp/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoIn struct {
	Say string `json:"say"`
}

type echoOut struct {
	Said string `json:"said"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tool:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "info":
		wd, _ := os.Getwd()
		fmt.Printf("home %s, folder %s, setting %q\n", os.Getenv("HOME"), wd, os.Getenv("TOOL_SETTING"))

		return nil
	case len(args) == 0 || args[0] != "serve":
		return fmt.Errorf("unknown command %v", args)
	}

	o := server.Options{AuthToken: os.Getenv("TOOL_AUTH_TOKEN"), Name: "tool", EnvPrefix: "TOOL"}
	if len(args) == 3 && args[1] == "--listen" {
		o.Listen = args[2]
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "tool", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools()})
	mcp.AddTool(srv, &mcp.Tool{Name: "echo", Description: "says it back"}, func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
		return nil, echoOut{Said: in.Say}, nil
	})

	return server.Run(context.Background(), srv, o)
}

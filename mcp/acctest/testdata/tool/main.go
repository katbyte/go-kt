// Command tool is a stand-in for a katbyte MCP server, built by the tests of acctest's Binary: it serves two tools over stdio or HTTP, says where
// home is, and refuses anything else. With TOOL_END=badly it fails once its client is gone, as no server should.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/google/jsonschema-go/jsonschema"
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
	mcp.AddTool(srv, &mcp.Tool{Name: "ask", Description: "asks the person and says what they answered"}, ask)

	if err := server.Run(context.Background(), srv, o); err != nil {
		return err
	}
	if os.Getenv("TOOL_END") == "badly" {
		return errors.New("ended badly, as asked")
	}

	return nil
}

// ask puts a question to the person at the client and answers what they said. A client on the newest protocol reads the question in the answer
// and calls again with the reply; an older one is asked while the call waits.
func ask(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, echoOut, error) {
	const asked = "go-on"

	question := &mcp.ElicitParams{Message: "go on?", RequestedSchema: &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{}}}
	if _, inAnswers := req.Params.Meta[mcp.MetaKeyProtocolVersion]; inAnswers {
		reply, replied := req.Params.InputResponses[asked].(*mcp.ElicitResult)
		if !replied || reply == nil {
			return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{asked: question}}, echoOut{}, nil
		}

		return nil, echoOut{Said: reply.Action}, nil
	}

	reply, err := req.Session.Elicit(ctx, question)
	if err != nil {
		return nil, echoOut{}, err
	}

	return nil, echoOut{Said: reply.Action}, nil
}

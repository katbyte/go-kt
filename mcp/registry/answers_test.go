package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/katbyte/go-kt/mcp/server"
)

type note struct {
	Title  string `json:"title"`
	Author string `json:"author"`
}

// An answer goes out as the tool made it, its fields in the order declared: the SDK, when it checked each answer, sent them sorted. A nil answer
// goes out as the empty one. What each tool answers is still listed, for a client and a server's tests to check an answer against.
func TestAnswersGoOutAsMade(t *testing.T) {
	t.Parallel()

	r := New(Config{})
	Add(r, Read, &mcp.Tool{Name: "note_get", Description: "gets a note"}, func(context.Context, *mcp.CallToolRequest, any) (*mcp.CallToolResult, note, error) {
		return nil, note{Title: "Zzyzx", Author: "Abe"}, nil
	})
	Add(r, Read, &mcp.Tool{Name: "note_none", Description: "gets no shelf"}, func(context.Context, *mcp.CallToolRequest, any) (*mcp.CallToolResult, *shelfOut, error) {
		return nil, nil, nil
	})
	cs, _ := served(t, r)

	for name, want := range map[string]string{"note_get": `{"title":"Zzyzx","author":"Abe"}`, "note_none": `{"name":"","books":[],"notes":{}}`} {
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %q", name, err, said(res))
		}
		if got := said(res); got != want {
			t.Errorf("%s said %s, want %s", name, got, want)
		}
		if got := res.StructuredContent; !sameJSON(t, got, json.RawMessage(want)) {
			t.Errorf("%s answered %s, want %s", name, mustJSON(t, got), want)
		}
	}

	note, err := jsonschema.For[note](&jsonschema.ForOptions{})
	if err != nil {
		t.Fatal(err)
	}
	shelf, err := jsonschema.For[shelfOut](&jsonschema.ForOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]*jsonschema.Schema{"note_get": note, "note_none": shelf}
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if !sameJSON(t, tool.OutputSchema, want[tool.Name]) {
			t.Errorf("%s is listed as answering %s, want %s", tool.Name, mustJSON(t, tool.OutputSchema), mustJSON(t, want[tool.Name]))
		}
	}
}

// sameJSON reports whether two values are the same as JSON, whatever the order of their fields: a client reads an object into a map.
func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()

	var ra, rb any
	if err := json.Unmarshal(mustJSON(t, a), &ra); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mustJSON(t, b), &rb); err != nil {
		t.Fatal(err)
	}

	return bytes.Equal(mustJSON(t, ra), mustJSON(t, rb))
}

// A description of an answer that nothing could be checked against is refused at the start, or by CheckSchemas for tools built on their first
// call: the SDK, which found it before, is no longer given it.
func TestAFaultyAnswerDescription(t *testing.T) {
	t.Parallel()

	faulty := func(cfg Config) *Registry {
		r := New(cfg)
		says := &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"n": {Type: "integer", Default: json.RawMessage(`"many"`)}}}
		Add(r, Read, &mcp.Tool{Name: "note_bad", Description: "says it answers what it cannot", OutputSchema: says}, func(context.Context, *mcp.CallToolRequest, any) (*mcp.CallToolResult, none, error) {
			return nil, none{}, nil
		})

		return r
	}

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools()})
	if _, err := faulty(Config{}).Register(srv, Selection{EnableWrite: true}); err == nil || !strings.Contains(err.Error(), "note_bad") {
		t.Errorf("registering it = %v, want an error naming it", err)
	}
	if err := faulty(Config{SchemasOnFirstCall: true}).CheckSchemas(); err == nil || !strings.Contains(err.Error(), "note_bad") {
		t.Errorf("checking it = %v, want an error naming it", err)
	}
}

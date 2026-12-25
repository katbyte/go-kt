package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/katbyte/go-kt/mcp/server"
)

type shelfIn struct {
	Name  string   `json:"name"            jsonschema:"the shelf's name"`
	Limit int      `json:"limit,omitempty" jsonschema:"how many to list"`
	Tags  []string `json:"tags,omitempty"`
}

type shelfBook struct {
	Title string `json:"title"`
	Pages int    `json:"pages"`
}

type shelfOut struct {
	Name  string            `json:"name"`
	Books []shelfBook       `json:"books"`
	Notes map[string]string `json:"notes"`
}

// shelves is a registry of tools of every sort a schema is worked out for: typed both ways, taking anything, answering anything, and with a schema
// of the application's own. called counts the calls that reached shelf_get.
func shelves(cfg Config, called *atomic.Int32) *Registry {
	r := New(cfg)
	Add(r, Read, &mcp.Tool{Name: "shelf_get", Description: "gets a shelf"}, func(_ context.Context, _ *mcp.CallToolRequest, in shelfIn) (*mcp.CallToolResult, shelfOut, error) {
		called.Add(1)

		return nil, shelfOut{Name: in.Name + "\u200b", Books: []shelfBook{{Title: "Zzyzx", Pages: 3}}}, nil
	})
	Add(r, Write, &mcp.Tool{Name: "shelf_set", Description: "sets a shelf"}, func(context.Context, *mcp.CallToolRequest, *shelfIn) (*mcp.CallToolResult, *shelfOut, error) {
		return nil, &shelfOut{}, nil
	})
	Add(r, Read, &mcp.Tool{Name: "shelf_list", Description: "lists the shelves"}, func(context.Context, *mcp.CallToolRequest, any) (*mcp.CallToolResult, []shelfOut, error) {
		return nil, nil, nil
	})
	Add(r, Read, &mcp.Tool{Name: "shelf_raw", Description: "a shelf as it comes"}, func(context.Context, *mcp.CallToolRequest, shelfIn) (*mcp.CallToolResult, any, error) {
		return nil, map[string]any{"as": "it comes"}, nil
	})
	Add(r, Read, &mcp.Tool{Name: "shelf_own", Description: "with a schema of its own", InputSchema: &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"n": {Type: "integer"}}}}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, none, error) {
		return nil, none{}, nil
	})

	return r
}

// served serves a registry's every tool, from a server whose tools are fixed, to a client that counts each time it is told the tool list changed.
func served(t *testing.T, r *Registry) (cs *mcp.ClientSession, changes *atomic.Int32) {
	t.Helper()

	return connected(t, fixed(t, r))
}

// fixed is a server whose tools are fixed, with a registry's every tool.
func fixed(t *testing.T, r *Registry) *mcp.Server {
	t.Helper()

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools()})
	if _, err := r.Register(srv, Selection{EnableWrite: true, EnableDelete: true}); err != nil {
		t.Fatal(err)
	}

	return srv
}

// connected is a new client of a server, which counts each time it is told the tool list changed.
func connected(t *testing.T, srv *mcp.Server) (cs *mcp.ClientSession, changes *atomic.Int32) {
	t.Helper()

	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}

	changes = new(atomic.Int32)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, &mcp.ClientOptions{ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) { changes.Add(1) }}).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	return cs, changes
}

// listing is every tool as a client is told of it, one to a line.
func listing(t *testing.T, cs *mcp.ClientSession) string {
	t.Helper()

	var lines []string
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(mustJSON(t, tool)))
	}

	return strings.Join(lines, "\n")
}

// A client is told the same of every tool whether its schemas are built at the start or on its first call, before that call and after it, and is
// never told the list changed.
func TestSchemasOnFirstCallListTheSame(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	atStart, _ := served(t, shelves(Config{}, &called))
	srv := fixed(t, shelves(Config{SchemasOnFirstCall: true}, &called))
	onCall, changes := connected(t, srv)

	want := listing(t, atStart)
	if got := listing(t, onCall); got != want {
		t.Fatalf("listed before any call:\n%s\nwant:\n%s", got, want)
	}

	for _, name := range []string{"shelf_get", "shelf_set", "shelf_list", "shelf_raw", "shelf_own"} {
		if _, err := onCall.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{"name": "one"}}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// the first client keeps the list it was given, so one that has just connected asks
	later, _ := connected(t, srv)
	if got := listing(t, later); got != want {
		t.Errorf("listed after every tool was called:\n%s\nwant:\n%s", got, want)
	}

	// a notice of a changed list is held back a moment before it is sent
	time.Sleep(100 * time.Millisecond)
	if n := changes.Load(); n != 0 {
		t.Errorf("the client was told %d times that the tool list changed", n)
	}
}

// A tool built on its first call answers, refuses and is cleaned as one built at the start, on that call and the next.
func TestSchemasOnFirstCallAnswerTheSame(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	cs, _ := served(t, shelves(Config{SchemasOnFirstCall: true, CleanAnswers: 100}, &called))

	for range 2 {
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_get", Arguments: map[string]any{"name": "top"}})
		if err != nil || res.IsError {
			t.Fatalf("shelf_get: %v %q", err, said(res))
		}
		var out shelfOut
		if err := json.Unmarshal(mustJSON(t, res.StructuredContent), &out); err != nil {
			t.Fatal(err)
		}
		if out.Name != "top" || len(out.Books) != 1 || out.Notes == nil {
			t.Errorf("shelf_get answered %+v, want its name cleaned and its empty map made", out)
		}

		res, err = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_get", Arguments: map[string]any{"colour": "red"}})
		if err != nil || !res.IsError || !strings.Contains(said(res), "shelf_get takes name, limit and tags") {
			t.Errorf("a wrong argument = %v %q, want a refusal naming the arguments", err, said(res))
		}
	}
	if n := called.Load(); n != 2 {
		t.Errorf("shelf_get was reached %d times, want twice: the refused calls stop before it", n)
	}
}

// Many first calls of one tool at once build it once and all get through.
func TestSchemasOnFirstCallAtOnce(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	cs, _ := served(t, shelves(Config{SchemasOnFirstCall: true}, &called))

	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_get", Arguments: map[string]any{"name": "top"}}); err != nil || res.IsError {
				t.Errorf("shelf_get: %v %q", err, said(res))
			}
		})
	}
	wg.Wait()

	if n := called.Load(); n != 40 {
		t.Errorf("shelf_get was reached %d times, want 40", n)
	}
}

// A client of a server whose tools are fixed is told it may keep the tool list for an hour. One of a server that may change them is told no time,
// and a time the server set itself stands.
func TestAFixedToolListCanBeKept(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	own := func(_ context.Context, req mcp.Request, c *mcp.Cacheable) {
		if _, list := req.(*mcp.ListToolsRequest); list {
			c.TTLMs = 5000
		}
	}

	for _, c := range []struct {
		name string
		opts *mcp.ServerOptions
		want int
	}{
		{"fixed tools", &mcp.ServerOptions{Capabilities: server.FixedTools()}, int(time.Hour.Milliseconds())},
		{"tools that may change", nil, 0},
		{"fixed tools and a time of its own", &mcp.ServerOptions{Capabilities: server.FixedTools(), SetCacheable: own}, 5000},
	} {
		srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, c.opts)
		if _, err := shelves(Config{}, &called).Register(srv, Selection{EnableWrite: true}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		cs, _ := connected(t, srv)

		list, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if list.TTLMs != c.want || list.CacheScope != "public" {
			t.Errorf("a server with %s lists its tools to keep %dms as %q, want %dms as public", c.name, list.TTLMs, list.CacheScope, c.want)
		}
	}
}

// Building on first call is refused at the start on a server that promises clients its tool list may change, as each first call would tell them it
// did. The session asked what it promises is gone once it has answered.
func TestSchemasOnFirstCallNeedFixedTools(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	for name, opts := range map[string]*mcp.ServerOptions{"no options": nil, "its own": {Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: true}}}} {
		srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, opts)
		if _, err := shelves(Config{SchemasOnFirstCall: true}, &called).Register(srv, Selection{EnableWrite: true}); err == nil || !strings.Contains(err.Error(), "server.FixedTools()") {
			t.Errorf("a server with %s capabilities = %v, want a refusal naming server.FixedTools()", name, err)
		}
	}

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools()})
	if _, err := shelves(Config{SchemasOnFirstCall: true}, &called).Register(srv, Selection{EnableWrite: true}); err != nil {
		t.Errorf("a server made with server.FixedTools() = %v", err)
	}
	for range srv.Sessions() {
		t.Error("the session that asked is still open")
	}

	// tools built at the start never change the list, so need no such server
	if _, err := shelves(Config{}, &called).Register(mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil), Selection{EnableWrite: true}); err != nil {
		t.Errorf("tools built at the start = %v", err)
	}
}

// A schema that only building faults is found by CheckSchemas; left in, it fails that tool's calls and no other's.
func TestCheckSchemas(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	if err := shelves(Config{SchemasOnFirstCall: true}, &called).CheckSchemas(); err != nil {
		t.Errorf("sound schemas: %v", err)
	}

	var logged atomic.Int32
	r := shelves(Config{SchemasOnFirstCall: true, LogError: func(string, ...any) { logged.Add(1) }}, &called)
	Add(r, Read, &mcp.Tool{Name: "shelf_bad", Description: "has a default that is not what it says", InputSchema: &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"n": {Type: "integer", Default: json.RawMessage(`"many"`)}}}}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, none, error) {
		return nil, none{}, nil
	})

	if err := r.CheckSchemas(); err == nil || !strings.Contains(err.Error(), "shelf_bad") || strings.Contains(err.Error(), "shelf_get") {
		t.Errorf("a faulty schema = %v, want shelf_bad named alone", err)
	}

	cs, _ := served(t, r)
	for range 2 {
		if _, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_bad", Arguments: map[string]any{}}); err == nil || !strings.Contains(err.Error(), "shelf_bad") {
			t.Errorf("calling a tool whose schema cannot be built = %v, want an error naming it", err)
		}
	}
	if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_get", Arguments: map[string]any{"name": "top"}}); err != nil || res.IsError {
		t.Errorf("a sound tool beside it: %v %q", err, said(res))
	}
	if n := logged.Load(); n != 2 {
		t.Errorf("the fault was logged %d times, want once a call", n)
	}
}

// lines is somewhere for a registry's debug lines to go, for a test to read.
type lines struct {
	mu   sync.Mutex
	said []string
}

func (l *lines) add(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.said = append(l.said, fmt.Sprintf(format, args...))
}

func (l *lines) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return strings.Join(l.said, "\n")
}

// To someone looking, a registry says when a tool was built on its first call, once, and what cleaning changed in an answer, each time.
func TestDebugLines(t *testing.T) {
	t.Parallel()

	var called atomic.Int32
	var log lines
	r := shelves(Config{SchemasOnFirstCall: true, CleanAnswers: 20}, &called)
	r.debug = log.add
	cs, _ := served(t, r)

	for _, name := range []string{"top", "a name that runs on well past what an answer is cut to"} {
		if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_get", Arguments: map[string]any{"name": name}}); err != nil || res.IsError {
			t.Fatalf("shelf_get: %v %q", err, said(res))
		}
	}
	// an answer with nothing to clean says nothing
	if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "shelf_set", Arguments: map[string]any{"name": "top"}}); err != nil || res.IsError {
		t.Fatalf("shelf_set: %v %q", err, said(res))
	}

	got := regexp.MustCompile(`took \S+`).ReplaceAllString(log.all(), "took a while")
	want := strings.Join([]string{
		"shelf_get was called for the first time: building its schemas took a while",
		"shelf_get answer, by piece of text: 0 cut short, 1 cleaned of what does not show",
		"shelf_get answer, by piece of text: 1 cut short, 0 cleaned of what does not show",
		"shelf_set was called for the first time: building its schemas took a while",
	}, "\n")
	if got != want {
		t.Errorf("the debug lines were:\n%s\nwant:\n%s", got, want)
	}
}

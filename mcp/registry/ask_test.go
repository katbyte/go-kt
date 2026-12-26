package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/katbyte/go-kt/mcp/server"
)

// madeUpToken is sent as a credential, to see it is never shown.
const madeUpToken = "zzyzx-s3cret" //nolint:gosec // G101: made up for the test

type thingIn struct {
	Name    string `json:"name"`
	Token   string `json:"token,omitempty"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	// Set is free-form, as a settings map is
	Set map[string]any `json:"set,omitempty"`
}

// asked is a server with a tool of each kind and one client of it: the calls that reached each tool, what the client's user was asked, how many
// questions the server sent the client as requests of its own, and how the write line said each call ended.
type asked struct {
	cs    *mcp.ClientSession
	ran   map[string]*atomic.Int32
	sent  atomic.Int64
	mu    sync.Mutex
	asked []string
	ended []string
}

// askingServer serves a tool of each kind under a selection, over the protocol versions given (none is all of them), to a client whose user answers
// every question with say; with no say the client has no way to ask its user.
func askingServer(t *testing.T, cfg Config, sel Selection, versions []string, say string) *asked {
	t.Helper()

	a := &asked{ran: map[string]*atomic.Int32{}}
	cfg.LogWrite = func(_ string, args ...any) {
		a.mu.Lock()
		defer a.mu.Unlock()

		// the write line's own shape: kind, tool, outcome
		a.ended = append(a.ended, fmt.Sprintf("%v %v", args[1], args[2]))
	}
	r := New(cfg)
	for name, kind := range map[string]Kind{"thing_get": Read, "thing_set": Write, "thing_delete": Delete} {
		a.ran[name] = new(atomic.Int32)
		Add(r, kind, &mcp.Tool{Name: name, Description: "Does a thing. And says more about it."}, func(context.Context, *mcp.CallToolRequest, thingIn) (*mcp.CallToolResult, none, error) {
			a.ran[name].Add(1)

			return nil, none{}, nil
		})
	}

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools(), SupportedProtocolVersions: versions})
	if _, err := r.Register(srv, sel); err != nil {
		t.Fatal(err)
	}
	srv.AddSendingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "elicitation/create" {
				a.sent.Add(1)
			}

			return next(ctx, method, req)
		}
	})
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}

	opts := &mcp.ClientOptions{}
	if say != "" {
		opts.ElicitationHandler = func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			a.mu.Lock()
			defer a.mu.Unlock()

			a.asked = append(a.asked, req.Params.Message)

			return &mcp.ElicitResult{Action: say}, nil
		}
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, opts).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	a.cs = cs

	return a
}

// call calls a tool with a name and a token, and gives the words it was refused with, or none when it answered.
func (a *asked) call(t *testing.T, name string) string {
	t.Helper()

	return a.callWith(t, name, map[string]any{"name": "one", "token": madeUpToken})
}

// callWith calls a tool and gives the words it was refused with, or none when it answered.
func (a *asked) callWith(t *testing.T, name string, arguments map[string]any) string {
	t.Helper()

	res, err := a.cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if !res.IsError {
		return ""
	}

	refusal, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s was refused with %T, want text", name, res.Content[0])
	}

	return refusal.Text
}

// With Ask, each call of a write or delete tool waits for the person at the client: a yes runs it, anything else does not, and a client with no
// way to ask is refused. A tool that only reads is never asked about. It is so on the newest protocol, where the question is the call's answer,
// and on an older one, where the server sends the client the question itself.
func TestAskPutsAWriteToThePerson(t *testing.T) {
	t.Parallel()

	for _, versions := range [][]string{nil, {"2025-11-25"}} {
		for _, c := range []struct {
			say     string
			runs    int32
			refused string
			ended   string
		}{
			{"accept", 1, "", outcomeAnswered},
			{"decline", 0, "did not say yes", outcomeDeclined},
			{"cancel", 0, "did not say yes", outcomeDeclined},
			{"", 0, "cannot ask its user", outcomeRefused},
		} {
			a := askingServer(t, Config{}, Selection{EnableWrite: true, EnableDelete: true, Ask: true}, versions, c.say)
			if got := a.cs.InitializeResult().ProtocolVersion; len(versions) > 0 && got != versions[0] {
				t.Fatalf("the client is on %s, want %s", got, versions[0])
			}

			if refused := a.call(t, "thing_get"); refused != "" || a.ran["thing_get"].Load() != 1 || len(a.asked) != 0 {
				t.Errorf("%v, the user says %q: a tool that only reads was refused %q, ran %d times, asked %q", versions, c.say, refused, a.ran["thing_get"].Load(), a.asked)
			}
			for _, name := range []string{"thing_set", "thing_delete"} {
				refused := a.call(t, name)
				if a.ran[name].Load() != c.runs || !strings.Contains(refused, c.refused) || (c.refused == "") != (refused == "") {
					t.Errorf("%v, the user says %q: %s ran %d times and was refused %q; want %d and %q", versions, c.say, name, a.ran[name].Load(), refused, c.runs, c.refused)
				}
			}

			wantAsked := 2
			if c.say == "" {
				wantAsked = 0
			}
			if len(a.asked) != wantAsked {
				t.Fatalf("%v, the user says %q: asked %q, want %d questions", versions, c.say, a.asked, wantAsked)
			}
			// an older client knows nothing of a question in an answer: the server has to send it one
			if wantSent := int64(wantAsked * len(versions)); a.sent.Load() != wantSent {
				t.Errorf("%v, the user says %q: the server sent the client %d questions of its own, want %d", versions, c.say, a.sent.Load(), wantSent)
			}
			if want := []string{"thing_set " + c.ended, "thing_delete " + c.ended}; !slices.Equal(a.ended, want) {
				t.Errorf("%v, the user says %q: the write lines say %q, want %q", versions, c.say, a.ended, want)
			}
		}
	}
}

// The person is told which server asks, by its title if it has one, the tool and what is at stake on the first line, then what it was called
// with, an argument to a line and a credential hidden, then the first sentence of what the tool does. No line is blank: a client may show only
// the first few.
func TestAskSaysWhatIsAsked(t *testing.T) {
	t.Parallel()

	a := askingServer(t, Config{}, Selection{EnableWrite: true, EnableDelete: true, Ask: true}, nil, "accept")
	a.call(t, "thing_set")
	a.call(t, "thing_delete")

	for i, want := range []string{
		"t: run thing_set? It can change or remove what is there.\nname: one\ntoken: (hidden)\nDoes a thing.",
		"t: run thing_delete? It deletes.\nname: one\ntoken: (hidden)\nDoes a thing.",
	} {
		if a.asked[i] != want {
			t.Errorf("asked %q, want %q", a.asked[i], want)
		}
	}

	if _, name, err := saysOfItself(mcp.NewServer(&mcp.Implementation{Name: "t", Title: "The Thing Server", Version: "0"}, nil)); err != nil || name != "The Thing Server" {
		t.Errorf("a server with a title is named %q (%v), want its title", name, err)
	}

	if got := question("", pending{name: "thing_set"}, "", "").Message; got != "Run thing_set?" {
		t.Errorf("a server with no name, a tool that says nothing of itself and a call with no arguments asks %q", got)
	}
}

// A tool has a say over one call before the person is asked: that it is asked about though the server's confirm argument would let it by, that it
// only previews, what is at stake in it, or that it is refused before anyone is asked. A say for a tool that does not exist is refused at the start.
func TestBeforeAsk(t *testing.T) {
	t.Parallel()

	cfg := Config{Confirm: "confirm", BeforeAsk: map[string]func(context.Context, AskedCall) (AskedCall, error){
		"thing_set": func(_ context.Context, call AskedCall) (AskedCall, error) {
			var sent thingIn
			if err := json.Unmarshal(call.Arguments, &sent); err != nil {
				return call, err
			}

			switch sent.Name {
			case "always":
				call.Preview = false
			case "preview":
				call.Preview = true
			case "risk":
				call.Risk = "Only this call does that."
			case "about":
				call.Preview = false
				call.About = map[string]string{"name": "the one <b>meant</b>"}
			case "refuse":
				return call, errors.New("not while deletes are off")
			}

			return call, nil
		},
	}}
	for _, c := range []struct {
		name    string
		confirm bool
		asked   string
		refused string
		runs    int32
	}{
		{"always", false, "It can change or remove what is there.", "", 1},
		{"other", false, "", "", 1},
		{"preview", true, "", "", 1},
		{"risk", true, "Only this call does that.", "", 1},
		{"about", false, "name: about (the one ", "", 1},
		{"refuse", true, "", "not while deletes are off", 0},
	} {
		a := askingServer(t, cfg, Selection{EnableWrite: true, Ask: true}, nil, "accept")

		refused := a.callWith(t, "thing_set", map[string]any{"name": c.name, "confirm": c.confirm})
		if asked := strings.Join(a.asked, ""); (asked != "") != (c.asked != "") || !strings.Contains(asked, c.asked) || !strings.Contains(refused, c.refused) || (refused != "") != (c.refused != "") || a.ran["thing_set"].Load() != c.runs {
			t.Errorf("%s: asked %q, refused %q, ran %d times; want asked %q, refused %q, ran %d times", c.name, asked, refused, a.ran["thing_set"].Load(), c.asked, c.refused, c.runs)
		}
		if c.refused != "" && !slices.Equal(a.ended, []string{"thing_set " + outcomeRefused}) {
			t.Errorf("%s: the write line said %v, want one call refused", c.name, a.ended)
		}
	}

	r := New(Config{BeforeAsk: map[string]func(context.Context, AskedCall) (AskedCall, error){"thing_gone": func(_ context.Context, call AskedCall) (AskedCall, error) { return call, nil }}})
	if _, err := r.Register(mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools()}), Selection{EnableWrite: true}); err == nil || !strings.Contains(err.Error(), "thing_gone") {
		t.Errorf("a say for a tool that does not exist: %v, want it refused by name", err)
	}
}

// A call the tool would not take is refused before anyone is asked, in the words it would be refused in after: an argument the tool does not
// have, one of the wrong kind, and one it needs left out. The tool does not run, and neither does its say.
func TestAskChecksTheArgumentsFirst(t *testing.T) {
	t.Parallel()

	said := 0
	cfg := Config{BeforeAsk: map[string]func(context.Context, AskedCall) (AskedCall, error){"thing_set": func(_ context.Context, call AskedCall) (AskedCall, error) {
		said++

		return call, nil
	}}}
	for name, c := range map[string]struct {
		arguments map[string]any
		refused   string
	}{
		"an argument it does not have":  {map[string]any{"name": "one", "bogus": 1}, "thing_set takes name, token, dry_run, confirm and set"},
		"an argument of the wrong kind": {map[string]any{"name": 7}, `validating "arguments"`},
		"a needed argument left out":    {map[string]any{"token": madeUpToken}, `validating "arguments"`},
	} {
		a := askingServer(t, cfg, Selection{EnableWrite: true, Ask: true}, nil, "accept")

		if refused := a.callWith(t, "thing_set", c.arguments); !strings.Contains(refused, c.refused) || len(a.asked) != 0 || a.ran["thing_set"].Load() != 0 {
			t.Errorf("%s: refused %q, asked %q, ran %d times; want it refused with %q and no one asked", name, refused, a.asked, a.ran["thing_set"].Load(), c.refused)
		}
		if !slices.Equal(a.ended, []string{"thing_set " + outcomeRefused}) {
			t.Errorf("%s: the write line said %v, want one call refused", name, a.ended)
		}
	}
	if said != 0 {
		t.Errorf("the tool's say ran %d times for calls it would not take", said)
	}

	a := askingServer(t, cfg, Selection{EnableWrite: true, Ask: true}, nil, "accept")
	if refused := a.call(t, "thing_set"); refused != "" || len(a.asked) != 1 || a.ran["thing_set"].Load() != 1 {
		t.Errorf("a call it takes: refused %q, asked %d times, ran %d times; want it asked about once and run once", refused, len(a.asked), a.ran["thing_set"].Load())
	}
}

// A free-form argument is shown to the person, who cannot say yes to what they cannot see, a line to each setting and a credential in it still
// hidden by its name. The write line goes on blanking all of it.
func TestAskShowsAFreeFormArgument(t *testing.T) {
	t.Parallel()

	a := askingServer(t, Config{}, Selection{EnableWrite: true, EnableDelete: true, Ask: true}, nil, "accept")
	a.callWith(t, "thing_set", map[string]any{"name": "host", "set": map[string]any{"apiKey": madeUpToken, "port": 8990}})

	if want := "name: host\nset.apiKey: (hidden)\nset.port: 8990\n"; len(a.asked) != 1 || !strings.Contains(a.asked[0], want) {
		t.Errorf("asked %q, want in it %q", a.asked, want)
	}
}

// An argument a server says holds no credential is shown to the person though its name reads as one's, for the one tool it says it of.
func TestAskShowsAnArgumentTheServerShows(t *testing.T) {
	t.Parallel()

	a := askingServer(t, Config{ShownArguments: map[string][]string{"thing_set": {"token"}}}, Selection{EnableWrite: true, EnableDelete: true, Ask: true}, nil, "accept")
	a.callWith(t, "thing_set", map[string]any{"name": "host", "token": "nightly"})
	a.callWith(t, "thing_delete", map[string]any{"name": "host", "token": "nightly"})

	if len(a.asked) != 2 || !strings.Contains(a.asked[0], "name: host\ntoken: nightly\n") || !strings.Contains(a.asked[1], "name: host\ntoken: (hidden)\n") {
		t.Errorf("asked %q, want the token shown for thing_set alone", a.asked)
	}
}

// Arguments are shown by name in order, a map as a line for each thing in it, what was blanked as hidden, a long one cut and a long list ended,
// and what is not named arguments as it came.
func TestCalledWith(t *testing.T) {
	t.Parallel()

	for sent, want := range map[string]string{
		`{"zone":"example.com","ttl":300,"records":["a","b"]}`: "records: [\"a\",\"b\"]\nttl: 300\nzone: example.com",
		`{}`:              "",
		`[1,2]`:           "[1,2]",
		`{"line":"a\nb"}`: "line: a b",
	} {
		if got := calledWith(sent, nil, "", nil); got != want {
			t.Errorf("calledWith(%s) = %q, want %q", sent, got, want)
		}
	}

	if got := calledWith(`{"zone":"example.com","confirm":true}`, nil, "confirm", nil); got != "zone: example.com" {
		t.Errorf("with confirm left out = %q", got)
	}
	if got := calledWith(`{"set":{"b":{"c":1,"d":{}},"a":"REDACTED"},"list":["REDACTED","<b>"],"at":"https://REDACTED@example.com"}`, nil, "", nil); got != "at: https://(hidden)@example.com\nlist: [\"(hidden)\",\"<b>\"]\nset.a: (hidden)\nset.b.c: 1\nset.b.d: {}" {
		t.Errorf("a map within a map and what is hidden = %q", got)
	}
	if got := calledWith(`{"delete_files":true,"movie":"Alien","note":"x"}`, []string{"movie", "delete_files", "unsent"}, "", nil); got != "movie: Alien\ndelete_files: true\nnote: x" {
		t.Errorf("in the order the tool takes them = %q", got)
	}

	about := map[string]string{"ids": "Dune: Part Two (2024),\nDune.Part.Two.2024.2160p", "key": "never shown", "set.owner": "the admin", "unsent": "nothing"}
	if got := calledWith(`{"ids":[4182],"blocklist":true,"key":"REDACTED","set":{"owner":7}}`, []string{"ids"}, "", about); got != "ids: [4182] (Dune: Part Two (2024), Dune.Part.Two.2024.2160p)\nblocklist: true\nkey: (hidden)\nset.owner: 7 (the admin)" {
		t.Errorf("with what the values are = %q", got)
	}

	long := calledWith(`{"a":"`+strings.Repeat("x", 500)+`"}`, nil, "", nil)
	if len([]rune(long)) > askedArgument || !strings.HasSuffix(long, "…") {
		t.Errorf("a long argument is shown as %d characters ending %q", len([]rune(long)), long[len(long)-3:])
	}

	many := map[string]string{}
	for i := range 40 {
		many[fmt.Sprintf("name%02d", i)] = strings.Repeat("y", 100)
	}
	sent, err := json.Marshal(many)
	if err != nil {
		t.Fatal(err)
	}
	if got := calledWith(string(sent), nil, "", nil); len(got) > askedArguments+askedArgument || !strings.HasSuffix(got, "\n…") {
		t.Errorf("a long list of arguments is shown as %d characters ending %q", len(got), got[len(got)-5:])
	}
}

// A call that only shows what it would do is not put to the person: one given the server's dry-run argument, or one of a tool that takes its
// confirm argument and was not given it. The call that is meant is asked about, without the confirm it was sent. A server that names no such
// arguments has every call asked about.
func TestAskLeavesAPreviewAlone(t *testing.T) {
	t.Parallel()

	says := Config{DryRun: "dry_run", Confirm: "confirm"}
	for _, c := range []struct {
		name      string
		cfg       Config
		arguments map[string]any
		asked     bool
	}{
		{"a dry run", says, map[string]any{"name": "one", "dry_run": true, "confirm": true}, false},
		{"no confirm", says, map[string]any{"name": "one"}, false},
		{"confirm said to be false", says, map[string]any{"name": "one", "confirm": false}, false},
		{"confirmed", says, map[string]any{"name": "one", "confirm": true}, true},
		{"confirmed, a dry run said to be false", says, map[string]any{"name": "one", "confirm": true, "dry_run": false}, true},
		{"a dry run on a server that names no such argument", Config{}, map[string]any{"name": "one", "dry_run": true}, true},
		{"no confirm on a server that names no such argument", Config{}, map[string]any{"name": "one"}, true},
	} {
		a := askingServer(t, c.cfg, Selection{EnableWrite: true, EnableDelete: true, Ask: true}, nil, "decline")

		refused := a.callWith(t, "thing_delete", c.arguments)
		if asked := len(a.asked) == 1; asked != c.asked || (refused != "") != c.asked || a.ran["thing_delete"].Load() == 1 == c.asked {
			t.Errorf("%s: asked %q, refused %q, ran %d times; want asked %t", c.name, a.asked, refused, a.ran["thing_delete"].Load(), c.asked)
		}
		if c.asked && c.cfg.Confirm != "" && strings.Contains(a.asked[0], "confirm") {
			t.Errorf("%s: the person was shown the confirm argument: %q", c.name, a.asked[0])
		}
	}
}

// Ask lets in no tool: what is there is what the server was told, and of those every write and delete asks. Ask on a server that only reads is
// refused, as there is nothing to ask about.
func TestAskIsForTheWritesAndDeletesThatAreThere(t *testing.T) {
	t.Parallel()

	every := []string{"thing_delete", "thing_get", "thing_set"}
	for _, c := range []struct {
		name  string
		sel   Selection
		tools []string
		asks  []string
	}{
		{"writing, asking", Selection{EnableWrite: true, Ask: true}, []string{"thing_get", "thing_set"}, []string{"thing_set"}},
		{"writing and deleting, asking", Selection{EnableWrite: true, EnableDelete: true, Ask: true}, every, []string{"thing_delete", "thing_set"}},
		{"writing and deleting", Selection{EnableWrite: true, EnableDelete: true}, every, nil},
		{"read-only", Selection{}, []string{"thing_get"}, nil},
		{"asking, less a tool denied", Selection{EnableWrite: true, EnableDelete: true, Ask: true, Deny: []string{"thing_delete"}}, []string{"thing_get", "thing_set"}, []string{"thing_set"}},
	} {
		r := New(Config{})
		for name, kind := range map[string]Kind{"thing_get": Read, "thing_set": Write, "thing_delete": Delete} {
			Add(r, kind, &mcp.Tool{Name: name, Description: "does a thing"}, func(context.Context, *mcp.CallToolRequest, thingIn) (*mcp.CallToolResult, none, error) {
				return nil, none{}, nil
			})
		}

		if _, err := r.Describe(Selection{Ask: true}); err == nil || !strings.Contains(err.Error(), "nothing to ask about") {
			t.Errorf("asking on a server that only reads: %v, want it refused", err)
		}

		described, err := r.Describe(c.sel)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		tools := make([]string, 0, len(described))
		var asks []string
		for _, d := range described {
			tools = append(tools, d.Name)
			if d.Asks {
				asks = append(asks, d.Name)
			}
		}
		if !slices.Equal(tools, c.tools) || !slices.Equal(asks, c.asks) {
			t.Errorf("%s: tools %v of which %v ask; want %v of which %v", c.name, tools, asks, c.tools, c.asks)
		}
	}
}

// A yes is to one call: sent back with other arguments, or with nothing to say what was asked, it is asked again and the tool does not run.
func TestAYesIsToOneCall(t *testing.T) {
	t.Parallel()

	asks := newAsking(map[string]bool{"thing_set": true}, "t")
	p := pending{name: "thing_set", kind: Write}
	session := sessionThatCanAsk(t)
	yes := mcp.InputResponseMap{askedAs: &mcp.ElicitResult{Action: "accept"}}
	put := func(call *mcp.CallToolParamsRaw) *mcp.CallToolResult {
		// as a call on the newest protocol says of itself: it is the one that carries a question in an answer
		call.Meta = mcp.Meta{mcp.MetaKeyProtocolVersion: "2026-07-28"}
		answer, _ := asks.put(t.Context(), p, session, call, "", "")

		return answer
	}

	first := put(&mcp.CallToolParamsRaw{Name: "thing_set", Arguments: []byte(`{"name":"one"}`)})
	if first == nil || first.InputRequests[askedAs] == nil || first.RequestState == "" {
		t.Fatalf("a call not asked about yet = %+v, want the question", first)
	}
	if again := put(&mcp.CallToolParamsRaw{Name: "thing_set", Arguments: []byte(`{"name":"one"}`), InputResponses: yes, RequestState: first.RequestState}); again != nil {
		t.Errorf("the call that was asked about, sent back with a yes = %+v, want it to go on", again)
	}
	for name, call := range map[string]*mcp.CallToolParamsRaw{
		"other arguments":               {Name: "thing_set", Arguments: []byte(`{"name":"two"}`), InputResponses: yes, RequestState: first.RequestState},
		"nothing to say what was asked": {Name: "thing_set", Arguments: []byte(`{"name":"one"}`), InputResponses: yes},
		"another server's word for it":  {Name: "thing_set", Arguments: []byte(`{"name":"one"}`), InputResponses: yes, RequestState: strings.Repeat("0", len(first.RequestState))},
	} {
		if again := put(call); again == nil || again.InputRequests[askedAs] == nil {
			t.Errorf("a yes sent back with %s = %+v, want the question again", name, again)
		}
	}
}

// Over HTTP the server keeps no session, so it can put the question only in a call's answer: a client on the newest protocol is asked, and one
// on an older protocol is refused and told why, though it can ask.
func TestAskOverHTTP(t *testing.T) {
	t.Parallel()

	for version, want := range map[string]string{"2026-07-28": "", "2025-06-18": "over HTTP it can ask only a client on the protocol from 2026-07-28 or newer"} {
		ran, asked := new(atomic.Int32), new(atomic.Int32)
		r := New(Config{LogWrite: func(string, ...any) {}})
		Add(r, Write, &mcp.Tool{Name: "thing_set", Description: "Sets a thing."}, func(context.Context, *mcp.CallToolRequest, thingIn) (*mcp.CallToolResult, none, error) {
			ran.Add(1)

			return nil, none{}, nil
		})

		srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Capabilities: server.FixedTools(), SupportedProtocolVersions: []string{version}})
		if _, err := r.Register(srv, Selection{EnableWrite: true, Ask: true}); err != nil {
			t.Fatal(err)
		}
		served := httptest.NewServer(server.Handler(srv, server.Options{}))
		t.Cleanup(served.Close)

		client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)

			return &mcp.ElicitResult{Action: "accept"}, nil
		}})
		cs, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: served.URL + server.Path, MaxRetries: -1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cs.Close() })

		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "thing_set", Arguments: map[string]any{"name": "one"}})
		if err != nil {
			t.Fatalf("%s: %v", version, err)
		}

		refusal := ""
		if res.IsError {
			text, isText := res.Content[0].(*mcp.TextContent)
			if !isText {
				t.Fatalf("%s: refused with %T, want text", version, res.Content[0])
			}
			refusal = text.Text
		}
		if want == "" && (refusal != "" || ran.Load() != 1 || asked.Load() != 1) {
			t.Errorf("%s: refused with %q, ran %d times and asked %d, want it asked about once and run", version, refusal, ran.Load(), asked.Load())
		}
		if want != "" && (!strings.Contains(refusal, want) || ran.Load() != 0 || asked.Load() != 0) {
			t.Errorf("%s: refused with %q, ran %d times and asked %d, want it refused with %q in it, unasked and not run", version, refusal, ran.Load(), asked.Load(), want)
		}
	}
}

// sessionThatCanAsk is a server's session with a client that can ask its user.
func sessionThatCanAsk(t *testing.T) *mcp.ServerSession {
	t.Helper()

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return &mcp.ElicitResult{Action: "accept"}, nil
	}}).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	return ss
}

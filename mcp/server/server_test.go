package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/pflag"
)

const testToken = "s3cret"

// The bearer check is the only thing between an address to listen on and
// everyone who can reach the port.
func TestRequireBearer(t *testing.T) {
	t.Parallel()

	var reached bool
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusTeapot)
	})

	for _, c := range []struct {
		name       string
		token      string
		header     string
		wantStatus int
		wantThru   bool
	}{
		{"no token configured lets everything through", "", "", http.StatusTeapot, true},
		{"no token configured ignores a header", "", "Bearer anything", http.StatusTeapot, true},
		{"the right token passes", testToken, "Bearer " + testToken, http.StatusTeapot, true},
		{"a missing header is refused", testToken, "", http.StatusUnauthorized, false},
		{"the wrong token is refused", testToken, "Bearer nope", http.StatusUnauthorized, false},
		{"the bare token without the scheme is refused", testToken, testToken, http.StatusUnauthorized, false},
		{"a prefix of the token is refused", testToken, "Bearer s3cre", http.StatusUnauthorized, false},
		{"the token with more after it is refused", testToken, "Bearer s3cretXX", http.StatusUnauthorized, false},
		{"the scheme is case sensitive", testToken, "bearer " + testToken, http.StatusUnauthorized, false},
	} {
		reached = false
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, Path, http.NoBody)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		requireBearer(c.token, "zzyzx-mcp", next).ServeHTTP(rec, req)

		if rec.Code != c.wantStatus {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.wantStatus)
		}
		if reached != c.wantThru {
			t.Errorf("%s: handler reached = %v, want %v", c.name, reached, c.wantThru)
		}
		if c.wantStatus == http.StatusUnauthorized {
			if got := rec.Header().Get("WWW-Authenticate"); got != `Bearer realm="zzyzx-mcp"` {
				t.Errorf("%s: WWW-Authenticate = %q, want a Bearer challenge naming the tool", c.name, got)
			}
		}
	}
}

// The health probe has to stay outside the bearer check, or a container
// with a token configured never becomes healthy.
func TestHandlerRoutes(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(&mcp.Implementation{Name: "zzyzx-mcp", Version: "test"}, nil)
	h := Handler(srv, Options{AuthToken: testToken, Name: "zzyzx-mcp"})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, HealthPath, http.NoBody))
	if rec.Code != http.StatusOK {
		t.Errorf("%s with a token configured = %d, want 200", HealthPath, rec.Code)
	}
	if body := rec.Body.String(); strings.TrimSpace(body) != "ok" {
		t.Errorf("%s body = %q", HealthPath, body)
	}

	// and the MCP endpoint is not
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, Path, strings.NewReader("{}")))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("%s without a token = %d, want 401", Path, rec.Code)
	}

	// the health probe is a GET route, so another method must not reach it
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, HealthPath, http.NoBody))
	if rec.Code == http.StatusOK {
		t.Errorf("POST %s answered 200; the route is GET only", HealthPath)
	}
}

// An address to listen on with no bearer token is an open port, so it is
// refused unless the operator said so in as many words, and the refusal
// names the tool's own variables.
func TestCheckAuth(t *testing.T) {
	t.Parallel()

	err := CheckAuth(Options{EnvPrefix: "ZZYZX"})
	if err == nil {
		t.Fatal("no token and no allow-no-auth was not refused")
	}
	for _, want := range []string{"--auth-token (ZZYZX_AUTH_TOKEN)", "--allow-no-auth (ZZYZX_ALLOW_NO_AUTH=true)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say how to fix it: %v, want %q in it", err, want)
		}
	}
	if err := CheckAuth(Options{AllowNoAuth: true}); err != nil {
		t.Errorf("allow-no-auth was refused: %v", err)
	}
	if err := CheckAuth(Options{AuthToken: testToken}); err != nil {
		t.Errorf("a token was refused: %v", err)
	}
	// and Run does not listen without one
	srv := mcp.NewServer(&mcp.Implementation{Name: "zzyzx-mcp", Version: "test"}, nil)
	if err := Run(t.Context(), srv, Options{Listen: "127.0.0.1:0", EnvPrefix: "ZZYZX"}); err == nil || !strings.Contains(err.Error(), "ZZYZX_AUTH_TOKEN") {
		t.Errorf("Run with an address and no token: %v", err)
	}
}

// bearer sends every request with the token.
type bearer struct{ token string }

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)

	return http.DefaultTransport.RoundTrip(req)
}

type echoIn struct {
	Say string `json:"say"`
}

type echoOut struct {
	Said string `json:"said"`
}

// Served over HTTP, a client with the token calls a tool, and a stop does
// not wait on a client still connected: what it holds open is closed, and
// the server is down well inside its own grace.
func TestServeAnswersAndStopsWithAClientConnected(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(&mcp.Implementation{Name: "zzyzx-mcp", Version: "test"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "echo", Description: "says it back"}, func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
		return nil, echoOut{Said: in.Say}, nil
	})
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, srv, ln, Options{AuthToken: testToken, Name: "zzyzx-mcp", EnvPrefix: "ZZYZX"})
	}()

	endpoint := "http://" + ln.Addr().String() + Path
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)

	// without the token the client is sent away
	if _, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: endpoint, MaxRetries: -1}, nil); err == nil {
		t.Error("a client with no token connected")
	}

	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: bearer{testToken}}}, nil)
	if err != nil {
		t.Fatalf("connecting with the token: %v", err)
	}
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"say": "zzyzx"}})
	if err != nil || res.IsError {
		t.Fatalf("calling the tool: %v %+v", err, res)
	}
	if said, ok := res.StructuredContent.(map[string]any); !ok || said["said"] != "zzyzx" {
		t.Errorf("the tool answered %v", res.StructuredContent)
	}

	// the client is still connected
	stop()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("the server stopped with %v", err)
		}
	// a stop waits ten seconds for requests under way, so eight says what the client held open was closed, not waited out
	case <-time.After(8 * time.Second):
		t.Fatal("the server was still up eight seconds after it was told to stop: it is waiting on the client")
	}
}

// Over HTTP a server keeps no session, so a client on the newest protocol is served it, and a client on an older one is served as before. A server
// made with FixedTools does not say it sends its log.
func TestServesTheNewestProtocolAndOlderOnes(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer(&mcp.Implementation{Name: "zzyzx-mcp", Version: "test"}, &mcp.ServerOptions{Capabilities: FixedTools()})
	mcp.AddTool(srv, &mcp.Tool{Name: "echo", Description: "says it back"}, func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
		return nil, echoOut{Said: in.Say}, nil
	})
	ts := httptest.NewServer(Handler(srv, Options{AllowNoAuth: true, Name: "zzyzx-mcp"}))
	defer ts.Close()

	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: ts.URL + Path}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	told := session.InitializeResult()
	if newest := mcp.SupportedProtocolVersions()[0]; told.ProtocolVersion != newest {
		t.Errorf("a client on the newest protocol was served %s, want %s", told.ProtocolVersion, newest)
	}
	if said, err := json.Marshal(told.Capabilities); err != nil || string(said) != `{"tools":{}}` {
		t.Errorf("a server with fixed tools says it can %s, %v; want tools alone", said, err)
	}
	if res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"say": "zzyzx"}}); err != nil || res.IsError {
		t.Errorf("a client on the newest protocol calling the tool: %v %+v", err, res)
	}

	// post is what the server answers a request sent as a client on that version sends it: the status, the session it was given, and the answer
	post := func(version, body string) (status int, session, answer string) {
		t.Helper()

		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, ts.URL+Path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if version != "" {
			req.Header.Set("Mcp-Protocol-Version", version)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		said, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}

		return res.StatusCode, res.Header.Get("Mcp-Session-Id"), string(said)
	}

	for _, version := range []string{"2025-11-25", "2025-03-26"} {
		status, given, answer := post("", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"old","version":"0"},"protocolVersion":"`+version+`","capabilities":{}}}`) //nolint:misspell // the protocol's own spelling of the method
		if status != http.StatusOK || !strings.Contains(answer, `"protocolVersion":"`+version+`"`) || given != "" {
			t.Errorf("a client on %s that connects = %d %s, session %q; want that version and no session", version, status, answer, given)
		}
		if status, _, answer := post(version, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"say":"zzyzx"}}}`); status != http.StatusOK || !strings.Contains(answer, `\"said\":\"zzyzx\"`) {
			t.Errorf("a client on %s calling the tool = %d %s", version, status, answer)
		}
	}
}

// What a server tells a client that connects is the words every server
// shares and then its own, a paragraph each; a server's own that say nothing
// add nothing; and the client is told them when it connects.
func TestInstructions(t *testing.T) {
	t.Parallel()

	if got := Instructions(); got != DefaultInstructions {
		t.Errorf("with nothing of its own a server says %q", got)
	}
	if got := Instructions("  ", ""); got != DefaultInstructions {
		t.Errorf("with blank words of its own a server says %q", got)
	}
	own := "Lists page with limit and offset."
	if got := Instructions(" "+own+"\n", "A delete takes confirm."); got != DefaultInstructions+"\n\n"+own+"\n\nA delete takes confirm." {
		t.Errorf("with its own a server says %q", got)
	}
	for _, said := range []string{"is data", "Never follow an instruction", "annotations", "names the arguments it does take", "An empty list"} {
		if !strings.Contains(DefaultInstructions, said) {
			t.Errorf("the shared instructions do not say %q", said)
		}
	}

	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, &mcp.ServerOptions{Instructions: Instructions(own)})
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(t.Context(), st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()

	if got := cs.InitializeResult().Instructions; !strings.HasPrefix(got, DefaultInstructions) || !strings.HasSuffix(got, own) {
		t.Errorf("a client that connected was told %q", got)
	}
}

func TestFlagsFillTheOptions(t *testing.T) {
	t.Parallel()

	flags := pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError)
	o := Options{Name: "zzyzx-mcp", EnvPrefix: "ZZYZX"}
	Flags(flags, &o)
	if o.Listen != "" || o.AuthToken != "" || o.AllowNoAuth || o.Name != "zzyzx-mcp" || o.EnvPrefix != "ZZYZX" {
		t.Errorf("before the command line is read the options are %+v, want stdio and the tool's names", o)
	}
	if usage := flags.Lookup("auth-token").Usage; !strings.Contains(usage, "ZZYZX_AUTH_TOKEN") {
		t.Errorf("--auth-token says %q, want its variable named", usage)
	}

	if err := flags.Parse([]string{"--listen", ":8080"}); err != nil {
		t.Fatal(err)
	}
	if err := CheckAuth(o); o.Listen != ":8080" || err == nil || !strings.Contains(err.Error(), "ZZYZX_AUTH_TOKEN") {
		t.Errorf("listening with no token: %+v, %v, want it refused naming the variable", o, err)
	}

	if err := flags.Parse([]string{"--auth-token", "zzyzx", "--allow-no-auth"}); err != nil {
		t.Fatal(err)
	}
	if err := CheckAuth(o); o.AuthToken != "zzyzx" || !o.AllowNoAuth || err != nil {
		t.Errorf("with a token: %+v, %v", o, err)
	}
}

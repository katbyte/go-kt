package acctest

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/mcp/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// tool is the stand-in server in testdata, built once for these tests.
var tool = &Binary{Root: "../..", Name: "tool", Package: "./mcp/acctest/testdata/tool", Secrets: []string{"", "zzyzx-a-secret-never-written"}}

// impatient is the same program, given a moment to end and no more.
var impatient = &Binary{Root: "../..", Name: "tool", Package: "./mcp/acctest/testdata/tool", RunWait: 500 * time.Millisecond}

func TestMain(m *testing.M) {
	defer tool.Remove()
	defer impatient.Remove()

	m.Run()
}

func TestBinaryRunsInABareEnvironment(t *testing.T) {
	t.Setenv("TOOL_SETTING", "from the shell")

	dir := t.TempDir()
	out, errOut, err := tool.Run(t, dir, BareEnv(t), "info")
	if err != nil || errOut != "" {
		t.Fatalf("info ended %v having written %q to stderr", err, errOut)
	}
	if home, _ := os.UserHomeDir(); strings.Contains(out, "home "+home+",") || !strings.Contains(out, `setting ""`) {
		t.Errorf("info said %q, want a home that is not this one and no setting from the shell", out)
	}
	if resolved, _ := filepath.EvalSymlinks(dir); !strings.Contains(out, "folder "+resolved) {
		t.Errorf("info said %q, want it run in %s", out, resolved)
	}

	if out, _, _ = tool.Run(t, "", BareEnv(t, "TOOL_SETTING=given"), "info"); !strings.Contains(out, `setting "given"`) {
		t.Errorf("info said %q, want the setting the test gave", out)
	}

	out, errOut, err = tool.Run(t, "", BareEnv(t), "nonsense")
	if err == nil || out != "" || !strings.Contains(errOut, "unknown command") {
		t.Errorf("a bad command ended %v having written %q and %q", err, out, errOut)
	}
}

func TestBinaryIsBuiltOnce(t *testing.T) {
	t.Parallel()

	if first, again := tool.Path(t), tool.Path(t); first != again || filepath.Base(first) != "tool" {
		t.Errorf("the program was built at %s and then %s", first, again)
	}
}

func TestBinarySpeaksOverStdio(t *testing.T) {
	t.Parallel()

	session, wrote, wroteErr := tool.Stdio(t, "", BareEnv(t), "serve")

	if got := ToolNamesOf(t, session); !slices.Equal(got, []string{"ask", "echo"}) {
		t.Errorf("the program serves %v", got)
	}
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"say": "zzyzx"}})
	if err != nil || res.IsError {
		t.Fatalf("echo: %v %v", err, res)
	}
	if answer, _ := Answer(res.StructuredContent); answer["said"] != "zzyzx" {
		t.Errorf("echo answered %v", res.StructuredContent)
	}
	if !strings.Contains(wrote.String(), "zzyzx") || wroteErr.String() != "" {
		t.Errorf("the program wrote %q to stdout and %q to stderr, want the answer kept and nothing else said", wrote, wroteErr)
	}
}

func TestBinaryIsAnsweredByAClientWithOptions(t *testing.T) {
	t.Parallel()

	session, _, _ := tool.StdioWith(t, &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		return &mcp.ElicitResult{Action: "decline"}, nil
	}}, "", BareEnv(t), "serve")

	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask"})
	if err != nil || res.IsError {
		t.Fatalf("ask: %v %v", err, Texts(res))
	}
	if answer, _ := Answer(res.StructuredContent); answer["said"] != "decline" {
		t.Errorf("the program was answered %v, want what the client's own options say", res.StructuredContent)
	}
}

func TestBinaryThatEndsBadlyOrNotAtAllIsFoundOut(t *testing.T) {
	t.Parallel()

	// started with its stdin held open and then closed, as a client that goes
	start := func(env []string, args ...string) *exec.Cmd {
		cmd := tool.command(context.WithoutCancel(t.Context()), t, "", env, args...)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := stdin.Close(); err != nil {
			t.Fatal(err)
		}

		return cmd
	}

	if err := tool.ended(start(BareEnv(t), "serve"), stopWait); err != nil {
		t.Errorf("a program that ends when its client goes: %v", err)
	}
	if err := tool.ended(start(BareEnv(t, "TOOL_END=badly"), "serve"), stopWait); err == nil || !strings.Contains(err.Error(), "tool failed once its stdin closed: exit status 1") {
		t.Errorf("a program that fails when its client goes: %v", err)
	}

	// one serving over HTTP does not end with its stdin
	if err := tool.ended(start(BareEnv(t, "TOOL_AUTH_TOKEN=zzyzx"), "serve", "--listen", "127.0.0.1:0"), 500*time.Millisecond); err == nil || !strings.Contains(err.Error(), "tool was still running 500ms after its stdin closed, and was killed") {
		t.Errorf("a program that outlives its client: %v", err)
	}
}

func TestBinaryServesHTTP(t *testing.T) {
	t.Parallel()

	const token = "zzyzx-binary-token" //nolint:gosec // G101: a made-up value for the stand-in, which is no credential of anything real

	base, _, stop := tool.HTTP(t, "", BareEnv(t, "TOOL_AUTH_TOKEN="+token), "serve")
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)

	if _, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: base + server.Path, MaxRetries: -1}, nil); err == nil {
		t.Error("a client with no token connected")
	}

	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: base + server.Path, HTTPClient: &http.Client{Transport: Bearer(token)}}, nil)
	if err != nil {
		t.Fatalf("connecting with the token: %v", err)
	}
	defer func() { _ = session.Close() }()
	if got := ToolNamesOf(t, session); !slices.Equal(got, []string{"ask", "echo"}) {
		t.Errorf("the program serves %v over HTTP", got)
	}

	// asked to stop with a client still connected, it ends cleanly, and is not there after
	if err := stop(10 * time.Second); err != nil {
		t.Errorf("asked to stop, the program ended: %v", err)
	}
	if healthy(t, base) {
		t.Error("the program still answers after it was stopped")
	}
}

func TestBinaryStillRunningIsStoppedAndSaidToBe(t *testing.T) {
	t.Parallel()

	// a server with a token serves until it is stopped, which Run does not wait for
	started := time.Now()
	_, _, err := impatient.Run(t, "", BareEnv(t, "TOOL_AUTH_TOKEN=zzyzx"), "serve", "--listen", "127.0.0.1:0")
	if err == nil || !strings.Contains(err.Error(), "tool was still running after 500ms and was stopped") || time.Since(started) > 30*time.Second {
		t.Errorf("a program that does not end: %v after %s", err, time.Since(started))
	}
}

func TestBinaryThatCannotServeSaysWhy(t *testing.T) {
	t.Parallel()

	// with no token and no leave to serve without one, the stand-in refuses to listen, as every server does
	out, errOut, err := tool.Run(t, "", BareEnv(t), "serve", "--listen", "127.0.0.1:0")
	if err == nil || out != "" || !strings.Contains(errOut, "TOOL_AUTH_TOKEN") {
		t.Errorf("serving with no token ended %v having written %q and %q", err, out, errOut)
	}
}

func TestBinaryThatWritesASecretIsFoundOut(t *testing.T) {
	t.Parallel()

	// the stand-in repeats its setting, so one that is a secret is one written
	out, _, err := tool.Run(t, "", BareEnv(t, "TOOL_SETTING=kept-to-itself"), "info")
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := tool.leak(out); leaked {
		t.Error("a program that wrote none of its secrets was said to have")
	}

	careless := &Binary{Name: "tool", Secrets: []string{"", "kept-to-itself"}}
	if shown, leaked := careless.leak(out); !leaked || strings.Contains(shown, "kept-to-itself") || !strings.Contains(shown, `setting "<the secret>"`) {
		t.Errorf("a program that wrote its secret: found out %t, shown as %q", leaked, shown)
	}
}

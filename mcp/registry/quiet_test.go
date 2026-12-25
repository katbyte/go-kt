package registry

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Memory is handed back once for each quiet spell: after the wait, with no call running, and not again until another call has run.
func TestMemoryIsHandedBackOnceQuiet(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int32
		q := newQuiet(time.Minute)
		q.free = func() { count.Add(1) }
		freed := func() int32 {
			synctest.Wait()

			return count.Load()
		}

		// two calls that overlap: the wait starts when the second ends
		q.started()
		q.started()
		q.ended()
		time.Sleep(2 * time.Minute)
		if freed() != 0 {
			t.Fatalf("handed back %d times with a call still running", freed())
		}
		q.ended()

		// a call before the wait is out starts it again
		time.Sleep(50 * time.Second)
		q.started()
		q.ended()
		time.Sleep(50 * time.Second)
		if freed() != 0 {
			t.Fatalf("handed back %d times, 50 seconds after the last call", freed())
		}

		time.Sleep(11 * time.Second)
		if freed() != 1 {
			t.Fatalf("handed back %d times a minute after the last call, want once", freed())
		}

		// and not again for the same quiet spell
		time.Sleep(time.Hour)
		if freed() != 1 {
			t.Fatalf("handed back %d times in one quiet spell, want once", freed())
		}

		q.started()
		q.ended()
		time.Sleep(61 * time.Second)
		if freed() != 2 {
			t.Fatalf("handed back %d times after a second quiet spell, want twice", freed())
		}
	})
}

// The wait is the server's to set, half a minute unless it says, and less than nothing turns it off.
func TestQuietIsTheServersToSet(t *testing.T) {
	t.Parallel()

	if q := newQuiet(0); q == nil || q.after != DefaultFreeMemoryAfter {
		t.Errorf("no wait set = %+v, want the default", q)
	}
	if q := newQuiet(5 * time.Second); q == nil || q.after != 5*time.Second {
		t.Errorf("a wait of 5 seconds = %+v", q)
	}

	off := newQuiet(-1)
	if off != nil {
		t.Fatalf("a wait below nothing = %+v, want none", off)
	}
	off.started()
	off.ended()
}

// A server no client has asked anything of yet hands back what starting up left.
func TestStartingUpStartsTheWait(t *testing.T) {
	t.Parallel()

	r := New(Config{FreeMemoryAfter: 10 * time.Millisecond})
	freed := make(chan struct{}, 1)
	r.quiet.free = func() {
		select {
		case freed <- struct{}{}:
		default:
		}
	}
	Add(r, Read, &mcp.Tool{Name: "thing_get", Description: "gets a thing"}, func(context.Context, *mcp.CallToolRequest, none) (*mcp.CallToolResult, none, error) {
		return nil, none{}, nil
	})

	if _, err := r.Register(mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil), Selection{EnableWrite: true}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-freed:
	case <-time.After(10 * time.Second):
		t.Fatal("memory was not handed back after starting up and a quiet spell")
	}
}

// A client that connects and lists the tools, and calls none, starts the wait: starting up and listing leave memory to hand back too.
func TestAskingStartsTheWait(t *testing.T) {
	t.Parallel()

	r := New(Config{FreeMemoryAfter: 10 * time.Millisecond})
	freed := make(chan struct{}, 1)
	r.quiet.free = func() {
		select {
		case freed <- struct{}{}:
		default:
		}
	}
	Add(r, Read, &mcp.Tool{Name: "thing_get", Description: "gets a thing"}, func(context.Context, *mcp.CallToolRequest, none) (*mcp.CallToolResult, none, error) {
		return nil, none{}, nil
	})

	cs := connect(t, r, Selection{EnableWrite: true})
	if _, err := cs.ListTools(t.Context(), nil); err != nil {
		t.Fatal(err)
	}

	select {
	case <-freed:
	case <-time.After(10 * time.Second):
		t.Fatal("memory was not handed back after a tool listing and a quiet spell")
	}
}

// A ping asks for nothing and does not start the wait, or a client keeping the line open would have memory handed back over and over.
func TestAPingDoesNotStartTheWait(t *testing.T) {
	t.Parallel()

	q := &quiet{after: time.Hour}
	r := New(Config{FreeMemoryAfter: -1})
	r.quiet = q
	handle := r.calls(nil, nil, nil, nil, 0, nil)(func(context.Context, string, mcp.Request) (mcp.Result, error) { return nil, nil }) //nolint:nilnil // a method with nothing to answer

	if _, err := handle(t.Context(), "ping", nil); err != nil {
		t.Fatal(err)
	}
	if q.timer != nil {
		t.Error("a ping started the wait")
	}

	if _, err := handle(t.Context(), "tools/list", nil); err != nil {
		t.Fatal(err)
	}
	if q.timer == nil {
		t.Error("a tool listing did not start the wait")
	}
	q.timer.Stop()
}

// A tool call through a server starts the wait.
func TestAToolCallStartsTheWait(t *testing.T) {
	t.Parallel()

	r := New(Config{FreeMemoryAfter: 10 * time.Millisecond})
	freed := make(chan struct{}, 1)
	r.quiet.free = func() {
		select {
		case freed <- struct{}{}:
		default:
		}
	}
	Add(r, Read, &mcp.Tool{Name: "thing_get", Description: "gets a thing"}, func(context.Context, *mcp.CallToolRequest, none) (*mcp.CallToolResult, none, error) {
		return nil, none{}, nil
	})

	cs := connect(t, r, Selection{EnableWrite: true})
	if _, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "thing_get", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-freed:
	case <-time.After(10 * time.Second):
		t.Fatal("memory was not handed back after a tool call and a quiet spell")
	}
}

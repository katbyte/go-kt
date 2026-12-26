package settings

import (
	"slices"
	"strings"
	"testing"
)

// plain is a tool that reaches a server which may be plain http, loaded from a command line and an environment.
func plain(t *testing.T, tl *tool, args ...string) (PlainHTTP, error) {
	t.Helper()

	p := PlainHTTP{Server: "Zzyzx", Secret: "the made-up key"}
	PlainHTTPFlags(tl.flags, &p)

	return p, tl.load(t, args...)
}

func TestPlainHTTPIsReadFromEverywhere(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	p, err := plain(t, tl)
	if err != nil || p.Allow || len(p.For) != 0 {
		t.Fatalf("told nothing, plain http is %+v, %v; want it allowed nowhere", p, err)
	}
	if help := tl.flags.Lookup(AllowHTTPFlag).Usage + tl.flags.Lookup(AllowHTTPForFlag).Usage; !strings.Contains(help, "talk to Zzyzx over plain http, which sends the made-up key where") || !strings.Contains(help, "each a url or host:port") {
		t.Errorf("the help says %q", help)
	}

	if p, err = plain(t, newTool(t), "--allow-http-for", "http://zzyzx-nas:7878,zzyzx-other:80", "--allow-http=false"); err != nil || p.Allow || !slices.Equal(p.For, []string{"http://zzyzx-nas:7878", "zzyzx-other:80"}) {
		t.Errorf("from the command line plain http is %+v, %v", p, err)
	}

	tl = newTool(t)
	tl.env["ZZYZX_ALLOW_HTTP"] = "true"
	if p, err = plain(t, tl); err != nil || !p.Allow {
		t.Errorf("from the environment plain http is %+v, %v", p, err)
	}

	tl = newTool(t)
	tl.homeFile(t, "ALLOW_HTTP_FOR=zzyzx-nas:7878, zzyzx-other:80\n")
	if p, err = plain(t, tl); err != nil || !slices.Equal(p.For, []string{"zzyzx-nas:7878", "zzyzx-other:80"}) {
		t.Errorf("from the file plain http is %+v, %v", p, err)
	}
}

func TestPlainHTTPRefusesAChoiceThatContradictsItself(t *testing.T) {
	t.Parallel()

	from := From{Prefix: "ZZYZX"}
	for _, fine := range []PlainHTTP{{}, {Allow: true}, {For: []string{"http://zzyzx-nas:7878", "zzyzx-other:80", "ws://zzyzx-nas:8123", "scgi://zzyzx-nas:5000"}}} {
		if err := fine.Check(from); err != nil {
			t.Errorf("%+v was refused: %v", fine, err)
		}
	}

	err := PlainHTTP{Allow: true, For: []string{"zzyzx-nas:7878"}}.Check(from)
	if err == nil || !strings.Contains(err.Error(), "--allow-http (ZZYZX_ALLOW_HTTP) allows plain http to every server, so --allow-http-for (ZZYZX_ALLOW_HTTP_FOR) beside it narrows nothing") {
		t.Errorf("both given: %v", err)
	}

	for _, secure := range []string{"https://zzyzx-nas:7878", " HTTPS://zzyzx-nas", "wss://zzyzx-nas:8123"} {
		err := PlainHTTP{For: []string{"zzyzx-other:80", secure}}.Check(from)
		if err == nil || !strings.Contains(err.Error(), "--allow-http-for (ZZYZX_ALLOW_HTTP_FOR) lists an address that is not plain http") || strings.Contains(err.Error(), "zzyzx-nas") {
			t.Errorf("%q listed: %v", secure, err)
		}
	}
}

func TestPlainHTTPHintNamesTheServerToAllow(t *testing.T) {
	t.Parallel()

	from := From{Prefix: "ZZYZX"}
	for address, want := range map[string]string{
		"http://zzyzx-nas:7878/base/":            "--allow-http-for zzyzx-nas:7878 (ZZYZX_ALLOW_HTTP_FOR) allows this server alone, or --allow-http (ZZYZX_ALLOW_HTTP=true) any",
		"zzyzx-nas:7878":                         "--allow-http-for zzyzx-nas:7878 (ZZYZX_ALLOW_HTTP_FOR) allows",
		"ws://zzyzx-nas":                         "--allow-http-for zzyzx-nas (ZZYZX_ALLOW_HTTP_FOR) allows",
		"http://zzyzx-me:zzyzx-word@zzyzx-nas:1": "--allow-http-for zzyzx-nas:1 (ZZYZX_ALLOW_HTTP_FOR) allows",
		"":                                       "--allow-http-for with its address (ZZYZX_ALLOW_HTTP_FOR) allows",
		"http://":                                "--allow-http-for with its address (ZZYZX_ALLOW_HTTP_FOR) allows",
	} {
		if got := (PlainHTTP{}).Hint(from, address); !strings.Contains(got, want) || strings.Contains(got, "zzyzx-word") {
			t.Errorf("the hint for %q is %q, want %q in it", address, got, want)
		}
	}
}

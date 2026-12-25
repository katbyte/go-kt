package registry

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestFlagsFillTheSelection(t *testing.T) {
	t.Parallel()

	flags := pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError)
	var sel Selection
	Flags(flags, &sel, "groups of tools: all, core, admin")

	if sel.EnableWrite || sel.EnableDelete || sel.Ask || sel.Toolsets != nil || sel.Allow != nil || sel.Deny != nil {
		t.Errorf("before the command line is read the selection is %+v, want it to only read", sel)
	}
	if err := flags.Parse([]string{"--enable-write", "--enable-delete", "--ask", "--toolsets", "core,admin", "--allow-tools", "item_*", "--deny-tools", "*_delete"}); err != nil {
		t.Fatal(err)
	}
	if !sel.EnableWrite || !sel.EnableDelete || !sel.Ask || !slices.Equal(sel.Toolsets, []string{"core", "admin"}) || !slices.Equal(sel.Allow, []string{"item_*"}) || !slices.Equal(sel.Deny, []string{"*_delete"}) {
		t.Errorf("the selection is %+v", sel)
	}
	if usage := flags.Lookup("toolsets").Usage; usage != "groups of tools: all, core, admin" {
		t.Errorf("--toolsets says %q, want the server's own words", usage)
	}
	if flags.Lookup("read-only") != nil {
		t.Error("--read-only is still a flag: reading is what a server does until --enable-write")
	}
}

func TestCheckRefusesDeletesAndAskingWithWritesOff(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		sel  Selection
		want string
	}{
		"only reading":          {Selection{}, ""},
		"writes":                {Selection{EnableWrite: true}, ""},
		"everything":            {Selection{EnableWrite: true, EnableDelete: true, Ask: true}, ""},
		"deletes with no write": {Selection{EnableDelete: true}, "--enable-delete needs --enable-write (ZZYZX_ENABLE_WRITE=true)"},
		"asking with no write":  {Selection{Ask: true}, "--ask needs --enable-write (ZZYZX_ENABLE_WRITE=true)"},
	} {
		err := c.sel.Check("ZZYZX")
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestDefaultSetsAreUsedOnlyWhenNothingIsAskedFor(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		sel  Selection
		want []string
	}{
		"nothing asked for":   {Selection{}, []string{"core", "audit"}},
		"a set named":         {Selection{Toolsets: []string{"admin"}}, []string{"admin"}},
		"an allow list alone": {Selection{Allow: []string{"item_get"}}, nil},
		"a deny list alone":   {Selection{Deny: []string{"item_*"}}, []string{"core", "audit"}},
		"an empty entry":      {Selection{Toolsets: []string{" "}}, []string{"core", "audit"}},
	} {
		if got := c.sel.WithDefaultSets("core", "audit"); !slices.Equal(got.Toolsets, c.want) || !slices.Equal(got.Allow, c.sel.Allow) {
			t.Errorf("%s: toolsets %v, want %v", name, got.Toolsets, c.want)
		}
	}
}

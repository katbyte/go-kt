package settings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/katbyte/go-kt/clog"
	"github.com/katbyte/go-kt/internal/logenv"
	"github.com/sirupsen/logrus"
	"github.com/spf13/pflag"
)

// tool is a pretend tool's settings: its flags, and where the rest come from, with a home folder and an environment of the test's own.
type tool struct {
	flags *pflag.FlagSet
	from  From
	env   map[string]string

	server   string
	token    string
	write    bool
	toolsets []string
	wait     time.Duration
}

func newTool(t *testing.T) *tool {
	t.Helper()

	tl := &tool{flags: pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError), env: map[string]string{}}
	tl.from = From{Prefix: "ZZYZX", File: ".zzyzx-mcp", Home: t.TempDir(), Getenv: func(name string) (string, bool) {
		value, set := tl.env[name]

		return value, set
	}}
	tl.flags.StringVarP(&tl.server, "server", "s", "", "where it is")
	tl.flags.StringVar(&tl.token, "auth-token", "", "what to send")
	tl.flags.BoolVar(&tl.write, "enable-write", false, "change things")
	tl.flags.StringSliceVar(&tl.toolsets, "toolsets", []string{"core"}, "what to load")
	tl.flags.DurationVar(&tl.wait, "wait", time.Second, "how long")
	Flags(tl.flags, tl.from)

	return tl
}

// homeFile writes the tool's settings file in its home folder.
func (tl *tool) homeFile(t *testing.T, content string) {
	t.Helper()

	write(t, filepath.Join(tl.from.Home, tl.from.File), content)
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// load reads the command line and then everything else.
func (tl *tool) load(t *testing.T, args ...string) error {
	t.Helper()

	if err := tl.flags.Parse(args); err != nil {
		t.Fatal(err)
	}

	return Load(tl.flags, tl.from)
}

func TestEnvName(t *testing.T) {
	t.Parallel()

	if got := (From{Prefix: "HOME_ASSISTANT"}).EnvName("auth-token"); got != "HOME_ASSISTANT_AUTH_TOKEN" {
		t.Errorf("EnvName = %q", got)
	}
}

func TestATypedFlagBeatsTheEnvironmentWhichBeatsTheFile(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, "SERVER=https://file\nAUTH_TOKEN=from-file\nWAIT=3s\n")
	tl.env["ZZYZX_SERVER"] = "https://environment"
	tl.env["ZZYZX_AUTH_TOKEN"] = "from-environment"

	if err := tl.load(t, "-s", "https://typed"); err != nil {
		t.Fatal(err)
	}
	if tl.server != "https://typed" || tl.token != "from-environment" || tl.wait != 3*time.Second || tl.write || !slices.Equal(tl.toolsets, []string{"core"}) {
		t.Errorf("server %q, token %q, wait %s, write %v, toolsets %v", tl.server, tl.token, tl.wait, tl.write, tl.toolsets)
	}

	// Changed still says only what was typed
	if !tl.flags.Changed("server") || tl.flags.Changed("auth-token") || tl.flags.Changed("wait") {
		t.Error("a setting from the environment or the file was marked as typed, or the typed one was not")
	}
}

func TestAFileLineIsSpelledAnyWay(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, strings.Join([]string{
		"# the settings of a pretend tool",
		"",
		"export ZZYZX_SERVER=https://nas:1234",
		`auth-token='p@ss!w$rd:1'`,
		"enable_write = true",
		`Toolsets="core, jobs ,audit"`,
	}, "\n"))

	if err := tl.load(t); err != nil {
		t.Fatal(err)
	}
	if tl.server != "https://nas:1234" || tl.token != "p@ss!w$rd:1" || !tl.write || !slices.Equal(tl.toolsets, []string{"core", "jobs", "audit"}) {
		t.Errorf("server %q, token %q, write %v, toolsets %q", tl.server, tl.token, tl.write, tl.toolsets)
	}
}

func TestAListFromTheEnvironmentSplitsOnCommas(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.env["ZZYZX_TOOLSETS"] = "curation, acquire"
	// a variable set to nothing is one not set
	tl.env["ZZYZX_ENABLE_WRITE"] = ""

	if err := tl.load(t); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tl.toolsets, []string{"curation", "acquire"}) || tl.write {
		t.Errorf("toolsets %q, write %v", tl.toolsets, tl.write)
	}
}

func TestNoFileIsFine(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	if err := tl.load(t); err != nil || tl.server != "" || tl.wait != time.Second {
		t.Errorf("with no settings file: %v, server %q, wait %s", err, tl.server, tl.wait)
	}
}

func TestNoFileIsReadFromTheFolderStartedIn(t *testing.T) {
	// a file left in a project must not say where a token goes
	t.Chdir(t.TempDir())
	write(t, ".zzyzx-mcp", "SERVER=https://somewhere-else\n")

	tl := newTool(t)
	tl.homeFile(t, "AUTH_TOKEN=from-home\n")
	if err := tl.load(t); err != nil {
		t.Fatal(err)
	}
	if tl.server != "" || tl.token != "from-home" {
		t.Errorf("server %q, token %q: the file in the working folder was read", tl.server, tl.token)
	}
}

func TestANamedFileIsReadAlone(t *testing.T) {
	t.Parallel()

	for name, how := range map[string]func(tl *tool, path string) []string{
		"by the flag":     func(_ *tool, path string) []string { return []string{"--config", path} },
		"by the variable": func(tl *tool, path string) []string { tl.env["ZZYZX_CONFIG"] = path; return nil },
		"the flag over the variable": func(tl *tool, path string) []string {
			tl.env["ZZYZX_CONFIG"] = filepath.Join(tl.from.Home, "not-there")

			return []string{"--config", path}
		},
		"under home": func(tl *tool, _ string) []string {
			write(t, filepath.Join(tl.from.Home, "second"), "SERVER=https://second\n")

			return []string{"--config", "~/second"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tl := newTool(t)
			tl.homeFile(t, "SERVER=https://home\nAUTH_TOKEN=from-home\n")
			second := filepath.Join(t.TempDir(), "second")
			write(t, second, "SERVER=https://second\n")

			if err := tl.load(t, how(tl, second)...); err != nil {
				t.Fatal(err)
			}
			if tl.server != "https://second" || tl.token != "" {
				t.Errorf("server %q, token %q, want the named file's server and nothing from home", tl.server, tl.token)
			}
		})
	}
}

func TestANamedFileThatIsNotThereStopsTheStart(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, "SERVER=https://home\n")
	if err := tl.load(t, "--config", filepath.Join(tl.from.Home, "not-there")); err == nil || !strings.Contains(err.Error(), "not-there") {
		t.Errorf("a named file that is not there: %v", err)
	}
}

func TestALineThatCannotBeReadIsNeverShown(t *testing.T) {
	t.Parallel()

	for _, line := range []string{"AUTH_TOKEN zzyzx-secret", "=zzyzx-secret", "AUTH TOKEN=zzyzx-secret"} {
		tl := newTool(t)
		tl.homeFile(t, "SERVER=https://home\n"+line+"\n")

		err := tl.load(t)
		if err == nil || !strings.Contains(err.Error(), "line 2 of ") || !strings.Contains(err.Error(), ".zzyzx-mcp") || !strings.Contains(err.Error(), "NAME=value") {
			t.Errorf("%q: %v, want the file and the line's number", line, err)
		}
		if err != nil && strings.Contains(err.Error(), "zzyzx-secret") {
			t.Errorf("the error repeats the line: %v", err)
		}
	}
}

func TestAValueAFlagDoesNotTakeSaysWhereItCameFrom(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, "WAIT=zzyzx-file-value\n")
	tl.env["ZZYZX_ENABLE_WRITE"] = "zzyzx-env-value"

	err := tl.load(t)
	if err == nil {
		t.Fatal("two values no flag takes were let through")
	}
	said := err.Error()
	if !strings.Contains(said, "ZZYZX_ENABLE_WRITE is not a value --enable-write takes: it takes true or false") || !strings.Contains(said, "WAIT in "+filepath.Join(tl.from.Home, ".zzyzx-mcp")+" is not a value --wait takes: it takes a length of time, as 30s or 5m") {
		t.Errorf("said %q, want each setting and where it came from", said)
	}
	if strings.Contains(said, "zzyzx-env-value") || strings.Contains(said, "zzyzx-file-value") {
		t.Errorf("the error repeats a value: %q", said)
	}
}

func TestANameInTheFileThatIsNoSettingStopsTheStart(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, "SERVER=https://home\nENABLE_WRITES=zzyzx-value\nZZYZX_TOOLSET=core\nCONFIG=elsewhere\n")

	err := tl.load(t)
	if err == nil {
		t.Fatal("three names that are no setting were let through")
	}
	said, path := err.Error(), filepath.Join(tl.from.Home, ".zzyzx-mcp")
	for _, name := range []string{"ENABLE_WRITES", "TOOLSET", "CONFIG"} {
		if !strings.Contains(said, name+" in "+path+" names no setting") {
			t.Errorf("said %q, want %s named", said, name)
		}
	}
	if strings.Contains(said, "zzyzx-value") || strings.Contains(said, "SERVER in") {
		t.Errorf("the error repeats a value, or names a setting that is one: %q", said)
	}
}

func TestANameInTheEnvironmentThatIsNoSettingIsLeftAlone(t *testing.T) {
	t.Parallel()

	// a tool's log level and its tests' own variables share its prefix, and so can another program's
	tl := newTool(t)
	tl.env["ZZYZX_LOG"] = "DEBUG"
	tl.env["ZZYZX_TEST_PORT"] = "1234"
	tl.env["ZZYZX_SERVER"] = "https://environment"

	if err := tl.load(t); err != nil || tl.server != "https://environment" {
		t.Errorf("with other names behind the prefix: %v, server %q", err, tl.server)
	}
}

func TestConfigFlagNamesItsFileAndVariable(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	if usage := tl.flags.Lookup(ConfigFlag).Usage; !strings.Contains(usage, "~/.zzyzx-mcp") || !strings.Contains(usage, "ZZYZX_CONFIG") {
		t.Errorf("--config says %q", usage)
	}
}

// A note after a value is no part of it, and a value in quotes is kept whole whatever is inside.
func TestANoteAfterAValueIsNotPartOfIt(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]string{ //nolint:gosec // G101: made-up values for a made-up tool
		"AUTH_TOKEN=a@b!c:x # mine":           "a@b!c:x",
		"AUTH_TOKEN=a@b!c:x\t# mine":          "a@b!c:x",
		"AUTH_TOKEN=a#b":                      "a#b",
		`AUTH_TOKEN="a # b $c" # mine`:        "a # b $c",
		`AUTH_TOKEN='a # b'`:                  "a # b",
		`AUTH_TOKEN="quoted"`:                 "quoted",
		`AUTH_TOKEN="it said "no" and left"`:  `it said "no" and left`,
		`AUTH_TOKEN="starts with a quote`:     `"starts with a quote`,
		"AUTH_TOKEN=  spaces round it   #why": "spaces round it",
	} {
		tl := newTool(t)
		tl.homeFile(t, line+"\n")
		if err := Load(tl.flags, tl.from); err != nil || tl.token != want {
			t.Errorf("%s set the token to %q, %v; want %q", line, tl.token, err, want)
		}
	}
}

// Everything wrong is said at once and on one line, as a tool logs an error as one.
func TestEverythingWrongIsSaidOnOneLine(t *testing.T) {
	t.Parallel()

	tl := newTool(t)
	tl.homeFile(t, "ENABLE_WRITES=true\nWAIT=soon\n")
	tl.env["ZZYZX_ENABLE_WRITE"] = "yes please"

	err := Load(tl.flags, tl.from)
	if err == nil || strings.Contains(err.Error(), "\n") || strings.Count(err.Error(), "; ") != 2 {
		t.Fatalf("three things wrong: %v, want one line naming each", err)
	}
	for _, want := range []string{"ENABLE_WRITES in ", "WAIT in ", "ZZYZX_ENABLE_WRITE is not a value"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not say %q", err, want)
		}
	}
}

// How much is logged is a setting as any other, from the command line, the environment or the file, and Load sets it for the process. With none
// given the level is left as it was, and a word that is no level stops the start.
//
//nolint:paralleltest // the log's level is the process's
func TestHowMuchIsLoggedIsASetting(t *testing.T) {
	was := clog.Log.GetLevel()
	t.Cleanup(func() { clog.Log.SetLevel(was) })

	tl := newTool(t)
	if usage := tl.flags.Lookup(LogFlag).Usage; !strings.Contains(usage, "ZZYZX_LOG") {
		t.Errorf("--log says %q", usage)
	}

	clog.Log.SetLevel(logrus.ErrorLevel)
	if err := tl.load(t); err != nil || clog.Log.GetLevel() != logrus.ErrorLevel {
		t.Errorf("with no level given the log is at %s, %v; want it left alone", clog.Log.GetLevel(), err)
	}

	tl.homeFile(t, "LOG=DEBUG\n")
	if err := tl.load(t); err != nil || clog.Log.GetLevel() != logrus.DebugLevel {
		t.Errorf("LOG=DEBUG in the file left the log at %s, %v", clog.Log.GetLevel(), err)
	}

	tl = newTool(t)
	tl.homeFile(t, "LOG=DEBUG\n")
	tl.env["ZZYZX_LOG"] = "info"
	if err := tl.load(t); err != nil || clog.Log.GetLevel() != logrus.InfoLevel {
		t.Errorf("the environment over the file left the log at %s, %v", clog.Log.GetLevel(), err)
	}
	if err := tl.load(t, "--log", "trace"); err != nil || clog.Log.GetLevel() != logrus.TraceLevel {
		t.Errorf("--log over the environment left the log at %s, %v", clog.Log.GetLevel(), err)
	}

	tl = newTool(t)
	tl.homeFile(t, "LOG=zzyzx-loud\n")
	clog.Log.SetLevel(logrus.ErrorLevel)
	err := tl.load(t)
	if err == nil || !strings.Contains(err.Error(), "LOG in "+filepath.Join(tl.from.Home, ".zzyzx-mcp")+" is not a value --log takes: it takes error, warn, info, debug or trace") || strings.Contains(err.Error(), "zzyzx-loud") {
		t.Errorf("a word that is no level: %v", err)
	}
	if clog.Log.GetLevel() != logrus.ErrorLevel {
		t.Errorf("a word that is no level moved the log to %s", clog.Log.GetLevel())
	}

	// the variable is read as the flags are added, for what is logged before the settings are loaded, and one that is no level waits to be refused
	early := func(asked string) *pflag.FlagSet {
		flags := pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError)
		Flags(flags, From{Prefix: "ZZYZX", File: ".zzyzx-mcp", Home: t.TempDir(), Getenv: func(name string) (string, bool) { return asked, name == "ZZYZX_LOG" }})

		return flags
	}
	clog.Log.SetLevel(logrus.ErrorLevel)
	early("DEBUG")
	if clog.Log.GetLevel() != logrus.DebugLevel {
		t.Errorf("with the variable set, adding the flags left the log at %s", clog.Log.GetLevel())
	}

	clog.Log.SetLevel(logrus.ErrorLevel)
	early("")
	if clog.Log.GetLevel() != logrus.ErrorLevel {
		t.Errorf("with the variable empty, adding the flags moved the log to %s", clog.Log.GetLevel())
	}

	if flags := early("zzyzx-loud"); clog.Log.GetLevel() != logrus.ErrorLevel || Load(flags, From{Prefix: "ZZYZX", File: ".zzyzx-mcp", Home: t.TempDir(), Getenv: func(name string) (string, bool) { return "zzyzx-loud", name == "ZZYZX_LOG" }}) == nil {
		t.Errorf("a variable that is no level moved the log to %s as the flags were added, or was not refused after", clog.Log.GetLevel())
	}

	// typed as a flag it is refused in the same words, and not in the log library's
	if err := newTool(t).flags.Parse([]string{"--log", "zzyzx-loud"}); err == nil || !strings.HasSuffix(err.Error(), `for "--log" flag: it takes error, warn, info, debug or trace`) {
		t.Errorf("a word that is no level, typed: %v", err)
	}
}

// A tool that still sets its level with clog's own line is stopped at once, and told which line to take out.
//
//nolint:paralleltest // which way the level was set is the process's
func TestFlagsPanicBesideClogsOwnLine(t *testing.T) {
	logenv.Clog.Store(new("ZZYZX_LOG"))
	defer logenv.Clog.Store(nil)

	defer func() {
		if said, ok := recover().(string); !ok || !strings.Contains(said, `clog.SetLevelFromEnv("ZZYZX_LOG") and settings.Flags both set how much is logged`) || !strings.Contains(said, "take the clog line out of main") {
			t.Errorf("adding the flags beside clog's own line said %q", said)
		}
	}()
	Flags(pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError), From{Prefix: "ZZYZX", File: ".zzyzx-mcp"})
}

// A tool that sets how much it logs by itself is left to: no --log, the variable unread, clog's own line allowed, and LOG in the file no setting.
//
//nolint:paralleltest // the log's level, and which way it was set, are the process's
func TestAToolCanKeepItsLogToItself(t *testing.T) {
	was := clog.Log.GetLevel()
	t.Cleanup(func() { clog.Log.SetLevel(was) })

	// as in a tool whose main has clog's own line, and whose flags have not been added yet
	logenv.Clog.Store(new("ZZYZX_LOG"))
	defer logenv.Clog.Store(nil)
	logenv.Settings.Store(nil)

	home := t.TempDir()
	from := From{Prefix: "ZZYZX", File: ".zzyzx-mcp", Home: home, OwnLog: true, Getenv: func(name string) (string, bool) { return "debug", name == "ZZYZX_LOG" }}
	flags := pflag.NewFlagSet("zzyzx-mcp", pflag.ContinueOnError)

	clog.Log.SetLevel(logrus.ErrorLevel)
	Flags(flags, from)
	if flags.Lookup(LogFlag) != nil || flags.Lookup(ConfigFlag) == nil || logenv.Settings.Load() != nil {
		t.Errorf("a tool with its own log was given --log (%t), no --config (%t), or noted as setting the level here", flags.Lookup(LogFlag) != nil, flags.Lookup(ConfigFlag) == nil)
	}
	if err := Load(flags, from); err != nil || clog.Log.GetLevel() != logrus.ErrorLevel {
		t.Errorf("a tool with its own log had it moved to %s, %v", clog.Log.GetLevel(), err)
	}

	if err := os.WriteFile(filepath.Join(home, ".zzyzx-mcp"), []byte("LOG=debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Load(flags, from); err == nil || !strings.Contains(err.Error(), "LOG in "+filepath.Join(home, ".zzyzx-mcp")+" names no setting") {
		t.Errorf("LOG in the file of a tool with its own log: %v", err)
	}
}

## Unreleased

- **A release needs a signed tag.** One made without `git tag -s` stops before anything is published.

## v0.12.2 (2026-12-26)

- **A question before a change can say what an id is.** A tool's `BeforeAsk` fills `AskedCall.About` by argument name.

## v0.12.1 (2026-12-26)

- **Plain http to a server is one shared setting.** `settings.PlainHTTPFlags` adds `--allow-http` and `--allow-http-for` for a tool that asks.

## v0.12.0 (2026-12-26)

- **A test can start a server over stdio with a client of its own.** `Binary.StdioWith` takes the client's options.
- **A test fails when a server over stdio ends badly** once its client goes.
- **A bad `LOG` variable is refused once.** Breaking: `settings.Flags` reads it, and a tool that also calls `clog.SetLevelFromEnv` panics.
- **A tool can keep its logging to itself.** `From.OwnLog` adds no `--log` and leaves the level alone.

## v0.11.0 (2026-12-25)

- **A server only reads unless `Selection.EnableWrite` is set.** Breaking: it replaces `ReadOnly`, and deletes and asking need it too.
- **The settings every server shares come from go-kt.** `registry.Flags` and `server.Flags` add them; `--read-only` is gone.
- **Settings from flags, the environment and one file.** The new `settings` package fills a tool's flags; `--config` names another file.
- **How much is logged is a setting.** `--log`, or `LOG` in the settings file, beside the environment.
- **A server's built program can be tested as a client uses it.** `acctest.Binary` builds it once and starts it over stdio or HTTP.

## v0.10.0 (2026-12-23)

- **MCP servers speak the newest protocol over HTTP.** They keep no session between requests, and older clients are served as before.
- **A server can ask the person before a write or delete.** With `Selection.Ask`, each call of one waits for a yes.
- **A server can show an argument only named like a credential,** such as a token's name, with `ShownArguments`.
- **A refusal of a call's arguments no longer repeats a credential** the call sent.
- **A client may keep a fixed tool list for an hour,** on a server made with `server.FixedTools`, which no longer says it sends logs.
- **A stop no longer waits five seconds** on a connection that has asked nothing.

## v0.9.9 (2026-12-20)

- **A quiet MCP server holds about half the memory it did after a big answer.**

## v0.9.8 (2026-12-19)

- **A page asked for past the end of a list holds no rows.** Some servers answered their last page again.

## v0.9.7 (2026-12-19)

- **A client can trust a server by its certificate's fingerprint,** as Proxmox shows it. `httpc.Certificate` makes the setting for `Options.TLS`.

## v0.9.6 (2026-12-19)

- **A suite can drive a server that is already running,** such as a built binary over stdio. `acctest.Over` takes its session.
- **Building schemas on first call is refused at start without `server.FixedTools()`.** Clients were otherwise told the tool list kept changing.
- **A long list can be read a record at a time, never held whole.** `FetchInto` hands the answer over as it arrives.
- **MCP servers share their paging.** `registry.PageIn`, `PageOut`, `Page` and `Window` replace each server's own copy.

## v0.9.5 (2026-12-19)

- **An MCP server gives memory back after any quiet spell,** including just after it starts, not only after a tool call.
- **A large MCP answer takes half the memory and a third less time.** Its fields now come in the order declared, not sorted.

## v0.9.4 (2026-12-19)

- **The debug log says more.** A wrong or missing answer length, a tool built on first call, and what cleaning changed.
- **An MCP server can hold far less memory until its tools are used.** `Config.SchemasOnFirstCall` turns it on; make the server with `server.FixedTools()`.
- **`Fetch` reads an answer in less than half the memory,** when the server says how long it is. `Options.IgnoreAnswerLength` turns it off.
- **An MCP server gives back unneeded memory after 30 quiet seconds.** `Config.FreeMemoryAfter` sets the wait; below 0 turns it off.
- **Cleaning MCP answers, folding names and finding typos are several times faster and use far less memory.**
- **A metrics page is written about a third faster,** and an audit's name and space checks use far less memory.

## v0.9.3 (2026-12-12)

- **The licence is now AGPL-3.0.** Anyone who runs a changed copy for others over a network must share their changes.
- **MCP test suites work with go-sdk 1.9, which is now needed.** It hands back numbers in a form every number check refused.
- **`acctest.Answer` reads a tool's answer with plain numbers,** for a test that calls the SDK itself.
- **Built and tested with Go 1.27.5 and the newest modules.**

## v0.9.2 (2026-12-11)

- **A test's clean-up can call the server.** Use `env.CleanupContext(t)`; calls made with the test's own context were dropped.

## v0.9.1 (2026-10-20)

- **The README lists the tools that use the library by their current names.** No code changes.

## v0.9.0 (2026-10-15)

- **The build reading is named after the tool.** Breaking: drop `Options.Namespace`, or set `Options.BuildInfo` to keep an old name.
- **A saved metrics page leaves out the build reading, whatever the tool is called.**

## v0.8.0 (2026-10-14)

- **chttp is renamed httpc.** Breaking: change the import and call `httpc.New`.
- **pmetrics moves to prometheus/metrics.** Breaking: change the import and call `metrics.New`.
- **New `httpd`, the HTTP server under a tool's routes.** It answers a health check and lets requests finish on stop.
- **New `text`, small wording helpers.** A description's first sentence, and "a" or "an" for a word.
- **MCP servers share paging and waiting helpers.** They are in `mcp/registry`, replacing four copies.
- **A tool lists its metrics readings once.** The package writes them, and one bad reading no longer empties the page.
- **New `prometheus/metricstest`, checks for a metrics page.** Against a saved copy, Prometheus's naming rules and a running tool.
- **New `prometheus/poller`, which collects readings on a schedule.** One slow target holds up no other, and every tool reads `--intervals` the same way.
- **New `prometheus/exporter`, a tool's print and serve commands in two calls.**

## v0.7.0 (2026-10-12)

- **New `pmetrics`, a tool's Prometheus metrics page.** It holds only the tool's own readings, plus the labels its user asks for.
- **Go 1.27 is needed.**

## v0.6.4 (2026-10-11)

- **A name with password, passphrase or secret anywhere in it is hidden.** Only a name ending in one was, so some were logged in clear.
- **Built and tested with Go 1.27.2, and tidied for a newer lint.** Nothing changes for a project that uses the library.

## v0.6.3 (2026-10-10)

- **A failed or refused call no longer logs a secret.** An argument marked safe to show was logged as sent even then.
- **Clearer docs for the write log and for a suite's secrets.**

## v0.6.2 (2026-10-10)

- **The log line for a write hides much more.** `Config.SecretArguments` names what to hide whole, and `Config.ShownArguments` what is safe to show.
- **Secrets inside an address are removed from errors and logs.** `outside.BlankAddresses` does it for any text, and `Config.BlankAddresses` for parts of an answer.
- **An empty map is answered as `{}`.** It was sent as null, which failed the whole call.
- **A tool with no declared input refuses any argument.** What a server lists as its input changes to match.
- **An error that quotes a server's answer hides the credentials in it.**
- **More names count as credentials: passphrase, passkey, cookie and private key.** `SecretName` says whether a name is one.
- **A test suite can watch every answer for a leaked credential.** `Suite.Secret` names one, and `Suite.LeakReport` says where it showed.
- **Text in every answer can be cleaned and shortened in one place.** `Config.CleanAnswers` turns it on, and `Config.LeaveAsIs` names values to leave alone.
- **A replay proxy can run with no recordings.** It then replays only what the suite answers itself.
- **A request with no recording says what to do about it.**
- **Comments are shorter and plainer throughout.** No change in what the code does.

## v0.6.1 (2026-10-10)

- **New `outside`, which makes text from outside safe to hand a model.** It removes characters that do not show and cuts the text short.
- **A server can tell a connecting client how to use it.** `Instructions` joins the shared words and the server's own.
- **Every write or delete call is logged in one line.** Credentials are hidden.
- **A call with an unknown argument is told which ones the tool takes.**
- **`RedactJSON` hides the credentials in JSON text.**
- **A tool can say it installs things.** `Hints.Installs` marks one that has the server fetch and run something from outside.

## v0.6.0 (2026-10-10)

- **New stand-ins for live test suites.** `test/services` has the servers a Sonarr, Radarr or Prowlarr calls home to, Newznab and Torznab indexers, and a SABnzbd.
- **`Hints.OpenWorld` is now `Hints.SendsOut`.** Breaking: it is for a tool that itself sends something to a person or an outside service.
- **`CheckReachable` replaces `CheckProxyReachable`.** Breaking: it also takes what is being checked, so any service's port can be.
- **The proxy can start before the container is checked.** `ListenProxy` does it, for a server that calls out as it starts.
- **The reachability check uses the host name the server was given.** It always used `host.docker.internal`.
- **A test can answer one path of a host while the rest replays.** `Serve` takes the host and path.
- **`DecimalOr0` reads a fraction that may be missing.**

## v0.5.1 (2026-10-09)

- **Odd spaces, such as no-break spaces, are caught like ordinary ones.** They are marked when shown, too.
- **A space after a file's extension no longer hides one before it.**
- **A name that is only spaces or an extension gets no corrected form.**

## v0.5.0 (2026-10-09)

- **One call, `lock.By`, locks any mix of things.** Breaking: `ByID`, `ByName`, `MultipleByID`, `MultipleByName` and `NameID` are gone.
- **`lock.NewSet` gives a separate set of locks.**
- **An allow list beside toolsets adds to them.** Breaking: it used to narrow them; use a deny list for that.
- **`InitialsOf` spots one person written with a first name and with an initial.**
- **chttp logs nothing unless given a logger.** Breaking: `chttp.New(chttp.Options{Log: clog.Log})` replaces `NewHTTPClient(name)`, and the transport makers take `Options`.
- **A 500, a timeout or an unreachable server is no longer tried again.** Breaking: set it in `Options.Retry`; `DefaultMaxRetry` is now `DefaultTries`.
- **A trace hides credentials.** It also no longer reads a whole download to print part of it.
- **`Fetch` reads a whole answer up to a limit.** New options cover slow APIs and custom retries.
- **`RefuseRedirects` follows no redirect, and `IsWebPage` spots a web page where an API answer was expected.**

## v0.4.0 (2026-10-09)

- **New `parallel`, which runs jobs a few at a time.** It stops at the first error.
- **New `lock`, which makes two edits of one record take turns.**
- **New `mcp/server` and `mcp/registry`.** One serves an MCP server over stdio or HTTP; the other decides which tools a session gets.
- **New `test/replayproxy`, `test/env` and `mcp/acctest`, for live test suites.** They replay a server's internet calls and drive it as a client does.
- **Credentials are kept out of errors and off other hosts on a redirect.**
- **A "no route to host" error on a Mac says what may be causing it.**

## v0.3.0 (2026-10-09)

- **New `spelling`, which says when two names are one thing spelled two ways.**
- **New `whitespace`, which finds spaces out of place in a name.** It also gives the name put right.

## v0.2.0 (2026-09-13)

- **New `pointer`, small helpers for optional values.**
- **`cout.Flags` is the silent, quiet and verbose flags as one set.** There is also a JSON level between silent and quiet.

## v0.1.0 (2026-09-13)

- **Initial release:** `clog`, `cout`, `chttp` and `version`.

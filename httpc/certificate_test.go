package httpc

import (
	"crypto/sha256"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A server is spoken to when its certificate is the one pinned, is in a file of authorities given, or is not checked at all; one that is not is
// refused, saying what it showed. The system's authorities alone know nothing of a server's own certificate.
func TestCertificate(t *testing.T) {
	t.Parallel()

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	t.Cleanup(srv.Close)

	sum := sha256.Sum256(srv.Certificate().Raw)
	pinned := Fingerprint(sum[:])
	other := strings.Repeat("AB:", 31) + "AB"

	authorities := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(authorities, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}

	ask := func(c Certificate) error {
		t.Helper()

		config, err := c.TLS()
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = New(Options{TLS: config}).Fetch(req, 1<<10) //nolint:bodyclose // Fetch hands the body back read and closed

		return err
	}

	for name, c := range map[string]Certificate{"pinned": {Fingerprint: pinned}, "pinned in lower case": {Fingerprint: strings.ToLower(pinned)}, "in a file of authorities": {CAFile: authorities}, "not checked": {SkipCheck: true}} {
		if err := ask(c); err != nil {
			t.Errorf("a server whose certificate is %s = %v, want it spoken to", name, err)
		}
	}

	if err := ask(Certificate{Fingerprint: other}); err == nil || !strings.Contains(err.Error(), pinned) || !strings.Contains(err.Error(), "it is another server") {
		t.Errorf("a server whose certificate is not the one pinned = %v, want a refusal naming what it showed", err)
	}
	if err := ask(Certificate{}); err == nil {
		t.Error("a server's own certificate was trusted by the system's authorities")
	}
}

// What cannot be checked against is refused before anything is sent.
func TestCertificateRefusals(t *testing.T) {
	t.Parallel()

	empty := filepath.Join(t.TempDir(), "empty.pem")
	if err := os.WriteFile(empty, []byte("nothing here"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]Certificate{
		"two ways at once":           {Fingerprint: strings.Repeat("00", 32), SkipCheck: true},
		"a fingerprint cut short":    {Fingerprint: "AB:CD"},
		"a fingerprint not in hex":   {Fingerprint: strings.Repeat("ZZ", 32)},
		"a file with no certificate": {CAFile: empty},
		"a file that is not there":   {CAFile: filepath.Join(t.TempDir(), "missing.pem")},
	} {
		if config, err := c.TLS(); err == nil || config != nil {
			t.Errorf("%s = %v, want it refused", name, err)
		}
	}
}

// A fingerprint is read as a server shows it, with colons or without, and written back the way a server shows it.
func TestFingerprint(t *testing.T) {
	t.Parallel()

	shown := "01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF"
	for _, text := range []string{shown, strings.ToLower(shown), strings.ReplaceAll(shown, ":", ""), " " + shown + " "} {
		b, err := ParseFingerprint(text)
		if err != nil || Fingerprint(b) != shown {
			t.Errorf("ParseFingerprint(%q) = %s (%v), want %s", text, Fingerprint(b), err, shown)
		}
	}
}

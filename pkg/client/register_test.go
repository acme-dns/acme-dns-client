package client

import (
	"encoding/json"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Register can exit the process, so the tests run it in a child copy of the
// test binary.
func TestMain(m *testing.M) {
	if os.Getenv("ADC_TEST_REGISTER_CHILD") == "1" {
		c := NewAcmednsClient(filepath.Join(os.Getenv("ADC_TEST_DIR"), "clientstorage.json"))
		c.Config.Domain = "register-test.invalid"
		c.Config.Server = os.Getenv("ADC_TEST_SERVER")
		// Nothing listens here, so the CNAME and CAA lookups fail quickly.
		c.Config.DNSServer = "127.0.0.1:9"
		c.Config.AllowList = os.Getenv("ADC_TEST_ALLOW")
		NoPrompt = os.Getenv("ADC_TEST_NO_PROMPT") == "1"
		c.Register()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runRegister runs Register in a child process with the given stdin and
// returns its exit code and output.
func runRegister(t *testing.T, server, allow string, noPrompt bool, stdin *os.File) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(),
		"ADC_TEST_REGISTER_CHILD=1",
		"ADC_TEST_DIR="+dir,
		"ADC_TEST_SERVER="+server,
		"ADC_TEST_ALLOW="+allow)
	if noPrompt {
		cmd.Env = append(cmd.Env, "ADC_TEST_NO_PROMPT=1")
	}
	cmd.Stdin = stdin
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("Could not start child: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		code := 0
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatalf("Child failed: %v", err)
		}
		return code, out.String(), dir
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("register did not exit within 30s, output:\n%s", out.String())
	}
	return 0, "", ""
}

func TestRegisterExitsNonZeroOnServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error": "invalid_allowfrom_cidr"}`))
	}))
	defer srv.Close()

	code, out, _ := runRegister(t, srv.URL, "300.1.1.1/32", true, nil)
	if code != 1 {
		t.Fatalf("Expected register to exit 1 on a server error, got %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "invalid_allowfrom_cidr") {
		t.Errorf("Expected the server error in the output, got:\n%s", out)
	}
}

func TestRegisterNoPromptWithOpenStdin(t *testing.T) {
	const fulldomain = "d420c923-bbd7-4056-ab64-c3ca54c9b3cf.auth.example.org"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"username":   "eabcdb41-d89f-4580-826f-3e62e9755ef2",
			"password":   "pbAXVjlIOE01xbut7YnAbkhMQIkcwoHO0ek2j4Q0",
			"fulldomain": fulldomain,
			"subdomain":  "d420c923-bbd7-4056-ab64-c3ca54c9b3cf",
			"allowfrom":  []string{"192.0.2.0/24"},
		})
	}))
	defer srv.Close()

	// stdin is a pipe that stays open and never sends anything, so any read
	// of it would block until the timeout in runRegister.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("Could not create pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	code, out, dir := runRegister(t, srv.URL, "192.0.2.0/24", true, r)
	if code != 0 {
		t.Fatalf("Expected register to exit 0, got %d, output:\n%s", code, out)
	}
	if !strings.Contains(out, "CNAME   "+fulldomain) {
		t.Errorf("Expected the CNAME record to create in the output, got:\n%s", out)
	}
	data, err := ioutil.ReadFile(filepath.Join(dir, "clientstorage.json"))
	if err != nil || !strings.Contains(string(data), fulldomain) {
		t.Errorf("Expected the new account in storage, got [%s], error [%v]", data, err)
	}
}

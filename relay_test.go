package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRelay(t *testing.T) {
	const password = "browser-credential-for-test-only-0001"
	const token = "node-credential-for-test-only-0000001"
	cfg := settings{Hostname: "center.test", Password: password, Nodes: map[string]account{
		"north": {Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(token))), Services: []string{"web", "api"}},
	}}
	file := t.TempDir() + "/center.json"
	hub := &center{online: map[string]*link{}}
	update := func() {
		data, _ := json.Marshal(cfg)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := hub.reload(file); err != nil {
			t.Fatal(err)
		}
	}
	update()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = cfg.Hostname
		hub.ServeHTTP(w, r)
	}))
	defer s.Close()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:"+password))
	check := func(method, path, body, credential string, status int) (string, http.Header) {
		t.Helper()
		req, _ := http.NewRequest(method, s.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", credential)
		req.Header.Set("CF-Access-Jwt-Assertion", "must-not-leak")
		req.Header.Set("X-PC-Management", "must-not-leak")
		req.Header.Set("Cookie", "CF_Authorization=secret; app=hello")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("%s: status %d, wanted %d, error %v", path, resp.StatusCode, status, err)
		}
		return string(b), resp.Header
	}
	check("GET", "/", "", "", 401)
	check("GET", "/healthz", "", "", 200)
	check("GET", "/connect/north", "", "Bearer wrong", 401)
	check("GET", "/connect/south", "", "Bearer "+token, 401)
	check("GET", "/n/north/web/", "", "", 401)
	check("GET", "/n/north/web/", "", auth, 503)
	check("GET", "/n/north/other/", "", auth, 404)

	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("CF-Access-Jwt-Assertion") != "" || r.Header.Get("X-PC-Management") != "" || r.Header.Get("Cookie") != "app=hello" {
			t.Error("private header leak or missing app cookie")
		}
		if r.Header.Get("X-Forwarded-Prefix") != "/n/north/web" || r.Header.Get("X-Forwarded-Host") != "center.test" || r.Header.Get("X-Forwarded-Proto") != "https" {
			t.Error("forwarding headers missing")
		}
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "/login")
			http.SetCookie(w, &http.Cookie{Name: "id", Value: "x", Path: "/", HttpOnly: true})
			w.WriteHeader(302)
			return
		}
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %d", r.Method, r.URL.RequestURI(), len(b))
	}))
	defer web.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			w.Write([]byte("api"))
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		mt, msg, err := ws.Read(r.Context())
		if err == nil {
			err = ws.Write(r.Context(), mt, msg)
		}
		if err != nil {
			t.Error(err)
		}
	}))
	defer api.Close()

	n := nodeConfig{Center: "ws" + strings.TrimPrefix(s.URL, "http"), Name: "north", Token: token,
		Services: map[string]int{"web": web.Listener.Addr().(*net.TCPAddr).Port, "api": api.Listener.Addr().(*net.TCPAddr).Port}}
	if err := n.validate(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- n.connect(ctx, n.handler()) }()
	for {
		hub.mu.RLock()
		online := hub.online["north"] != nil
		hub.mu.RUnlock()
		if online {
			break
		}
		select {
		case err := <-done:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if body, _ := check("GET", "/", "", auth, 200); !strings.Contains(body, `href="/n/north/web/"`) {
		t.Fatal("missing service link")
	}
	// A second agent may retry but must never evict the active connection.
	duplicate, response, err := websocket.Dial(ctx, n.Center+"/connect/north", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if duplicate != nil {
		duplicate.CloseNow()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusConflict {
		t.Fatal("second instance displaced the active node")
	}

	// Apply a new center allowlist while the same node stays connected.
	account := cfg.Nodes["north"]
	account.Services = []string{"web", "reports"}
	cfg.Nodes["north"] = account
	update()
	check("GET", "/n/north/api/", "", auth, 404)
	check("GET", "/n/north/reports/", "", auth, 503)
	if body, _ := check("GET", "/", "", auth, 200); !strings.Contains(body, "missing on PC") || !strings.Contains(body, "needs center approval") {
		t.Fatal("missing service diagnostics")
	}
	account.Services = []string{"web", "api"}
	cfg.Nodes["north"] = account
	update()
	data := strings.Repeat("a", 1<<20)
	if body, _ := check("POST", "/n/north/web/a%2Fb?q=123", data, auth, 200); body != "POST /a%2Fb?q=123 "+strconv.Itoa(len(data)) {
		t.Fatalf("unexpected POST result %q", body)
	}
	if body, _ := check("GET", "/n/north/api/", "", auth, 200); body != "api" {
		t.Fatalf("wrong app %q", body)
	}
	_, h := check("GET", "/n/north/web/redirect", "", auth, 302)
	if h.Get("Location") != "/n/north/web/login" || !strings.Contains(h.Get("Set-Cookie"), "Path=/n/north/web/") {
		t.Fatalf("bad redirect or cookie path %v", h)
	}
	ws, _, err := websocket.Dial(ctx, n.Center+"/n/north/api/ws", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {auth}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := ws.Write(ctx, websocket.MessageText, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := ws.Read(ctx); err != nil || string(msg) != "hello" {
		t.Fatalf("ws: %q %v", msg, err)
	}
	ws.CloseNow()
	delete(cfg.Nodes, "north")
	update()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("revocation did not disconnect node")
	}
	check("GET", "/n/north/web/", "", auth, 404)
}

func TestNodeRestrictions(t *testing.T) {
	n := nodeConfig{Center: "wss://center.test", Name: "north", Token: strings.Repeat("t", 32), Services: map[string]int{"app": 8080}}
	for _, target := range []string{"ws://example.test", "wss://center.test/other", "https://center.test", "wss://user@center.test"} {
		bad := n
		bad.Center = target
		if bad.validate() == nil {
			t.Errorf("accepted %q", target)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "other"
	rec := httptest.NewRecorder()
	n.handler().ServeHTTP(rec, r)
	if rec.Code != 404 {
		t.Fatal("unexpected app allowed")
	}
	n.Services["app"] = 87889
	if n.validate() == nil {
		t.Error("accepted invalid port")
	}
}

func TestServiceListReplacement(t *testing.T) {
	path := t.TempDir() + "/node.json"
	original := `{"center":"wss://center.test","name":"office","token":"test-only-example-credential-for-local-testing","services":{"app":80},"extra":true}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for _, spec := range [][]string{nil, {"app=1", "app=2"}, {"app=65536"}, {"app=0"}, {"_bad=80"}, {"missing-port"}} {
		if setServices(path, spec) == nil {
			t.Fatal("invalid services accepted", spec)
		}
		b, err := os.ReadFile(path)
		if err != nil || string(b) != original {
			t.Fatal("changed original file after a failure")
		}
	}
	if err := setServices(path, []string{"web=3000", "api=8080"}); err != nil {
		t.Fatal(err)
	}
	var cfg nodeConfig
	if err := readConfig(path, &cfg); err != nil || cfg.Token != "test-only-example-credential-for-local-testing" || cfg.Name != "office" || cfg.Center != "wss://center.test" || len(cfg.Services) != 2 || cfg.Services["web"] != 3000 || cfg.Services["api"] != 8080 {
		t.Fatal("incorrect configuration")
	}
	var extras map[string]any
	if err := readConfig(path, &extras); err != nil || extras["extra"] != true {
		t.Fatal("discarded extra fields")
	}
}

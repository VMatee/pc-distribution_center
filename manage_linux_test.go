package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebAdministration(t *testing.T) {
	dir := t.TempDir()
	cfg := settings{Hostname: "center.test", Password: randomSecret(), ManagementKey: randomSecret(), Registry: filepath.Join(dir, "nodes.json")}
	hub := &center{file: filepath.Join(dir, "center.json"), online: make(map[string]*link)}
	seed := func(path string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	seed(hub.file, cfg)
	seed(cfg.Registry, map[string]account{})
	seed(filepath.Join(dir, ".lock"), nil)
	reload := func() {
		if err := hub.reload(hub.file); err != nil {
			t.Fatal(err)
		}
	}
	reload()
	const origin = "https://center.test"
	const create = `{"action":"create","name":"office","services":[{"name":"web","port":3000},{"name":"api","port":8080}]}`
	call := func(method, body, site, key, pass string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/_center/manage", strings.NewReader(body))
		r.SetBasicAuth("admin", pass)
		r.Header.Set("Origin", site)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-PC-Management", key)
		rec := httptest.NewRecorder()
		hub.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("status %d, want %d", rec.Code, want)
		}
		if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("caching enabled")
		}
		return rec.Body.String()
	}
	post := func(body string, want int) string {
		t.Helper()
		return call("POST", body, origin, cfg.ManagementKey, cfg.Password, want)
	}
	call("GET", create, origin, cfg.ManagementKey, cfg.Password, 405)
	call("POST", create, origin, cfg.ManagementKey, "", 401)
	call("POST", create, origin, "", cfg.Password, 403)
	call("POST", create, "https://other.test", cfg.ManagementKey, cfg.Password, 403)
	call("POST", create, "", cfg.ManagementKey, cfg.Password, 403)
	post(create+create, 400)
	post(strings.Replace(create, "3000", "65536", 1), 400)
	post(strings.Replace(create, "api", "web", 1), 400)
	post(strings.Replace(create, "office", "../office", 1), 400)
	post(strings.Replace(create, "office", strings.Repeat("n", 70000), 1), 400)
	var issued nodeConfig
	if err := json.Unmarshal([]byte(post(create, 200)), &issued); err != nil || issued.validate() != nil || issued.Services["api"] != 8080 || issued.Center != "wss://center.test" {
		t.Fatal("invalid node file")
	}
	post(create, 409)
	oldTag := hub.listTag
	noChange := httptest.NewRecorder()
	hub.dashboard(noChange, true, oldTag)
	if noChange.Code != 204 || noChange.Body.Len() != 0 {
		t.Fatal("unchanged list unnecessarily rendered")
	}
	reload()
	old := hub.cfg.Nodes["office"]
	// Simulate a CLI change on disk while the browser has the old snapshot.
	seed(cfg.Registry, map[string]account{"office": old, "second": old})
	edit := `{"action":"edit","name":"office","original":"office","revision":"` + revision(old) + `","services":[{"name":"api"}]}`
	post(edit, 204)
	if hub.listTag == oldTag {
		t.Fatal("missed registry update")
	}
	post(edit, 409)
	now := hub.cfg.Nodes["office"]
	if len(hub.cfg.Nodes) != 2 || now.Hash != old.Hash || now.Ports["api"] != 8080 || len(now.Services) != 1 {
		t.Fatal("edit lost data")
	}
	replace := `{"action":"replace","name":"newname","original":"office","revision":"` + revision(now) + `","services":[{"name":"shop","port":8100}]}`
	post(strings.Replace(replace, "newname", "second", 1), 409)
	var next nodeConfig
	if err := json.Unmarshal([]byte(post(replace, 200)), &next); err != nil || next.Token == issued.Token || next.Name != "newname" || next.Services["shop"] != 8100 {
		t.Fatal("incorrect replacement")
	}
	reload()
	if _, ok := hub.cfg.Nodes["office"]; ok {
		t.Fatal("old PC still exists")
	}
	result := httptest.NewRecorder()
	hub.dashboard(result, false, "")
	for _, s := range []string{issued.Token, next.Token, cfg.Password, cfg.ManagementKey, old.Hash, hub.cfg.Nodes["newname"].Hash} {
		if strings.Contains(result.Body.String(), s) {
			t.Fatal("private data in HTML")
		}
	}
	stored, err := os.ReadFile(cfg.Registry)
	if err != nil || strings.Contains(string(stored), next.Token) || strings.Contains(string(stored), cfg.ManagementKey) {
		t.Fatal("unhashed token or private key in registry")
	}
	remove := `{"action":"remove","original":"newname","revision":"` + revision(hub.cfg.Nodes["newname"]) + `"}`
	post(remove, http.StatusNoContent)
	post(remove, 409)
	reload()
	if len(hub.cfg.Nodes) != 1 || hub.cfg.Nodes["second"].Hash == "" {
		t.Fatal("unexpected registry after removal")
	}
}

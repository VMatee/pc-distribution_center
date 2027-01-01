package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"pc-center/internal/release"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

type account struct {
	Hash     string         `json:"token_sha256"`
	Services []string       `json:"services"`
	Ports    map[string]int `json:"ports,omitempty"`
}
type settings struct {
	PasswordFile  string `json:"password_file,omitempty"`
	KeyFile       string `json:"management_key_file,omitempty"`
	login         *loginCache
	Hostname      string             `json:"hostname"`
	Registry      string             `json:"registry,omitempty"`
	ManagementKey string             `json:"management_key,omitempty"`
	Password      string             `json:"password"`
	Nodes         map[string]account `json:"nodes"`
}
type link struct {
	duplicate atomic.Bool
	session   *yamux.Session
	version   string
	services  []string
	transport *http.Transport
}
type center struct {
	file    string
	changes sync.Mutex
	mu      sync.RWMutex
	cfg     settings
	online  map[string]*link
	listTag string
}

func (c *center) reload(file string) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	var next settings
	if err := next.load(file); err != nil {
		return err
	}
	c.apply(next)
	return nil
}

func (next *settings) load(file string) error {
	if err := readConfig(file, next); err != nil {
		return err
	}
	if err := next.loadSecurity(); err != nil {
		return err
	}
	if next.Registry != "" {
		if err := readConfig(next.Registry, &next.Nodes); err != nil {
			return err
		}
	}
	if len(next.Password) < 32 || next.Hostname == "" || next.Nodes == nil {
		return errors.New("invalid center configuration")
	}
	for id, a := range next.Nodes {
		if !label.MatchString(id) || len(a.Hash) != 64 || len(a.Services) == 0 {
			return errors.New("invalid node")
		}
		for _, name := range a.Services {
			if !label.MatchString(name) {
				return errors.New("invalid service")
			}
		}
	}
	return nil
}

func (c *center) apply(next settings) {
	c.mu.Lock()
	for id, l := range c.online {
		if next.Nodes[id].Hash != c.cfg.Nodes[id].Hash {
			delete(c.online, id)
			go l.session.Close()
		}
	}
	if c.cfg.Password == next.Password && c.cfg.login != nil {
		next.login = c.cfg.login
	}
	c.cfg = next
	c.listTag = randomSecret()
	c.mu.Unlock()
}

func serveCenter(file string) error {
	c := &center{file: file, online: make(map[string]*link)}
	if err := c.reload(file); err != nil {
		return err
	}
	reloads := make(chan os.Signal, 1)
	signal.Notify(reloads, syscall.SIGHUP)
	go func() {
		for range reloads {
			if err := c.reload(file); err != nil {
				log.Print("reload failed: ", err)
			} else {
				log.Print("configuration reloaded")
			}
		}
	}()
	s := server(c)
	s.Addr = listenAddr
	log.Print("center listening on http://", listenAddr)
	return s.ListenAndServe()
}

func (c *center) connect(w http.ResponseWriter, r *http.Request, id string, a account) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(token))
	if !ok || r.Method != http.MethodGet || r.Header.Get("Origin") != "" ||
		subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(a.Hash)) != 1 {
		http.Error(w, "invalid node credential", 401)
		return
	}
	// One active agent per identity. Do not drop in-flight requests when a
	// second copy of the same config connects and starts a reconnect loop.
	c.mu.RLock()
	existing := c.online[id]
	c.mu.RUnlock()
	if existing != nil && !existing.session.IsClosed() {
		if !existing.duplicate.Swap(true) {
			log.Printf("node %s already connected; refused another agent", id)
		}
		http.Error(w, "node already connected", http.StatusConflict)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	s, err := tunnel(context.Background(), ws, true)
	if err != nil {
		return
	}
	defer s.Close()
	l := &link{session: s, transport: &http.Transport{
		DialContext:     func(context.Context, string, string) (net.Conn, error) { return s.Open() },
		MaxConnsPerHost: 32, MaxIdleConnsPerHost: 4, MaxIdleConns: 16, IdleConnTimeout: 45 * time.Second,
		ResponseHeaderTimeout: 95 * time.Second, DisableCompression: true,
	}}
	if v := r.Header.Get("X-PC-Version"); release.Number(v) >= 0 {
		l.version = v
	}
	if names := r.Header.Get("X-PC-Services"); names != "" {
		l.services = strings.Split(names, ",")
	}
	defer l.transport.CloseIdleConnections()
	c.mu.Lock()
	// Revocation may have raced the upgrade.
	if c.cfg.Nodes[id].Hash != a.Hash {
		c.mu.Unlock()
		return
	}
	if active := c.online[id]; active != nil && !active.session.IsClosed() {
		c.mu.Unlock()
		return
	}
	c.online[id] = l
	c.listTag = randomSecret()
	c.mu.Unlock()
	log.Printf("node %s online", id)
	<-s.CloseChan()
	c.mu.Lock()
	if c.online[id] == l {
		delete(c.online, id)
		c.listTag = randomSecret()
		log.Printf("node %s offline", id)
	}
	c.mu.Unlock()
}

func (c *center) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.RLock()
	cfg := c.cfg
	c.mu.RUnlock()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	host := strings.ToLower(r.Host)
	local := host == listenAddr || host == "localhost:65189"
	if !local && host != cfg.Hostname && host != cfg.Hostname+":443" {
		http.Error(w, "unknown host", 421)
		return
	}
	if !local && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "http") {
		http.Redirect(w, r, "https://"+cfg.Hostname+r.URL.RequestURI(), http.StatusPermanentRedirect)
		return
	}
	if r.URL.Path == "/healthz" {
		w.Write([]byte("ok\n"))
		return
	}
	if id, ok := strings.CutPrefix(r.URL.Path, "/connect/"); ok {
		c.connect(w, r, id, cfg.Nodes[id])
		return
	}
	proto := "https"
	if local {
		proto = "http"
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != proto+"://"+host {
		http.Error(w, "cross-origin access denied", 403)
		return
	}
	user, pass, ok := r.BasicAuth()
	if !ok || user != "admin" || !cfg.validPassword(pass) {
		w.Header().Set("WWW-Authenticate", `Basic realm="PC Center", charset="UTF-8"`)
		http.Error(w, "sign in required", 401)
		return
	}
	if r.URL.Path == "/_center/manage" {
		c.manage(w, r, cfg, proto+"://"+host)
		return
	}
	if r.URL.Path == "/" {
		c.dashboard(w, r.URL.RawQuery == "list", r.Header.Get("X-PC-List"))
		return
	}
	// Match the escaped prefix exactly. Preserve encoded slashes in app paths.
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), "/n/")
	id, rest, _ := strings.Cut(path, "/")
	name, _, slash := strings.Cut(rest, "/")
	if !ok || !slices.Contains(cfg.Nodes[id].Services, name) || r.Method == http.MethodConnect {
		http.NotFound(w, r)
		return
	}
	prefix := "/n/" + id + "/" + name
	if !slash {
		target := prefix + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	c.mu.RLock()
	l := c.online[id]
	c.mu.RUnlock()
	if l == nil {
		http.Error(w, "node offline", 503)
		return
	}
	if l.services != nil && !slices.Contains(l.services, name) {
		http.Error(w, "service missing from node configuration", 503)
		return
	}
	started := time.Now()
	proxy := &httputil.ReverseProxy{
		Transport: l.transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: name})
			h := p.Out.Header
			for key := range h {
				lower := strings.ToLower(key)
				if lower == "authorization" || strings.HasPrefix(lower, "x-pc-") || strings.HasPrefix(lower, "cf-") || strings.HasPrefix(lower, "x-forwarded-") || lower == "x-real-ip" {
					h.Del(key)
				}
			}
			h.Set("X-Forwarded-Host", host)
			h.Set("X-Forwarded-Proto", proto)
			h.Set("X-Forwarded-Prefix", prefix)
			h.Del("Cookie")
			for _, cookie := range p.In.Cookies() {
				if cookie.Name != "CF_Authorization" {
					p.Out.AddCookie(cookie)
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			h := resp.Header
			h.Add("Server-Timing", fmt.Sprintf("pc-relay;dur=%.2f", float64(time.Since(started).Microseconds())/1000))
			h.Del("Cache-Control")
			h.Del("WWW-Authenticate")
			h.Del("Service-Worker-Allowed")
			if loc := h.Get("Location"); strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") && !strings.HasPrefix(loc, prefix+"/") {
				h.Set("Location", prefix+loc)
			}
			cookies := resp.Cookies()
			h.Del("Set-Cookie")
			for _, cookie := range cookies {
				cookie.Domain = ""
				if !strings.HasPrefix(cookie.Path, prefix+"/") {
					cookie.Path = prefix + "/" + strings.TrimPrefix(cookie.Path, "/")
				}
				h.Add("Set-Cookie", cookie.String())
			}
			return nil
		},
	}
	http.StripPrefix(prefix, proxy).ServeHTTP(w, r)
}

//go:embed dashboard.html
var page string
var dashboardTemplate = template.Must(template.New("dashboard").Parse(page))

func (c *center) dashboard(w http.ResponseWriter, listOnly bool, previous string) {
	type row struct {
		Online   bool
		Version  string
		Revision string
		Approved []string
		Ports    map[string]int
		Services []string
		Missing  []string
		Pending  []string
	}
	c.mu.RLock()
	tag := c.listTag
	if listOnly && tag != "" && tag == previous {
		c.mu.RUnlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	nodes := make(map[string]row, len(c.cfg.Nodes))
	count := 0
	for id, a := range c.cfg.Nodes {
		l := c.online[id]
		item := row{Services: a.Services, Approved: a.Services, Revision: revision(a), Ports: a.Ports}
		if l != nil {
			count++
			item.Online = true
			item.Version = l.version
			if l.services != nil {
				item.Services = nil
				for _, name := range a.Services {
					if slices.Contains(l.services, name) {
						item.Services = append(item.Services, name)
					} else {
						item.Missing = append(item.Missing, name)
					}
				}
				for _, name := range l.services {
					if label.MatchString(name) && !slices.Contains(a.Services, name) {
						item.Pending = append(item.Pending, name)
					}
				}
			}
		}
		nodes[id] = item
	}
	c.mu.RUnlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	dashboardNonce := randomSecret()
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-"+dashboardNonce+"'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	tpl := "dashboard"
	if listOnly {
		tpl = "list"
	}
	if err := dashboardTemplate.ExecuteTemplate(w, tpl, struct {
		Nodes map[string]row
		Count int
		Nonce string
		Tag   string
	}{nodes, count, dashboardNonce, tag}); err != nil {
		log.Print(err)
	}
}

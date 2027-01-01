package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"pc-center/internal/release"

	"github.com/coder/websocket"
)

type nodeConfig struct {
	Center   string         `json:"center"`
	Name     string         `json:"name"`
	Token    string         `json:"token"`
	Services map[string]int `json:"services"`
}

func (n nodeConfig) validate() error {
	u, err := url.Parse(n.Center)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "wss" && !(u.Scheme == "ws" && u.Hostname() == "127.0.0.1")) {
		return errors.New("center must be wss://hostname or ws://127.0.0.1:port without a trailing slash")
	}
	if !label.MatchString(n.Name) || len(n.Token) < 32 || len(n.Services) == 0 {
		return errors.New("invalid node name, token or services")
	}
	for name, port := range n.Services {
		if !label.MatchString(name) || port < 1 || port > 65535 {
			return fmt.Errorf("invalid service %q or port", name)
		}
	}
	return nil
}

// Replace the local service map as one operation. Keep the PC identity and
// unknown settings intact. A running node reads the new map on its next start.
func setServices(file string, specs []string) error {
	info, err := os.Lstat(file)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular node configuration file")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var cfg nodeConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	services := make(map[string]int)
	for _, spec := range specs {
		name, value, ok := strings.Cut(spec, "=")
		port, err := strconv.ParseUint(value, 10, 16)
		if !ok || !label.MatchString(name) || err != nil || port == 0 || services[name] != 0 {
			return errors.New("expected unique service=port pairs with ports from 1 to 65535")
		}
		services[name] = int(port)
	}
	if len(services) == 0 {
		return errors.New("at least one service is required")
	}
	raw["services"], err = json.Marshal(services)
	if err != nil {
		return err
	}
	if err := stage(filepath.Dir(file), file, func(f *os.File) error {
		e := json.NewEncoder(f)
		e.SetIndent("", "  ")
		return e.Encode(raw)
	}); err != nil {
		return err
	}
	fmt.Printf("Saved %d services for %s. Restart the agent to apply.\n", len(services), cfg.Name)
	return nil
}

// Check the configured loopback ports only. Do not send application requests.
func (n nodeConfig) showServices() error {
	fmt.Printf("Node PC %s\n", n.Name)
	for _, name := range slices.Sorted(maps.Keys(n.Services)) {
		addr := fmt.Sprintf("127.0.0.1:%d", n.Services[name])
		status := "unavailable"
		conn, err := net.DialTimeout("tcp4", addr, 500*time.Millisecond)
		if err == nil {
			conn.Close()
			status = "listening"
		}
		fmt.Printf("%-16s %-16s %-12s /n/%s/%s/\n", name, addr, status, n.Name, name)
	}
	return nil
}

func (n nodeConfig) handler() http.Handler {
	apps := make(map[string]*httputil.ReverseProxy)
	for name, port := range n.Services {
		target := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
		apps[name] = &httputil.ReverseProxy{
			Transport: &http.Transport{MaxConnsPerHost: 32, MaxIdleConnsPerHost: 4, IdleConnTimeout: 45 * time.Second, ResponseHeaderTimeout: 90 * time.Second, DisableCompression: true},
			Rewrite: func(p *httputil.ProxyRequest) {
				p.SetURL(target)
				for _, key := range []string{"X-Forwarded-Host", "X-Forwarded-Proto"} {
					p.Out.Header.Set(key, p.In.Header.Get(key))
				}
			},
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only explicit local HTTP services are reachable, even from the center.
		app := apps[r.Host]
		if app == nil || r.Method == http.MethodConnect || r.URL.IsAbs() {
			http.NotFound(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

func (n nodeConfig) connect(ctx context.Context, h http.Handler) error {
	// Never send a node credential to a redirect target.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	ws, resp, err := websocket.Dial(dialCtx, n.Center+"/connect/"+n.Name, &websocket.DialOptions{
		HTTPClient: client, HTTPHeader: http.Header{
			"Authorization": {"Bearer " + n.Token},
			"X-PC-Version":  {release.Version},
			"X-PC-Services": {strings.Join(slices.Sorted(maps.Keys(n.Services)), ",")},
		},
	})
	cancel()
	if err != nil {
		if resp != nil {
			return fmt.Errorf("center returned HTTP %d", resp.StatusCode)
		}
		return err
	}
	defer ws.CloseNow()
	session, err := tunnel(ctx, ws, false)
	if err != nil {
		return err
	}
	defer session.Close()
	log.Printf("connected as %s (%d services)", n.Name, len(n.Services))
	srv := server(h)
	defer srv.Close()
	return srv.Serve(session)
}

func (n nodeConfig) run(ctx context.Context) {
	log.Printf("node PC %s · agent %s · services %s", n.Name, release.Version, strings.Join(slices.Sorted(maps.Keys(n.Services)), ", "))
	h := n.handler()
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := n.connect(ctx, h)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		wait := delay + rand.N(time.Second)
		log.Printf("connection ended (%v), retrying in %s", err, wait.Round(time.Millisecond))
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		delay = min(30*time.Second, delay*2)
	}
}

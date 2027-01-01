package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

func randomSecret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func revision(a account) string {
	data, _ := json.Marshal(a)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

type change struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	Action          string `json:"action"`
	Original        string `json:"original"`
	Revision        string `json:"revision"`
	Name            string `json:"name"`
	Services        []struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	} `json:"services"`
}

func authorized(key string, cfg settings) bool {
	return len(cfg.ManagementKey) >= 32 && subtle.ConstantTimeCompare([]byte(key), []byte(cfg.ManagementKey)) == 1
}

func (c *center) manage(w http.ResponseWriter, r *http.Request, cfg settings, origin string) {
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return
	}
	if r.Header.Get("Origin") != origin || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "Open the dashboard directly to make changes.", 403)
		return
	}
	key := r.Header.Get("X-PC-Management")
	if !authorized(key, cfg) {
		http.Error(w, "Check your management key.", 403)
		return
	}
	var op change
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if d.Decode(&op) != nil || d.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "Invalid request.", 400)
		return
	}
	if op.Action == "unlock" {
		w.WriteHeader(204)
		return
	}
	if op.Action == "ping" {
		c.mu.RLock()
		l := c.online[op.Name]
		c.mu.RUnlock()
		if l == nil {
			http.Error(w, "Node PC is offline.", 503)
			return
		}
		rtt, err := l.session.Ping()
		if err != nil {
			http.Error(w, "Node did not respond.", 504)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int64{"ms": rtt.Milliseconds()})
		return
	}
	config, status, err := c.commit(op, key, cfg.Password)
	if err != nil {
		if status == 500 {
			log.Printf("registry update failed: %v", err)
			http.Error(w, "Unable to save changes. Check the center logs.", 500)
		} else {
			http.Error(w, err.Error(), status)
		}
		return
	}
	if op.Action == "rotate-key" {
		c.mu.RLock()
		fresh := c.cfg.ManagementKey
		c.mu.RUnlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=management-key.txt")
		io.WriteString(w, fresh+"\n")
		return
	}
	if config == nil {
		w.WriteHeader(204)
		return
	}
	// This is the only response containing the new private token.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename="+config.Name+".node.json")
	json.NewEncoder(w).Encode(config)
}

// Serialize edits with reloads and the CLI, without locking the proxy during I/O.
// Each change starts from a fresh copy and becomes visible only after rename.
func (c *center) commit(op change, key, password string) (*nodeConfig, int, error) {
	c.changes.Lock()
	defer c.changes.Unlock()
	lock, err := lockRegistry(c.file)
	if err != nil {
		return nil, 500, err
	}
	defer lock.Close()
	var next settings
	if err := next.load(c.file); err != nil {
		return nil, 500, err
	}
	if !authorized(key, next) || next.Password != password || next.Registry == "" {
		return nil, 403, errors.New("Sign in again to edit this center.")
	}
	if op.Action == "password" || op.Action == "rotate-key" {
		return c.changeSecurity(next, op)
	}
	nodes := next.Nodes
	old, exists := nodes[op.Original]
	switch op.Action {
	case "create":
		if op.Original != "" {
			return nil, 400, errors.New("Invalid registration.")
		}
	case "edit", "replace", "remove":
		if !exists || op.Revision != revision(old) {
			return nil, 409, errors.New("This PC changed. Close this window, refresh and try again.")
		}
	default:
		return nil, 400, errors.New("Unknown action.")
	}
	var config *nodeConfig
	if op.Action == "remove" {
		delete(nodes, op.Original)
	} else {
		if !label.MatchString(op.Name) || len(op.Services) == 0 || len(op.Services) > 128 {
			return nil, 400, errors.New("Use a valid PC name and 1 to 128 services.")
		}
		if _, taken := nodes[op.Name]; taken && op.Original != op.Name {
			return nil, 409, errors.New("That PC name is already in use.")
		}
		issue := op.Action != "edit"
		if !issue && op.Original != op.Name {
			return nil, 400, errors.New("Renaming a PC requires a replacement configuration.")
		}
		a := account{Hash: old.Hash, Ports: map[string]int{}}
		seen := map[string]bool{}
		for _, s := range op.Services {
			if !label.MatchString(s.Name) || seen[s.Name] {
				return nil, 400, errors.New("Choose a unique lowercase name for each service.")
			}
			seen[s.Name] = true
			a.Services = append(a.Services, s.Name)
			if issue {
				if s.Port < 1 || s.Port > 65535 {
					return nil, 400, errors.New("Each port must be between 1 and 65535.")
				}
				a.Ports[s.Name] = s.Port
			} else {
				if s.Port != 0 {
					return nil, 400, errors.New("Choose replacement configuration to set ports.")
				}
				if p := old.Ports[s.Name]; p > 0 {
					a.Ports[s.Name] = p
				}
			}
		}
		if issue {
			token := randomSecret()
			hash := sha256.Sum256([]byte(token))
			a.Hash = hex.EncodeToString(hash[:])
			config = &nodeConfig{Center: "wss://" + next.Hostname, Name: op.Name, Token: token, Services: a.Ports}
			if err := config.validate(); err != nil {
				return nil, 500, err
			}
		}
		delete(nodes, op.Original)
		nodes[op.Name] = a
	}
	if err := stage(filepath.Dir(next.Registry), next.Registry, func(f *os.File) error {
		return json.NewEncoder(f).Encode(nodes)
	}); err != nil {
		return nil, 500, err
	}
	c.apply(next)
	log.Printf("web administration: %s %q %q", op.Action, op.Original, op.Name)
	return config, 200, nil
}

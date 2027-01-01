// pc-relay runs either the loopback center or an outbound node.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"time"

	"pc-center/internal/release"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

const listenAddr = "127.0.0.1:65189"

var label = regexp.MustCompile("^[a-z][a-z0-9-]{0,31}$")

func readConfig(path string, cfg any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, cfg)
}

func server(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 64 << 10}
}

// The node dials the WebSocket, but the center opens the HTTP streams.
func tunnel(ctx context.Context, ws *websocket.Conn, center bool) (*yamux.Session, error) {
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	cfg := yamux.DefaultConfig()
	cfg.AcceptBacklog = 64
	cfg.StreamOpenTimeout = 15 * time.Second
	cfg.StreamCloseTimeout = 20 * time.Second
	if center {
		return yamux.Client(conn, cfg)
	}
	return yamux.Server(conn, cfg)
}

func run(args []string) error {
	if len(args) == 1 {
		switch args[0] {
		case "version":
			fmt.Println(release.Version)
			return nil
		case "check-update":
			u, err := nodeUpdater()
			if err != nil {
				return err
			}
			_, err = u.selectVersion(context.Background(), false)
			return err
		}
	}
	if len(args) >= 3 && args[0] == "set-services" {
		return setServices(args[1], args[2:])
	}
	if len(args) != 2 {
		return errors.New("usage: pc-relay version | check-update | set-services config.json app=port ... | (center|node|node-local|services) config.json")
	}
	switch args[0] {
	case "center":
		return serveCenter(args[1])
	case "node", "node-local", "services":
		var cfg nodeConfig
		if err := readConfig(args[1], &cfg); err != nil {
			return err
		}
		if err := cfg.validate(); err != nil {
			return err
		}
		switch args[0] {
		case "services":
			return cfg.showServices()
		case "node":
			return startNode(args[1], cfg)
		}
		cfg.run(context.Background())
		return nil
	default:
		return fmt.Errorf("unknown mode %q", args[0])
	}
}

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

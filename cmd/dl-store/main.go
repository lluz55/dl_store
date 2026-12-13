// Command dl-store is the store's backend daemon. It listens on loopback and
// is reached through the dl_conn proxy (prefix /store).
//
//	dl-store --config /etc/dl-store/config.json
//
// The config is JSON (the NixOS module renders it from services.dl-store).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lluz55/dl_store/internal/catalog"
	"github.com/lluz55/dl_store/internal/keys"
	"github.com/lluz55/dl_store/internal/nip98"
	"github.com/lluz55/dl_store/internal/push"
	"github.com/lluz55/dl_store/internal/registry"
	"github.com/lluz55/dl_store/internal/server"
)

var version = "dev"

// Config is the daemon's configuration file.
type Config struct {
	Listen       string              `json:"listen"`    // default 127.0.0.1:9120
	PublicURL    string              `json:"publicURL"` // URL clients sign, incl. the proxy prefix
	DataDir      string              `json:"dataDir"`
	MaxAPKMB     int64               `json:"maxApkMB"`
	KeepReleases int                 `json:"keepReleases"` // per channel; 0 = all
	Users        map[string]string   `json:"users"`
	Groups       map[string][]string `json:"groups"`
	Publishers   []string            `json:"publishers"`
	NsecFile     string              `json:"nsecFile"` // store key for push; empty disables push
	Relays       []string            `json:"relays"`
}

func loadConfig(path string) (Config, error) {
	c := Config{Listen: "127.0.0.1:9120", MaxAPKMB: 300, KeepReleases: 5}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	switch {
	case c.PublicURL == "" || !strings.HasPrefix(c.PublicURL, "https://"):
		return c, errors.New("publicURL must be the https URL clients use (e.g. https://host/store)")
	case c.DataDir == "":
		return c, errors.New("dataDir is required")
	}
	return c, nil
}

func main() {
	cfgPath := flag.String("config", "/etc/dl-store/config.json", "config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if flag.NArg() > 0 {
		os.Exit(adminMain(*cfgPath, flag.Args()))
	}
	if *showVersion {
		fmt.Println(version)
		return
	}
	log.SetFlags(0)

	cfg, err := loadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ids, err := registry.OpenStore(cfg.DataDir, declared(cfg))
	if err != nil {
		log.Fatalf("registry: %v", err)
	}
	reg := ids.Get()
	if len(reg.AllUsers()) == 0 {
		log.Fatalf("registry: no users (declare them in Nix or add with `dl-store users add`)")
	}
	cat, err := catalog.Open(cfg.DataDir, cfg.KeepReleases)
	if err != nil {
		log.Fatalf("catalog: %v", err)
	}
	var notifier push.Notifier = push.Nop{}
	if cfg.NsecFile != "" {
		sk, err := keys.ReadSecretFile(cfg.NsecFile)
		if err != nil {
			log.Fatalf("push key: %v", err)
		}
		n, err := push.New(sk, cfg.Relays)
		if err != nil {
			log.Fatalf("push key: %v", err)
		}
		notifier = n
		log.Printf("push enabled as %s on %d relays", keys.Npub(n.PubKey()), len(cfg.Relays))
	} else {
		log.Printf("push disabled (no nsecFile)")
	}

	srv := &server.Server{
		PublicURL: cfg.PublicURL,
		Registry:   ids.Live,
		Identities: ids,
		Catalog:   cat,
		Verifier:  nip98.NewVerifier(),
		Push:      notifier,
		MaxAPK:    cfg.MaxAPKMB << 20,
	}
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			if err := ids.Reload(); err != nil {
				log.Printf("reload: keeping previous registry: %v", err)
				continue
			}
			log.Printf("reload: %d users", len(ids.Get().AllUsers()))
		}
	}()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Printf("dl-store %s on %s (public %s), %d users, %d apps", version, cfg.Listen, cfg.PublicURL, len(reg.AllUsers()), len(cat.List()))
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

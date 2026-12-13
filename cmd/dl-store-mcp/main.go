// Command dl-store-mcp publishes to the dl_store, as an MCP stdio server
// (no arguments, or "serve") or as a CLI for harnesses without MCP:
//
//	dl-store-mcp check        # npub, dl_conn login, store reachability
//	dl-store-mcp audience
//	dl-store-mcp apps
//	dl-store-mcp publish --apk /abs/app.apk --audience fiama [--access todos] [--channel beta]
//	                     [--name N] [--summary S] [--description-file F] [--changelog-file F | --changelog T]
//	                     [--icon /abs/icon.png] [--screenshot /abs/1.png ...] [--expect-package com.x]
//	dl-store-mcp access   <package> <who,who>
//	dl-store-mcp audience-set <package> <versionCode> [who,who]
//	dl-store-mcp user-add <name> <npub>      # runtime user (can see/receive, never publish)
//	dl-store-mcp user-rm  <name>
//	dl-store-mcp group-set <group> <user,user>   (group-add extends)
//	dl-store-mcp group-rm <group>
//
// Environment: DL_STORE_URL, DL_STORE_PREFIX, DL_CONN_HOST_NPUB,
// DL_STORE_RELAYS (comma separated), DL_STORE_NSEC_FILE (sops-nix secret).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/lluz55/dl_store/internal/client"
	"github.com/lluz55/dl_store/internal/keys"
	"github.com/lluz55/dl_store/internal/mcp"
)

var version = "dev"

const (
	defaultURL      = "https://dl-conn.tailb4704.ts.net"
	defaultPrefix   = "/store"
	defaultHostNpub = "npub1aqhxgs6ffpngjakhfy8hertd5argh5nvh57cha8fld222fvhlpfqdrth77"
)

var defaultRelays = []string{
	"wss://relay.damus.io", "wss://nos.lol", "wss://relay.primal.net",
	"wss://nostr.mom", "wss://relay.snort.social",
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func settings() (client.Settings, error) {
	host, err := keys.PubHex(env("DL_CONN_HOST_NPUB", defaultHostNpub))
	if err != nil {
		return client.Settings{}, fmt.Errorf("DL_CONN_HOST_NPUB: %w", err)
	}
	relays := defaultRelays
	if r := os.Getenv("DL_STORE_RELAYS"); r != "" {
		relays = splitList(r)
	}
	nsec := os.Getenv("DL_STORE_NSEC_FILE")
	if nsec == "" {
		return client.Settings{}, fmt.Errorf("DL_STORE_NSEC_FILE is not set: point it at the sops-nix secret holding the publisher nsec")
	}
	return client.Settings{
		BaseURL:  strings.TrimRight(env("DL_STORE_URL", defaultURL), "/"),
		Prefix:   "/" + strings.Trim(env("DL_STORE_PREFIX", defaultPrefix), "/"),
		HostPub:  host,
		Relays:   relays,
		NsecFile: nsec,
	}, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func main() {
	s, err := settings()
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "serve" {
		if err != nil {
			// Still serve, so the harness shows a useful tool error instead of a dead server.
			fmt.Fprintln(os.Stderr, "dl-store-mcp:", err)
		}
		if err := mcp.Serve(client.New(s), os.Stdin, os.Stdout, version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println(version)
		return
	}
	if err != nil {
		fatal(err)
	}
	c := client.New(s)
	ctx := context.Background()
	var out []byte
	switch args[0] {
	case "audience":
		out, err = c.Audience(ctx)
	case "check":
		fmt.Print(c.Check(ctx))
		return
	case "apps":
		out, err = c.Apps(ctx)
	case "publish":
		var req client.PublishRequest
		req, err = parsePublish(args[1:])
		if err == nil {
			out, err = c.Publish(ctx, req)
		}
	case "access":
		if len(args) != 3 {
			fatal(fmt.Errorf("usage: dl-store-mcp access <package> <who,who>"))
		}
		out, err = c.SetAccess(ctx, args[1], splitList(args[2]))
	case "audience-set":
		if len(args) < 3 || len(args) > 4 {
			fatal(fmt.Errorf("usage: dl-store-mcp audience-set <package> <versionCode> [who,who]"))
		}
		vc, perr := strconv.ParseInt(args[2], 10, 64)
		if perr != nil {
			fatal(fmt.Errorf("versionCode must be an integer"))
		}
		var who []string
		if len(args) == 4 {
			who = splitList(args[3])
		}
		out, err = c.SetAudience(ctx, args[1], vc, who)
	case "user-add":
		if len(args) != 3 {
			fatal(fmt.Errorf("usage: dl-store-mcp user-add <name> <npub>"))
		}
		out, err = c.AddUser(ctx, args[1], args[2])
	case "user-rm":
		if len(args) != 2 {
			fatal(fmt.Errorf("usage: dl-store-mcp user-rm <name>"))
		}
		out, err = c.RemoveUser(ctx, args[1])
	case "group-set", "group-add":
		if len(args) != 3 {
			fatal(fmt.Errorf("usage: dl-store-mcp %s <group> <user,user>", args[0]))
		}
		out, err = c.SetGroup(ctx, args[1], splitList(args[2]), args[0] == "group-set")
	case "group-rm":
		if len(args) != 2 {
			fatal(fmt.Errorf("usage: dl-store-mcp group-rm <group>"))
		}
		out, err = c.RemoveGroup(ctx, args[1])
	default:
		fatal(fmt.Errorf("unknown command %q (check, audience, apps, publish, access, audience-set, user-add, user-rm, group-set, group-add, group-rm, serve)", args[0]))
	}
	if err != nil {
		fatal(err)
	}
	fmt.Println(string(out))
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func parsePublish(args []string) (client.PublishRequest, error) {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	var r client.PublishRequest
	var access, audience, changelogFile, descFile string
	var shots multi
	fs.StringVar(&r.APK, "apk", "", "absolute path of the signed APK (required)")
	fs.StringVar(&r.Name, "name", "", "display name")
	fs.StringVar(&r.Summary, "summary", "", "one-line summary")
	fs.StringVar(&descFile, "description-file", "", "markdown description file")
	fs.StringVar(&r.Description, "description", "", "description text")
	fs.StringVar(&changelogFile, "changelog-file", "", "markdown changelog file")
	fs.StringVar(&r.Changelog, "changelog", "", "changelog text")
	fs.StringVar(&r.Channel, "channel", "stable", "stable or beta")
	fs.StringVar(&access, "access", "", "who sees the app: users/groups, comma separated")
	fs.StringVar(&audience, "audience", "", "who receives this release: users/groups, comma separated")
	fs.StringVar(&r.Icon, "icon", "", "absolute path of the icon")
	fs.Var(&shots, "screenshot", "absolute path of a screenshot (repeat)")
	fs.StringVar(&r.ExpectPackage, "expect-package", "", "fail unless the APK is this applicationId")
	if err := fs.Parse(args); err != nil {
		return r, err
	}
	if r.APK == "" {
		return r, fmt.Errorf("--apk is required")
	}
	if changelogFile != "" {
		b, err := os.ReadFile(changelogFile)
		if err != nil {
			return r, err
		}
		r.Changelog = string(b)
	}
	if descFile != "" {
		b, err := os.ReadFile(descFile)
		if err != nil {
			return r, err
		}
		r.Description = string(b)
	}
	r.Access = splitList(access)
	r.Audience = splitList(audience)
	r.Screenshots = shots
	return r, nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "dl-store-mcp:", err)
	os.Exit(1)
}

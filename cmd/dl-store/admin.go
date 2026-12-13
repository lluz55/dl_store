package main

// Runtime user management, run on the host (the NixOS module wraps it as
// `dl-store-users`, which runs it as the service's user and reloads):
//
//	dl-store --config C users list
//	dl-store --config C users add <name> <npub> [--publisher]
//	dl-store --config C users rm <name>
//	dl-store --config C groups set <group> <user>...
//	dl-store --config C groups add <group> <user>...
//	dl-store --config C groups rm <group>
//
// Changes go to <dataDir>/registry.json; users declared in Nix are read-only.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/lluz55/dl_store/internal/registry"
)

func declared(cfg Config) registry.Declared {
	return registry.Declared{Users: cfg.Users, Groups: cfg.Groups, Publishers: cfg.Publishers}
}

func loadRegistry(cfg Config) (*registry.Registry, error) {
	s, err := registry.OpenStore(cfg.DataDir, declared(cfg))
	if err != nil {
		return nil, err
	}
	return s.Get(), nil
}

const adminUsage = `uso:
  users list
  users add <nome> <npub> [--publisher]
  users rm <nome>
  groups set <grupo> <usuario>...   (substitui os membros de runtime)
  groups add <grupo> <usuario>...
  groups rm <grupo>`

func adminMain(cfgPath string, args []string) int {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		return 1
	}
	out, err := admin(cfg, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dl-store:", err)
		return 1
	}
	fmt.Print(out)
	return 0
}

var errUsage = errors.New(adminUsage)

func admin(cfg Config, args []string) (string, error) {
	if len(args) < 2 {
		return "", errUsage
	}
	d := declared(cfg)
	o, err := registry.LoadOverlay(cfg.DataDir)
	if err != nil {
		return "", err
	}
	what, verb, rest := args[0], args[1], args[2:]
	var msg string
	switch what + " " + verb {
	case "users list":
		r, err := registry.Merge(d, o)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(r.Describe(), "", "  ")
		return string(b) + "\n", nil
	case "users add":
		publisher := slices.Contains(rest, "--publisher")
		rest = slices.DeleteFunc(rest, func(s string) bool { return s == "--publisher" })
		if len(rest) != 2 {
			return "", errUsage
		}
		u, err := o.AddUser(d, rest[0], rest[1], publisher)
		if err != nil {
			return "", err
		}
		msg = fmt.Sprintf("adicionado: %s %s\n", u.Name, u.Npub)
	case "users rm":
		if len(rest) != 1 {
			return "", errUsage
		}
		if err := o.RemoveUser(d, rest[0]); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("removido: %s (a npub continua autorizada no dl_conn)\n", rest[0])
	case "groups set", "groups add":
		if len(rest) < 1 {
			return "", errUsage
		}
		if err := o.SetGroup(d, rest[0], rest[1:], verb == "set"); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("grupo %s: %v\n", rest[0], o.Groups[rest[0]])
	case "groups rm":
		if len(rest) != 1 {
			return "", errUsage
		}
		if err := o.RemoveGroup(rest[0]); err != nil {
			return "", err
		}
		msg = fmt.Sprintf("grupo removido: %s\n", rest[0])
	default:
		return "", errUsage
	}
	if err := registry.SaveOverlay(cfg.DataDir, o); err != nil {
		return "", err
	}
	return msg, nil
}

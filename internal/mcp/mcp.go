// Package mcp is a minimal stdio MCP server (JSON-RPC 2.0, one message per
// line) exposing the store's publisher operations.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/lluz55/dl_store/internal/client"
)

const protocolVersion = "2025-06-18"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const audienceHelp = "Names of users and/or groups from list_audience (e.g. [\"fiama\"], [\"todos\"]). " +
	"Translate what the user asked (\"só pra fiama\", \"pra todos menos a maria\") into these names; " +
	"for \"everyone except X\", list the remaining users explicitly. Never invent names."

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func strList(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

// Tools is the advertised tool list.
var Tools = []map[string]any{
	{
		"name": "list_audience",
		"description": "List the store's registered users (name + npub), groups (name → users) and publishers. " +
			"Call this before publishing or changing access, to map who the user wants to reach onto these names.",
		"inputSchema": obj(map[string]any{}),
	},
	{
		"name":        "list_apps",
		"description": "List every app in the store with its releases (versionCode, versionName, channel), who can see the app (access) and who receives each release (audience), already resolved to user names.",
		"inputSchema": obj(map[string]any{}),
	},
	{
		"name": "publish_release",
		"description": "Publish an Android APK to the dl_store. The server reads package, versionCode, versionName and the signing certificate from the APK itself; " +
			"versionCode must be higher than every release already in the channel and the certificate must match earlier releases. " +
			"Devices in the audience get a notification and a one-tap update. " +
			"The first release of an app needs name and access. If the user did not say who should get the release, ask before calling.",
		"inputSchema": obj(map[string]any{
			"path":           str("Absolute path of the signed release .apk"),
			"name":           str("App display name (required on the first release; omit to keep)"),
			"summary":        str("One-line summary, ≤200 chars (omit to keep)"),
			"description":    str("Long description, markdown (omit to keep)"),
			"changelog":      str("What changed in this version, markdown, user-facing"),
			"channel":        map[string]any{"type": "string", "enum": []string{"stable", "beta"}, "description": "Default stable"},
			"access":         strList("Who can SEE the app in the store. Required on the first release; omit to keep. " + audienceHelp),
			"audience":       strList("Who RECEIVES this release. Omit to send it to everyone with access. " + audienceHelp),
			"icon":           str("Absolute path of a PNG/JPEG/WebP icon, ≤2 MB (omit to keep)"),
			"screenshots":    strList("Absolute paths of PNG/JPEG/WebP screenshots, ≤8, each ≤6 MB; replaces the current set (omit to keep)"),
			"expect_package": str("Optional: the applicationId you expect; the publish fails if the APK is a different app"),
		}, "path"),
	},
	{
		"name":        "set_app_access",
		"description": "Replace who can see an app in the store (does not change release audiences that were set explicitly).",
		"inputSchema": obj(map[string]any{
			"package": str("applicationId, e.g. com.lluz.dl_launcher"),
			"access":  strList(audienceHelp),
		}, "package", "access"),
	},
	{
		"name": "set_release_audience",
		"description": "Change who receives an already published release, e.g. promote a beta that only lluz had to everyone. " +
			"Users who gain the release are notified. An empty list means \"everyone with access to the app\".",
		"inputSchema": obj(map[string]any{
			"package":      str("applicationId"),
			"version_code": map[string]any{"type": "integer", "description": "versionCode of the release (see list_apps)"},
			"audience":     strList(audienceHelp),
		}, "package", "version_code", "audience"),
	},
	{
		"name": "add_user",
		"description": "Register a person in the store (name → npub) so they can sign in on their phone and be targeted by releases. " +
			"Use when the user asks to add someone, or names a recipient that list_audience does not have and gives (or you can get from them) their npub. " +
			"Never guess an npub: ask for it. New users can see and receive, never publish. Their npub is also authorized in dl_conn automatically within seconds.",
		"inputSchema": obj(map[string]any{
			"name": str("short lowercase name: a-z, 0-9, - or _, up to 32 chars (e.g. \"joao\")"),
			"npub": str("the person's npub1… (public key; never an nsec)"),
		}, "name", "npub"),
	},
	{
		"name": "remove_user",
		"description": "Remove a person added at runtime (users declared in Nix cannot be removed here). They lose access to the store.",
		"inputSchema": obj(map[string]any{"name": str("user name from list_audience")}, "name"),
	},
	{
		"name": "set_group",
		"description": "Create or change a group of users (e.g. \"todos\", \"familia\") to use in access and audience lists. " +
			"replace=true sets the members exactly; false adds to the current ones.",
		"inputSchema": obj(map[string]any{
			"group":   str("group name (same rules as user names)"),
			"members": strList("user names from list_audience"),
			"replace": map[string]any{"type": "boolean", "description": "true = these are all the members; false = add them"},
		}, "group", "members"),
	},
	{
		"name": "remove_group",
		"description": "Delete a group created at runtime.",
		"inputSchema": obj(map[string]any{"group": str("group name")}, "group"),
	},
}

// Serve runs the stdio loop until in is closed.
func Serve(c *client.Client, in io.Reader, out io.Writer, version string) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req rpcRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		if len(req.ID) == 0 {
			continue // notification
		}
		resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "initialize":
			resp.Result = map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "dl-store-mcp", "version": version},
			}
		case "ping":
			resp.Result = map[string]any{}
		case "tools/list":
			resp.Result = map[string]any{"tools": Tools}
		case "tools/call":
			resp.Result = Call(context.Background(), c, req.Params)
		default:
			resp.Error = &rpcError{-32601, "method not found: " + req.Method}
		}
		_ = enc.Encode(resp)
	}
	return sc.Err()
}

func result(text string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}
}

// Call dispatches one tools/call.
func Call(ctx context.Context, c *client.Client, raw json.RawMessage) map[string]any {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return result("invalid params", true)
	}
	if len(p.Arguments) == 0 {
		p.Arguments = json.RawMessage("{}")
	}
	var (
		out []byte
		err error
	)
	switch p.Name {
	case "list_audience":
		out, err = c.Audience(ctx)
	case "list_apps":
		out, err = c.Apps(ctx)
	case "publish_release":
		var a client.PublishRequest
		if err := json.Unmarshal(p.Arguments, &a); err != nil {
			return result("invalid arguments: "+err.Error(), true)
		}
		if a.APK == "" {
			return result("path is required", true)
		}
		out, err = c.Publish(ctx, a)
		if err == nil {
			out = summarizePublish(out)
		}
	case "set_app_access":
		var a struct {
			Package string   `json:"package"`
			Access  []string `json:"access"`
		}
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Package == "" || len(a.Access) == 0 {
			return result("package and a non-empty access are required", true)
		}
		out, err = c.SetAccess(ctx, a.Package, a.Access)
	case "set_release_audience":
		var a struct {
			Package     string   `json:"package"`
			VersionCode int64    `json:"version_code"`
			Audience    []string `json:"audience"`
		}
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Package == "" || a.VersionCode <= 0 {
			return result("package and version_code are required", true)
		}
		out, err = c.SetAudience(ctx, a.Package, a.VersionCode, a.Audience)
	case "add_user":
		var a struct{ Name, Npub string }
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Name == "" || a.Npub == "" {
			return result("name and npub are required", true)
		}
		if strings.HasPrefix(a.Npub, "nsec") {
			return result("that is a secret key (nsec); ask for the npub instead and tell the user not to share the nsec", true)
		}
		out, err = c.AddUser(ctx, a.Name, a.Npub)
	case "remove_user":
		var a struct{ Name string }
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Name == "" {
			return result("name is required", true)
		}
		out, err = c.RemoveUser(ctx, a.Name)
	case "set_group":
		var a struct {
			Group   string   `json:"group"`
			Members []string `json:"members"`
			Replace bool     `json:"replace"`
		}
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Group == "" {
			return result("group is required", true)
		}
		out, err = c.SetGroup(ctx, a.Group, a.Members, a.Replace)
	case "remove_group":
		var a struct{ Group string }
		if err := json.Unmarshal(p.Arguments, &a); err != nil || a.Group == "" {
			return result("group is required", true)
		}
		out, err = c.RemoveGroup(ctx, a.Group)
	default:
		return result("unknown tool "+p.Name, true)
	}
	if err != nil {
		return result(err.Error(), true)
	}
	return result(string(out), false)
}

// summarizePublish puts the facts the agent should report first.
func summarizePublish(b []byte) []byte {
	var r struct {
		App struct {
			Package string `json:"package"`
			Name    string `json:"name"`
		} `json:"app"`
		Release struct {
			VersionCode int64  `json:"version_code"`
			VersionName string `json:"version_name"`
			Channel     string `json:"channel"`
			SHA256      string `json:"sha256"`
		} `json:"release"`
		Notified []string `json:"notified"`
	}
	if json.Unmarshal(b, &r) != nil {
		return b
	}
	who := strings.Join(r.Notified, ", ")
	if who == "" {
		who = "(ninguém)"
	}
	return []byte(fmt.Sprintf("Publicado: %s (%s) %s [versionCode %d], canal %s.\nRecebem: %s\nsha256: %s\n\n%s",
		r.App.Name, r.App.Package, r.Release.VersionName, r.Release.VersionCode, r.Release.Channel, who, r.Release.SHA256, b))
}

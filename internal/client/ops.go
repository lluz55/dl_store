package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
)

// PublishRequest is what a publish carries. Paths must be absolute.
type PublishRequest struct {
	APK           string   `json:"path"`
	Name          string   `json:"name,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Description   string   `json:"description,omitempty"`
	Changelog     string   `json:"changelog,omitempty"`
	Channel       string   `json:"channel,omitempty"`
	Access        []string `json:"access,omitempty"`
	Audience      []string `json:"audience,omitempty"`
	Icon          string   `json:"icon,omitempty"`
	Screenshots   []string `json:"screenshots,omitempty"`
	ExpectPackage string   `json:"expect_package,omitempty"`
}

type publishMeta struct {
	Name          string   `json:"name,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Description   string   `json:"description,omitempty"`
	Changelog     string   `json:"changelog,omitempty"`
	Channel       string   `json:"channel,omitempty"`
	Access        []string `json:"access,omitempty"`
	Audience      []string `json:"audience,omitempty"`
	ExpectPackage string   `json:"expect_package,omitempty"`
}

// Audience lists users and groups.
func (c *Client) Audience(ctx context.Context) ([]byte, error) {
	return c.Do(ctx, http.MethodGet, "/api/admin/audience", nil)
}

// Apps lists the full catalog with resolved access.
func (c *Client) Apps(ctx context.Context) ([]byte, error) {
	return c.Do(ctx, http.MethodGet, "/api/admin/apps", nil)
}

// SetAccess replaces who sees an app.
func (c *Client) SetAccess(ctx context.Context, pkg string, access []string) ([]byte, error) {
	b, err := JSONBody(map[string]any{"access": access})
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, http.MethodPut, "/api/admin/apps/"+url.PathEscape(pkg)+"/access", b)
}

// SetAudience replaces who receives one release.
func (c *Client) SetAudience(ctx context.Context, pkg string, vc int64, audience []string) ([]byte, error) {
	if audience == nil {
		audience = []string{}
	}
	b, err := JSONBody(map[string]any{"audience": audience})
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, http.MethodPut, "/api/admin/apps/"+url.PathEscape(pkg)+"/releases/"+strconv.FormatInt(vc, 10)+"/audience", b)
}

// Publish uploads a release.
func (c *Client) Publish(ctx context.Context, p PublishRequest) ([]byte, error) {
	files := map[string]string{"apk": p.APK, "icon": p.Icon}
	for k, v := range files {
		if v == "" {
			continue
		}
		if !filepath.IsAbs(v) {
			return nil, fmt.Errorf("%s path must be absolute: %s", k, v)
		}
	}
	tmp, err := os.CreateTemp("", "dl-store-publish-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	mw := multipart.NewWriter(io.MultiWriter(tmp, h))

	meta, _ := json.Marshal(publishMeta{
		Name: p.Name, Summary: p.Summary, Description: p.Description, Changelog: p.Changelog,
		Channel: p.Channel, Access: p.Access, Audience: p.Audience, ExpectPackage: p.ExpectPackage,
	})
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", `form-data; name="meta"`)
	hdr.Set("Content-Type", "application/json")
	pw, err := mw.CreatePart(hdr)
	if err != nil {
		return nil, err
	}
	if _, err := pw.Write(meta); err != nil {
		return nil, err
	}
	if err := addFile(mw, "apk", p.APK); err != nil {
		return nil, err
	}
	if p.Icon != "" {
		if err := addFile(mw, "icon", p.Icon); err != nil {
			return nil, err
		}
	}
	for _, s := range p.Screenshots {
		if !filepath.IsAbs(s) {
			return nil, fmt.Errorf("screenshot path must be absolute: %s", s)
		}
		if err := addFile(mw, "screenshot", s); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	st, err := os.Stat(tmp.Name())
	if err != nil {
		return nil, err
	}
	name := tmp.Name()
	body := &Body{
		Open:        func() (io.ReadCloser, error) { return os.Open(name) },
		Size:        st.Size(),
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		ContentType: mw.FormDataContentType(),
	}
	return c.Do(ctx, http.MethodPost, "/api/admin/releases", body)
}

func addFile(mw *multipart.Writer, field, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	w, err := mw.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// AddUser registers a person (name → npub) in the store at runtime.
func (c *Client) AddUser(ctx context.Context, name, npub string) ([]byte, error) {
	b, err := JSONBody(map[string]string{"name": name, "npub": npub})
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, http.MethodPost, "/api/admin/users", b)
}

// RemoveUser removes a runtime user.
func (c *Client) RemoveUser(ctx context.Context, name string) ([]byte, error) {
	return c.Do(ctx, http.MethodDelete, "/api/admin/users/"+url.PathEscape(name), nil)
}

// SetGroup replaces (replace=true) or extends a group's runtime members.
func (c *Client) SetGroup(ctx context.Context, group string, members []string, replace bool) ([]byte, error) {
	if members == nil {
		members = []string{}
	}
	b, err := JSONBody(map[string]any{"members": members, "replace": replace})
	if err != nil {
		return nil, err
	}
	return c.Do(ctx, http.MethodPut, "/api/admin/groups/"+url.PathEscape(group), b)
}

// RemoveGroup deletes a runtime group.
func (c *Client) RemoveGroup(ctx context.Context, group string) ([]byte, error) {
	return c.Do(ctx, http.MethodDelete, "/api/admin/groups/"+url.PathEscape(group), nil)
}

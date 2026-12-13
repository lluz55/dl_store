package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"

	"github.com/lluz55/dl_store/internal/apkinfo"
	"github.com/lluz55/dl_store/internal/catalog"
)

// PublishMeta is the JSON "meta" part of a publish.
type PublishMeta struct {
	Name        string   `json:"name"`
	Summary     string   `json:"summary"`
	Description string   `json:"description"`
	Changelog   string   `json:"changelog"`
	Channel     string   `json:"channel"`
	Access      []string `json:"access"`   // omit to keep; required on first publish
	Audience    []string `json:"audience"` // omit = the app's access
	// ExpectPackage, when set, must match the APK's package (guards against
	// an agent uploading the wrong build).
	ExpectPackage string `json:"expect_package"`
}

const (
	maxIcon        = 2 << 20
	maxScreenshot  = 6 << 20
	maxScreenshots = 8
	maxText        = 20000
)

// PublishResult is returned to the publisher.
type PublishResult struct {
	App      adminApp        `json:"app"`
	Release  catalog.Release `json:"release"`
	Notified []string        `json:"notified"`
}

func readLimited(r *http.Request, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("body too large")
	}
	return b, nil
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	signed := payloadFrom(r)
	if signed == "" {
		writeErr(w, http.StatusBadRequest, "publish requires a payload hash in the NIP-98 event")
		return
	}
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		writeErr(w, http.StatusBadRequest, "expected multipart/form-data")
		return
	}
	limit := s.MaxAPK + maxIcon + maxScreenshots*maxScreenshot + 1<<20
	h := sha256.New()
	body := io.TeeReader(io.LimitReader(r.Body, limit+1), h)
	mr := multipart.NewReader(body, params["boundary"])

	var (
		meta     *PublishMeta
		apkTmp   string
		apkSHA   string
		apkSize  int64
		icon     *catalog.Image
		shots    []catalog.Image
		gotShots bool
	)
	defer func() {
		if apkTmp != "" {
			_ = os.Remove(apkTmp)
		}
	}()

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "reading multipart: "+err.Error())
			return
		}
		switch part.FormName() {
		case "meta":
			b, err := io.ReadAll(io.LimitReader(part, 128<<10))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "reading meta")
				return
			}
			meta = &PublishMeta{}
			if err := json.Unmarshal(b, meta); err != nil {
				writeErr(w, http.StatusBadRequest, "meta is not valid JSON: "+err.Error())
				return
			}
		case "apk":
			if apkTmp != "" {
				writeErr(w, http.StatusBadRequest, "more than one apk part")
				return
			}
			apkTmp, apkSHA, apkSize, err = s.stageAPK(part)
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		case "icon":
			img, err := readImage(part, maxIcon)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "icon: "+err.Error())
				return
			}
			icon = &img
		case "screenshot":
			gotShots = true
			if len(shots) >= maxScreenshots {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("at most %d screenshots", maxScreenshots))
				return
			}
			img, err := readImage(part, maxScreenshot)
			if err != nil {
				writeErr(w, http.StatusBadRequest, "screenshot: "+err.Error())
				return
			}
			shots = append(shots, img)
		default:
			_, _ = io.Copy(io.Discard, part)
		}
	}
	// The body is fully consumed: the hash now covers every byte sent.
	_, _ = io.Copy(io.Discard, body)
	if sum := hex.EncodeToString(h.Sum(nil)); sum != signed {
		writeErr(w, http.StatusBadRequest, "body does not match the payload hash signed in the NIP-98 event")
		return
	}
	if meta == nil || apkTmp == "" {
		writeErr(w, http.StatusBadRequest, "publish needs a meta part and an apk part")
		return
	}
	if err := checkMeta(meta); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Registry.Get().Validate(meta.Access); err != nil {
		writeErr(w, http.StatusBadRequest, "access: "+err.Error())
		return
	}
	if err := s.Registry.Get().Validate(meta.Audience); err != nil {
		writeErr(w, http.StatusBadRequest, "audience: "+err.Error())
		return
	}

	parse := s.ParseAPK
	if parse == nil {
		parse = apkinfo.Parse
	}
	info, err := parse(apkTmp)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if meta.ExpectPackage != "" && meta.ExpectPackage != info.Package {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("APK package is %s, expected %s", info.Package, meta.ExpectPackage))
		return
	}
	in := catalog.PublishInput{
		Name: meta.Name, Summary: meta.Summary, Description: meta.Description,
		Changelog: meta.Changelog, Channel: meta.Channel,
		Access: meta.Access, Audience: meta.Audience,
		Icon: icon, Publisher: user.Name,
	}
	if gotShots {
		in.Screenshots = shots
	}
	app, rel, err := s.Catalog.Publish(in, info, apkTmp, apkSHA, apkSize)
	if err != nil {
		writeCatalogErr(w, err)
		return
	}
	apkTmp = "" // moved into the catalog

	reached := s.Registry.Get().Resolve(app.EffectiveAudience(rel))
	s.notify(app, rel, reached)
	log.Printf("publish: %s → %s %s (%d) %s, audience %v", user.Name, app.Package, rel.VersionName, rel.VersionCode, rel.Channel, reached)
	writeJSON(w, http.StatusCreated, PublishResult{App: s.adminView(app), Release: rel, Notified: reached})
}

func checkMeta(m *PublishMeta) error {
	if m.Channel == "" {
		m.Channel = catalog.Stable
	}
	if !catalog.ValidChannel(m.Channel) {
		return catalog.ErrBadChannel
	}
	if len(m.Name) > 80 || len(m.Summary) > 200 {
		return errors.New("name ≤ 80 and summary ≤ 200 characters")
	}
	if len(m.Description) > maxText || len(m.Changelog) > maxText {
		return fmt.Errorf("description and changelog ≤ %d characters", maxText)
	}
	return nil
}

func (s *Server) stageAPK(part io.Reader) (path, sha string, size int64, err error) {
	tmp, err := os.CreateTemp(s.Catalog.TempDir(), ".upload-*.apk")
	if err != nil {
		return "", "", 0, err
	}
	path = tmp.Name()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(part, s.MaxAPK+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", "", 0, fmt.Errorf("writing apk: %w", err)
	}
	if n > s.MaxAPK {
		_ = os.Remove(path)
		return "", "", 0, fmt.Errorf("apk larger than %d MB", s.MaxAPK>>20)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		_ = os.Remove(path)
		return "", "", 0, err
	}
	return path, hex.EncodeToString(h.Sum(nil)), n, nil
}

func readImage(r io.Reader, max int64) (catalog.Image, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return catalog.Image{}, err
	}
	if int64(len(b)) > max {
		return catalog.Image{}, fmt.Errorf("larger than %d MB", max>>20)
	}
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return catalog.Image{Ext: "png", Data: b}, nil
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return catalog.Image{Ext: "jpg", Data: b}, nil
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return catalog.Image{Ext: "webp", Data: b}, nil
	}
	return catalog.Image{}, errors.New("must be PNG, JPEG or WebP")
}

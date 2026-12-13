// Package apkinfo reads the facts a release is keyed on straight from the
// APK, so a publishing agent cannot mislabel them: package name, versionCode,
// versionName, minSdk and the signing certificate digest.
package apkinfo

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/shogo82148/androidbinary/apk"
)

// Info describes one APK.
type Info struct {
	Package     string `json:"package"`
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
	MinSDK      int32  `json:"min_sdk"`
	CertSHA256  string `json:"cert_sha256"`
	Label       string `json:"label,omitempty"`
}

var pkgRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// ValidPackage reports whether s is a well-formed Android package name.
func ValidPackage(s string) bool { return len(s) <= 255 && pkgRe.MatchString(s) }

// Parse reads path.
func Parse(path string) (Info, error) {
	cert, err := signerCertSHA256(path)
	if err != nil {
		return Info{}, err
	}
	a, err := apk.OpenFile(path)
	if err != nil {
		return Info{}, fmt.Errorf("reading APK manifest: %w", err)
	}
	defer func() { _ = a.Close() }()
	m := a.Manifest()
	pkg, err := m.Package.String()
	if err != nil || !ValidPackage(pkg) {
		return Info{}, errors.New("APK manifest has no valid package name")
	}
	code, err := m.VersionCode.Int32()
	if err != nil || code <= 0 {
		return Info{}, errors.New("APK manifest has no positive versionCode")
	}
	name, _ := m.VersionName.String()
	minSDK, _ := m.SDK.Min.Int32()
	label, _ := a.Label(nil)
	return Info{
		Package:     pkg,
		VersionCode: int64(code),
		VersionName: name,
		MinSDK:      minSDK,
		CertSHA256:  cert,
		Label:       label,
	}, nil
}

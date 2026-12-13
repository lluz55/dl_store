package apkinfo

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func u32(n int) []byte    { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, uint32(n)); return b }
func u64(n int) []byte    { b := make([]byte, 8); binary.LittleEndian.PutUint64(b, uint64(n)); return b }
func lpw(b []byte) []byte { return append(u32(len(b)), b...) }

// signedZip builds a zip with an APK Signing Block holding one v2 signer.
func signedZip(t *testing.T, cert []byte, id uint32) []byte {
	t.Helper()
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("AndroidManifest.xml")
	_, _ = w.Write([]byte("not a real manifest"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	z := zbuf.Bytes()
	cdOff, err := centralDirOffset(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		t.Fatal(err)
	}

	digests := lpw(nil)
	certs := lpw(lpw(cert))
	signedData := lpw(append(digests, certs...))
	signer := lpw(append(signedData, lpw(nil)...)) // + empty signatures
	value := lpw(signer)
	pair := append(u64(4+len(value)), append(u32(int(id)), value...)...)
	blockSize := len(pair) + 8 + 16
	block := append(u64(blockSize), pair...)
	block = append(block, u64(blockSize)...)
	block = append(block, sigBlockMagic...)

	out := append([]byte{}, z[:cdOff]...)
	out = append(out, block...)
	rest := append([]byte{}, z[cdOff:]...)
	// Patch the EOCD's central directory offset.
	eocd := bytes.LastIndex(rest, []byte{0x50, 0x4b, 0x05, 0x06})
	binary.LittleEndian.PutUint32(rest[eocd+16:], uint32(int(cdOff)+len(block)))
	return append(out, rest...)
}

func TestSignerCert(t *testing.T) {
	cert := []byte("fake DER certificate bytes")
	want := sha256.Sum256(cert)
	for _, id := range []uint32{blockV2, blockV3} {
		p := filepath.Join(t.TempDir(), "a.apk")
		if err := os.WriteFile(p, signedZip(t, cert, id), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := signerCertSHA256(p)
		if err != nil {
			t.Fatalf("0x%x: %v", id, err)
		}
		if got != hex.EncodeToString(want[:]) {
			t.Fatalf("0x%x: got %s", id, got)
		}
	}
}

func TestUnsigned(t *testing.T) {
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("x")
	_, _ = w.Write([]byte("y"))
	_ = zw.Close()
	p := filepath.Join(t.TempDir(), "u.apk")
	_ = os.WriteFile(p, zbuf.Bytes(), 0o644)
	if _, err := signerCertSHA256(p); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("want ErrUnsigned, got %v", err)
	}
	if _, err := Parse(p); err == nil {
		t.Fatal("Parse accepted an unsigned zip")
	}
}

func TestTruncatedBlock(t *testing.T) {
	data := signedZip(t, []byte("c"), blockV2)
	// Corrupt the certificate length so it points past the block.
	i := bytes.Index(data, []byte("c"))
	binary.LittleEndian.PutUint32(data[i-4:], 0xFFFF)
	p := filepath.Join(t.TempDir(), "t.apk")
	_ = os.WriteFile(p, data, 0o644)
	if _, err := signerCertSHA256(p); err == nil {
		t.Fatal("accepted a corrupt block")
	}
}

// TestRealAPK runs against a real signed APK when DL_STORE_TEST_APK names one.
func TestRealAPK(t *testing.T) {
	p := os.Getenv("DL_STORE_TEST_APK")
	if p == "" {
		t.Skip("DL_STORE_TEST_APK not set")
	}
	info, err := Parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidPackage(info.Package) || info.VersionCode <= 0 || len(info.CertSHA256) != 64 {
		t.Fatalf("implausible info %+v", info)
	}
	t.Logf("%+v", info)
}

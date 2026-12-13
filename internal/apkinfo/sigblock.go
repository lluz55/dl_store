package apkinfo

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// APK Signature Scheme block ids (see source.android.com/docs/security/features/apksigning/v2).
const (
	blockV2  = 0x7109871a
	blockV3  = 0xf05368c0
	blockV31 = 0x1b93ad61
)

var sigBlockMagic = []byte("APK Sig Block 42")

// ErrUnsigned is returned when the APK has no v2/v3 signature block.
var ErrUnsigned = errors.New("APK has no v2/v3 signature (sign it with apksigner/Gradle; v1-only is not accepted)")

// signerCertSHA256 returns the hex sha256 of the first signer's certificate
// (the value `apksigner verify --print-certs` shows as SHA-256 digest). v2 is
// preferred: it carries the app's original signer, which is what stays
// constant across a v3 key rotation lineage.
//
// The signature itself is not verified here; the Android package installer
// does that. This digest only pins the signing identity across releases.
func signerCertSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	blocks, err := readSigningBlock(f, st.Size())
	if err != nil {
		return "", err
	}
	for _, id := range []uint32{blockV2, blockV3, blockV31} {
		if v, ok := blocks[id]; ok {
			der, err := firstCertificate(v)
			if err != nil {
				return "", fmt.Errorf("signature block 0x%x: %w", id, err)
			}
			sum := sha256.Sum256(der)
			return hex.EncodeToString(sum[:]), nil
		}
	}
	return "", ErrUnsigned
}

func readSigningBlock(r io.ReaderAt, size int64) (map[uint32][]byte, error) {
	cdOffset, err := centralDirOffset(r, size)
	if err != nil {
		return nil, err
	}
	if cdOffset < 32 {
		return nil, ErrUnsigned
	}
	footer := make([]byte, 24)
	if _, err := r.ReadAt(footer, cdOffset-24); err != nil {
		return nil, err
	}
	if !bytes.Equal(footer[8:], sigBlockMagic) {
		return nil, ErrUnsigned
	}
	blockSize := binary.LittleEndian.Uint64(footer[:8])
	start := cdOffset - int64(blockSize) - 8
	if blockSize < 24 || blockSize > 64<<20 || start < 0 {
		return nil, errors.New("corrupt APK signing block size")
	}
	buf := make([]byte, blockSize+8)
	if _, err := r.ReadAt(buf, start); err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint64(buf[:8]) != blockSize {
		return nil, errors.New("APK signing block sizes disagree")
	}
	pairs := buf[8 : len(buf)-24]
	out := map[uint32][]byte{}
	for len(pairs) > 0 {
		if len(pairs) < 12 {
			return nil, errors.New("truncated signing block pair")
		}
		n := binary.LittleEndian.Uint64(pairs[:8])
		if n < 4 || n > uint64(len(pairs)-8) {
			return nil, errors.New("bad signing block pair length")
		}
		id := binary.LittleEndian.Uint32(pairs[8:12])
		out[id] = pairs[12 : 8+n]
		pairs = pairs[8+n:]
	}
	return out, nil
}

// centralDirOffset finds the End of Central Directory record.
func centralDirOffset(r io.ReaderAt, size int64) (int64, error) {
	const eocdMin = 22
	if size < eocdMin {
		return 0, errors.New("file too small to be a zip")
	}
	tail := int64(eocdMin + 65535)
	if tail > size {
		tail = size
	}
	buf := make([]byte, tail)
	if _, err := r.ReadAt(buf, size-tail); err != nil {
		return 0, err
	}
	for i := len(buf) - eocdMin; i >= 0; i-- {
		if binary.LittleEndian.Uint32(buf[i:]) == 0x06054b50 {
			commentLen := int(binary.LittleEndian.Uint16(buf[i+20:]))
			if i+eocdMin+commentLen != len(buf) {
				continue
			}
			return int64(binary.LittleEndian.Uint32(buf[i+16:])), nil
		}
	}
	return 0, errors.New("zip end of central directory not found")
}

// lp reads one uint32-length-prefixed field.
func lp(b []byte) (field, rest []byte, err error) {
	if len(b) < 4 {
		return nil, nil, errors.New("truncated length prefix")
	}
	n := binary.LittleEndian.Uint32(b[:4])
	if uint64(n) > uint64(len(b)-4) {
		return nil, nil, errors.New("length prefix past end")
	}
	return b[4 : 4+n], b[4+n:], nil
}

// firstCertificate walks signers → signer → signed data → (digests,
// certificates) → certificate. v2 and v3 share this prefix.
func firstCertificate(v []byte) ([]byte, error) {
	signers, _, err := lp(v)
	if err != nil {
		return nil, err
	}
	signer, _, err := lp(signers)
	if err != nil {
		return nil, err
	}
	signedData, _, err := lp(signer)
	if err != nil {
		return nil, err
	}
	_, rest, err := lp(signedData) // digests
	if err != nil {
		return nil, err
	}
	certs, _, err := lp(rest)
	if err != nil {
		return nil, err
	}
	cert, _, err := lp(certs)
	if err != nil {
		return nil, err
	}
	if len(cert) == 0 {
		return nil, errors.New("empty certificate")
	}
	return cert, nil
}

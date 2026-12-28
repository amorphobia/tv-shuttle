package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGenerateKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "signing.seed")
	var stdout, stderr bytes.Buffer
	args := []string{"-generate-key", path}
	if code := run(args, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("key generation failed (exit %d)", code)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected seed permissions: %v", info.Mode())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := hex.DecodeString(strings.TrimSuffix(string(data), "\n"))
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatal("invalid seed file")
	}
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	if stdout.String() != hex.EncodeToString(pub)+"\n" {
		t.Fatal("expected only the matching public key on stdout")
	}

	t.Setenv("TV_SHUTTLE_SIGNING_KEY", string(data))
	t.Setenv("TV_SHUTTLE_UPDATE_PUBKEY", stdout.String())
	pkg := filepath.Join(dir, "package.zip")
	if err := os.WriteFile(pkg, []byte("test payload"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{pkg}, &stdout, &stderr); code != 0 {
		t.Fatalf("generated key could not sign a package (exit %d)", code)
	}
	if _, err := os.Stat(pkg + ".sig"); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run(args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatal("expected key generation to refuse an existing file")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatal("existing seed was modified")
	}
}

func TestGenerateKeyUsage(t *testing.T) {
	for _, args := range [][]string{{"-generate-key"}, {"-generate-key", "a", "b"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "-generate-key") {
			t.Fatal("expected key generation usage on stderr")
		}
	}
}

func TestSignRelease(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "tv-shuttle-linux-amd64.zip")
	data := []byte("test payload")
	if err := os.WriteFile(pkg, data, 0600); err != nil {
		t.Fatal(err)
	}
	pubHex := hex.EncodeToString(pub)
	seedHex := hex.EncodeToString(priv.Seed())
	for _, tc := range []struct {
		name, key, pub string
		ok             bool
	}{
		{"seed", seedHex, pubHex, true},
		{"private", hex.EncodeToString(priv), pubHex, true},
		{"missing seed", "", pubHex, false},
		{"missing pubkey", seedHex, "", false},
		{"malformed", "invalid", pubHex, false},
		{"wrong key", seedHex, strings.Repeat("11", 32), false},
		{"inconsistent private key", seedHex + strings.Repeat("11", 32), pubHex, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TV_SHUTTLE_SIGNING_KEY", tc.key)
			t.Setenv("TV_SHUTTLE_UPDATE_PUBKEY", tc.pub)
			dst := filepath.Join(t.TempDir(), "package.zip.sig")
			err := signRelease(pkg, dst)
			if !tc.ok {
				if err == nil {
					t.Fatal("accepted invalid signing configuration")
				}
				if _, err := os.Stat(dst); !os.IsNotExist(err) {
					t.Fatal("wrote signature on failure")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := os.ReadFile(dst)
			if err != nil {
				t.Fatal(err)
			}
			sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
			sum := sha256.Sum256(data)
			if err != nil || !ed25519.Verify(pub, sum[:], sig) {
				t.Fatal("invalid signature")
			}
		})
	}
}

// sign-release 对最终 ZIP 的 SHA-256 摘要做 Ed25519 签名。
// 从发布环境读取 TV_SHUTTLE_SIGNING_KEY（种子或私钥的 hex）和
// TV_SHUTTLE_UPDATE_PUBKEY（升级器内置的公钥 hex），验证签名后才写入文件。
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "用法: sign-release <包路径> [输出.sig]")
		os.Exit(2)
	}
	pkg := os.Args[1]
	out := pkg + ".sig"
	if len(os.Args) == 3 {
		out = os.Args[2]
	}
	if err := signRelease(pkg, out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("已签名: %s -> %s\n", pkg, out)
}

func signRelease(pkg, out string) error {
	seed, err := hex.DecodeString(strings.TrimSpace(os.Getenv("TV_SHUTTLE_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize && len(seed) != ed25519.PrivateKeySize {
		return errors.New("未设置有效的 TV_SHUTTLE_SIGNING_KEY")
	}
	pub, err := hex.DecodeString(strings.TrimSpace(os.Getenv("TV_SHUTTLE_UPDATE_PUBKEY")))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("未设置有效的 TV_SHUTTLE_UPDATE_PUBKEY")
	}
	priv := ed25519.NewKeyFromSeed(seed[:ed25519.SeedSize])
	if len(seed) == ed25519.PrivateKeySize && !priv.Equal(ed25519.PrivateKey(seed)) {
		return errors.New("TV_SHUTTLE_SIGNING_KEY 格式无效")
	}
	digest, err := fileSHA256(pkg)
	if err != nil {
		return fmt.Errorf("读取升级包失败: %w", err)
	}
	sig := ed25519.Sign(priv, digest)
	if !ed25519.Verify(pub, digest, sig) {
		return errors.New("签名验证失败，请核对发布密钥与更新公钥")
	}
	return os.WriteFile(out, []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0644)
}

func fileSHA256(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

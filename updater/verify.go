package updater

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/amorphobia/tv-shuttle/config"
)

const (
	// maxUpdatePackageSize 限制升级包大小，避免被错误页/无限流写满磁盘。
	maxUpdatePackageSize = 256 << 20
	// minUpdatePackageSize 小于该值肯定不是完整程序包（发布包约 14~24MB，
	// 这里只做下限兜底，错误页/空响应远小于该值）。
	minUpdatePackageSize = 1 << 20
	// minUpdateBinarySize 是包内可执行文件的最小体积，用于区分真正的程序与占位文件。
	minUpdateBinarySize = 8 << 20
	// maxDigestSize 校验文件很小，限制读取避免恶意响应。
	maxDigestSize = 4 << 10
)

// updatePublicKeyHex 是内置的 Ed25519 公钥（32 字节，十六进制）。
// 通过构建参数注入：
//
//	-ldflags "-X github.com/amorphobia/tv-shuttle/updater.updatePublicKeyHex=<hex>"
//
// 未注入公钥时仅提供只读版本查询。
var updatePublicKeyHex string

func updatePublicKey() (ed25519.PublicKey, error) {
	key, err := hex.DecodeString(strings.TrimSpace(updatePublicKeyHex))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, invalidPackage("未配置有效的更新公钥，拒绝升级")
	}
	return ed25519.PublicKey(key), nil
}

var zipMagic = []byte{'P', 'K', 0x03, 0x04}

// ErrUpdatePackageInvalid 表示下载内容不是合法的升级包（被劫持/篡改/损坏）。
// 调用方应把错误原样展示给用户，并保留当前版本不动。
type ErrUpdatePackageInvalid struct{ Reason string }

func (e *ErrUpdatePackageInvalid) Error() string { return e.Reason }

func invalidPackage(format string, args ...interface{}) error {
	return &ErrUpdatePackageInvalid{Reason: "升级包校验失败（可能被 DNS 劫持或加速镜像篡改）: " + fmt.Sprintf(format, args...)}
}

// verifyUpdatePackage 校验下载文件确实是发布包，并包含目标程序。
// 这一步在解压之前执行：错误页（HTML/JSON）、被截断的文件、空文件都会在这里拦下，
// 不会再走到 unzip 才报 “zip: not a valid zip file”。
func verifyUpdatePackage(path string, arch *ArchInfo, version string) error {
	info, err := os.Stat(path)
	if err != nil {
		return invalidPackage("无法读取下载文件: %v", err)
	}
	if info.Size() < minUpdatePackageSize {
		return invalidPackage("文件只有 %d 字节，不是完整的升级包", info.Size())
	}
	if info.Size() > maxUpdatePackageSize {
		return invalidPackage("文件过大（%d 字节），拒绝解压", info.Size())
	}

	f, err := os.Open(path)
	if err != nil {
		return invalidPackage("无法打开下载文件: %v", err)
	}
	head := make([]byte, len(zipMagic))
	_, rerr := io.ReadFull(f, head)
	f.Close()
	if rerr != nil || string(head) != string(zipMagic) {
		return invalidPackage("文件头不是 ZIP 格式，请检查 DNS/代理是否把下载地址劫持到了错误页面")
	}

	r, err := zip.OpenReader(path)
	if err != nil {
		return invalidPackage("ZIP 结构损坏: %v", err)
	}
	defer r.Close()

	// ZIP 摘要和签名均覆盖 RELEASE，以免误装另一个平台或版本的有效签名包。
	foundBinary, foundRelease := false, false
	for _, zf := range r.File {
		switch zf.Name {
		case "RELEASE":
			if foundRelease || !zf.Mode().IsRegular() || zf.UncompressedSize64 > 256 {
				return invalidPackage("包内 RELEASE 异常")
			}
			rc, err := zf.Open()
			if err != nil {
				return invalidPackage("无法读取 RELEASE")
			}
			data, err := io.ReadAll(io.LimitReader(rc, 257))
			rc.Close()
			if err != nil || string(data) != arch.Platform+" "+version+"\n" {
				return invalidPackage("升级包平台或版本不匹配")
			}
			foundRelease = true
		case arch.Executable:
			if foundBinary || !zf.Mode().IsRegular() || zf.UncompressedSize64 < minUpdateBinarySize || zf.UncompressedSize64 > maxUpdatePackageSize {
				return invalidPackage("包内程序 %s 重复、类型或体积异常", arch.Executable)
			}
			// 完整读取并校验 CRC，拒绝截断或损坏的 ZIP。
			rc, err := zf.Open()
			if err != nil {
				return invalidPackage("无法读取包内程序: %v", err)
			}
			n, err := io.Copy(io.Discard, io.LimitReader(rc, maxUpdatePackageSize+1))
			rc.Close()
			if err != nil || uint64(n) != zf.UncompressedSize64 {
				return invalidPackage("包内程序校验失败")
			}
			foundBinary = true
		}
	}
	if !foundBinary {
		return invalidPackage("包内缺少目标程序 %s", arch.Executable)
	}
	if !foundRelease {
		return invalidPackage("包内缺少 RELEASE")
	}
	return nil
}

// sha256File 返回文件 SHA-256 的十六进制小写字符串。
func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// parseSHA256Digest 解析发布页的 .dgst 文件。
// 兼容 "SHA2-256= <hex>"、"SHA256: <hex>" 以及只包含一行 hex 的格式。
func parseSHA256Digest(data []byte) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		value := line
		if i := strings.Index(line, "="); i >= 0 {
			key := strings.ToUpper(strings.TrimSpace(line[:i]))
			if key != "SHA2-256" && key != "SHA256" && key != "SHA-256" {
				continue
			}
			value = strings.TrimSpace(line[i+1:])
		} else if i := strings.Index(line, ":"); i >= 0 {
			key := strings.ToUpper(strings.TrimSpace(line[:i]))
			if key != "SHA2-256" && key != "SHA256" && key != "SHA-256" {
				continue
			}
			value = strings.TrimSpace(line[i+1:])
		} else if len(line) != 64 {
			// 没有字段名也不是单行 hex，跳过
			continue
		}
		if _, err := hex.DecodeString(value); err != nil || len(value) != 64 {
			continue
		}
		return strings.ToLower(value), nil
	}
	return "", fmt.Errorf("未找到 SHA-256 校验值")
}

// 摘要与签名优先直连 GitHub，失败再尝试配置的加速源。
func fetchAsset(cfg config.GithubConfig, version, name string) ([]byte, error) {
	var lastErr error
	for _, url := range releaseURLs(cfg, downloadBase+version+"/"+name, true) {
		data, err := readReleaseData(url, cfg.Timeout, maxDigestSize)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func verifyReleaseDigest(cfg config.GithubConfig, version, zipName, zipPath string) error {
	data, err := fetchAsset(cfg, version, zipName+".dgst")
	if err != nil {
		return invalidPackage("缺少校验文件 %s.dgst: %v", zipName, err)
	}
	want, err := parseSHA256Digest(data)
	if err != nil {
		return invalidPackage("校验文件格式错误")
	}
	return verifyDigestValue(zipPath, want)
}

// verifyDigestValue 比较文件 SHA-256 与给定十六进制值。
func verifyDigestValue(path, want string) error {
	got, err := sha256File(path)
	if err != nil {
		return invalidPackage("计算文件哈希失败: %v", err)
	}
	if !strings.EqualFold(got, want) {
		return invalidPackage("SHA-256 不匹配（期望 %s，实际 %s）", want, got)
	}
	return nil
}

// 签名文件内容为 base64，签名对象是 ZIP 的 SHA-256 摘要。
func verifyReleaseSignature(cfg config.GithubConfig, version, zipName, zipPath string) error {
	key, err := updatePublicKey()
	if err != nil {
		return err
	}

	data, err := fetchAsset(cfg, version, zipName+".sig")
	if err != nil {
		return invalidPackage("缺少签名文件 %s.sig: %v", zipName, err)
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return invalidPackage("签名格式错误")
	}
	return verifySignatureValue(key, zipPath, sig)
}

// verifySignatureValue 用公钥校验 zip 的 Ed25519 签名（签名对象为文件 SHA-256 摘要）。
func verifySignatureValue(key ed25519.PublicKey, zipPath string, sig []byte) error {
	if len(sig) != ed25519.SignatureSize {
		return invalidPackage("签名格式错误")
	}
	sum, err := sha256File(zipPath)
	if err != nil {
		return invalidPackage("计算文件哈希失败: %v", err)
	}
	digest, err := hex.DecodeString(sum)
	if err != nil {
		return invalidPackage("计算文件哈希失败: %v", err)
	}
	if !ed25519.Verify(key, digest, sig) {
		return invalidPackage("签名验证失败，升级包不是官方发布内容")
	}
	return nil
}

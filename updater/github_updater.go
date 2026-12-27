package updater

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/utils/upgrade"
)

var (
	statusMutex sync.RWMutex
	statusMap   = map[string]string{"state": "idle", "message": ""}
)

// --- 升级状态管理 ---
func SetStatus(state, message string) {
	statusMutex.Lock()
	defer statusMutex.Unlock()
	statusMap["state"] = state
	statusMap["message"] = message
}

func SetTargetVersion(version string) {
	statusMutex.Lock()
	defer statusMutex.Unlock()
	statusMap["target_version"] = version
}

func GetStatus() map[string]string {
	statusMutex.RLock()
	defer statusMutex.RUnlock()
	cpy := make(map[string]string)
	for k, v := range statusMap {
		cpy[k] = v
	}
	cpy["version"] = config.Version
	return cpy
}

// Updatable 仅允许已配置签名公钥、支持替换程序的平台升级。
func Updatable() bool {
	_, err := updatePublicKey()
	if err != nil {
		return false
	}
	if runtime.GOOS == "android" || runtime.GOOS == "windows" {
		return false
	}
	_, err = GetArchInfo()
	return err == nil
}

func UpdateFromGithub(cfg config.GithubConfig, version string) error {
	if !Updatable() {
		return errors.New("当前平台或构建未启用在线升级")
	}
	if !ValidReleaseTag(version) {
		return errors.New("升级版本标签无效")
	}
	SetStatus("starting", "开始升级流程")
	arch, err := GetArchInfo()
	if err != nil {
		return err
	}
	execPath, err := os.Executable()
	if err != nil {
		return err
	}

	// 每次使用独立的临时目录，避免与其他实例或旧下载共用文件。
	dir, err := os.MkdirTemp(filepath.Dir(execPath), ".tv-shuttle-upgrade-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := prepareUpdate(cfg, arch, version, dir); err != nil {
		return err
	}

	SetStatus("backing_up", "备份当前程序")
	backup := filepath.Join(dir, "previous")
	if err := copyFile(execPath, backup); err != nil {
		return err
	}
	if err := os.Rename(backup, execPath+".bak"); err != nil {
		return err
	}

	SetStatus("restarting", fmt.Sprintf("升级完成，正在重启到版本 %s", version))
	return upgrade.UpgradeProcess(filepath.Join(dir, arch.Executable), *config.ConfigFilePath, dir, *config.LoopbackOnly)
}

// prepareUpdate 仅在隔离目录中下载、校验和解包，不触碰正在运行的程序。
func prepareUpdate(cfg config.GithubConfig, arch *ArchInfo, version, dir string) error {
	path := filepath.Join(dir, arch.ZipName)
	SetStatus("downloading", "开始下载")
	var lastErr error
	for _, url := range releaseURLs(cfg, downloadBase+version+"/"+arch.ZipName, false) {
		lastErr = downloadFile(url, path)
		if lastErr == nil {
			break
		}
	}
	if lastErr != nil {
		return fmt.Errorf("所有下载源失败: %w", lastErr)
	}
	SetStatus("verifying", "校验升级包完整性")
	if err := verifyReleaseDigest(cfg, version, arch.ZipName, path); err != nil {
		return err
	}
	if err := verifyReleaseSignature(cfg, version, arch.ZipName, path); err != nil {
		return err
	}
	if err := verifyUpdatePackage(path, arch, version); err != nil {
		return err
	}

	SetStatus("unzipping", "解压新版本")
	return extractBinary(path, dir, arch.Executable)
}

func downloadFile(url, dst string) error {
	resp, err := releaseGet(url, 300*time.Second)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.ContentLength > maxUpdatePackageSize {
		return fmt.Errorf("文件过大（%d 字节），拒绝下载", resp.ContentLength)
	}

	// 先写 .part，校验前不覆盖旧文件；失败时删除，避免下次误用半截文件。
	tmp := dst + ".part"
	_ = os.Remove(tmp)
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(resp.Body, maxUpdatePackageSize+1))
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return errors.New("升级包下载中断")
	}
	if syncErr != nil {
		_ = os.Remove(tmp)
		return syncErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if n > maxUpdatePackageSize {
		_ = os.Remove(tmp)
		return fmt.Errorf("文件超过 %d 字节上限", maxUpdatePackageSize)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	return writeExecutable(in, dst)
}

// 从已校验的 ZIP 中仅提取根目录的指定程序，忽略其他条目。
func extractBinary(path, dir, name string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	in, err := r.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeExecutable(io.LimitReader(in, maxUpdatePackageSize+1), filepath.Join(dir, name))
}

func writeExecutable(in io.Reader, dst string) error {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Sync(), out.Close())
}

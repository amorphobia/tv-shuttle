package updater

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/amorphobia/tv-shuttle/config"
)

func TestEmbeddedUpdateKey(t *testing.T) {
	want := strings.TrimSpace(os.Getenv("TV_SHUTTLE_UPDATE_PUBKEY"))
	if want == "" && updatePublicKeyHex == "" {
		if Updatable() {
			t.Fatal("unsigned build must disable self-update")
		}
		return
	}
	key, err := updatePublicKey()
	if err != nil || !strings.EqualFold(hex.EncodeToString(key), want) {
		t.Fatal("embedded update key does not match the expected public key")
	}
	_, archErr := GetArchInfo()
	if Updatable() != (runtime.GOOS != "windows" && runtime.GOOS != "android" && archErr == nil) {
		t.Fatal("unexpected platform self-update flag")
	}
}

func TestReleaseTargets(t *testing.T) {
	targets := strings.Fields(platforms)
	if len(targets) != 22 {
		t.Fatalf("unexpected number of release targets: %d", len(targets))
	}
	seen := make(map[string]bool)
	for _, target := range targets {
		osName, cpu, _ := strings.Cut(target, "-")
		arm := ""
		if strings.HasPrefix(cpu, "armv") {
			cpu, arm = "arm", strings.TrimPrefix(cpu, "armv")
		}
		a, err := archInfoFor(osName, cpu, arm)
		if err != nil {
			t.Fatal(err)
		}
		exe := "tv-shuttle"
		if osName == "windows" {
			exe += ".exe"
		}
		if a.Platform != target || a.ZipName != "tv-shuttle-"+target+".zip" || seen[a.ZipName] || a.Executable != exe {
			t.Fatalf("incorrect or duplicate asset: %+v", a)
		}
		seen[a.ZipName] = true
	}
	for _, arm := range []string{"5", "6", "7"} {
		if !seen["tv-shuttle-linux-armv"+arm+".zip"] {
			t.Errorf("missing ARMv%s", arm)
		}
	}
	if _, err := archInfoFor("linux", "arm", ""); err == nil {
		t.Fatal("missing GOARM should fail closed")
	}
	if _, err := archInfoFor("unknown", "386", ""); err == nil {
		t.Fatal("unsupported platform accepted")
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func interceptReleaseRequests(t *testing.T, fn func(string) (int, []byte)) *[]string {
	t.Helper()
	var urls []string
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.UserAgent() != "TVShuttle-Updater" {
			t.Fatal("unexpected update request")
		}
		url := req.URL.String()
		urls = append(urls, url)
		status, data := fn(url)
		headers := make(http.Header)
		if status == http.StatusFound {
			headers.Set("Location", string(data))
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
	})
	return &urls
}

const (
	api     = "https://api.github.com/repos/amorphobia/tv-shuttle/releases"
	primary = "https://primary.invalid/"
	backup  = "https://backup.invalid/"
)

func testMirrors() config.GithubConfig {
	return config.GithubConfig{Enabled: true, URL: primary, BackupURLs: []string{"", backup}}
}

func TestReadOnlyReleaseList(t *testing.T) {
	original := updatePublicKeyHex
	t.Cleanup(func() { updatePublicKeyHex = original })
	updatePublicKeyHex = ""
	for _, tc := range []struct {
		name, body string
		want       []Release
	}{
		{"empty", "[]", []Release{}},
		{"release", `[{"tag_name":"v0.1.0-rc.1"}]`, []Release{{TagName: "v0.1.0-rc.1"}}},
		{"only development builds", `[{"tag_name":"latest","prerelease":true}]`, []Release{}},
		{"mixed list", `[
			{"tag_name":"latest"},
			{"tag_name":"v1.2.0","draft":true},
			{"tag_name":"v1.1.0"},
			{"tag_name":"v1.1.0-rc.1","prerelease":true},
			{"tag_name":"v1.0.0"}
		]`, []Release{{TagName: "v1.1.0"}, {TagName: "v1.0.0"}}},
		{"error page", "<html></html>", nil},
		{"invalid list", "null", nil},
		{"invalid tag", `[{"tag_name":"latest"},{"tag_name":"v1.0.0/../fake"}]`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			urls := interceptReleaseRequests(t, func(url string) (int, []byte) {
				if url == primary+api {
					return http.StatusFound, []byte("https://github.com/other/project/releases")
				}
				if url == backup+api {
					return http.StatusBadGateway, nil
				}
				return http.StatusOK, []byte(tc.body)
			})
			releases, err := FetchGithubReleases(testMirrors())
			if (err != nil) != (tc.want == nil) || !reflect.DeepEqual(releases, tc.want) {
				t.Fatalf("unexpected release result: %v %v", releases, err)
			}
			if !reflect.DeepEqual(*urls, []string{primary + api, backup + api, api}) {
				t.Fatalf("unexpected release sources: %v", *urls)
			}
			if Updatable() || UpdateFromGithub(testMirrors(), testVersion) == nil || len(*urls) != 3 {
				t.Fatal("unsigned build should reject executable updates before download")
			}
		})
	}
}

func TestUpdateRejectsNonVersionTags(t *testing.T) {
	original := updatePublicKeyHex
	t.Cleanup(func() { updatePublicKeyHex = original })
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	updatePublicKeyHex = hex.EncodeToString(pub)
	interceptReleaseRequests(t, func(url string) (int, []byte) {
		t.Fatalf("unexpected download: %s", url)
		return http.StatusNotFound, nil
	})
	for _, tag := range []string{"latest", "dev+123abcd", "latest/../v1.0.0"} {
		if ValidReleaseTag(tag) || UpdateFromGithub(testMirrors(), tag) == nil {
			t.Errorf("accepted invalid update target %q", tag)
		}
	}
}

func TestReleaseListRemoteError(t *testing.T) {
	urls := interceptReleaseRequests(t, func(url string) (int, []byte) { return http.StatusNotFound, nil })
	if _, err := FetchGithubReleases(config.GithubConfig{}); err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "https://") {
		t.Fatal("lookup failures should expose only HTTP status")
	}
	if !reflect.DeepEqual(*urls, []string{api}) {
		t.Fatal("unexpected source")
	}
}

func TestPrepareSignedRelease(t *testing.T) {
	originalKey := updatePublicKeyHex
	t.Cleanup(func() {
		updatePublicKeyHex = originalKey
		SetStatus("idle", "")
	})
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	updatePublicKeyHex = hex.EncodeToString(pub)
	arch := testArch(t)
	path := filepath.Join(t.TempDir(), arch.ZipName)
	writeTestZip(t, path, arch.Executable, minUpdateBinarySize, arch.Platform+" "+testVersion+"\n")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	digest := []byte("SHA2-256= " + hex.EncodeToString(sum[:]) + "\n")
	signature := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum[:])) + "\n")
	asset := "https://github.com/amorphobia/tv-shuttle/releases/download/" + testVersion + "/tv-shuttle-linux-amd64.zip"
	for _, tc := range []struct {
		name      string
		dgst, sig []byte
		ok        bool
	}{
		{"valid", digest, signature, true},
		{"missing digest", nil, signature, false},
		{"invalid digest", []byte("bad format"), signature, false},
		{"wrong digest", []byte(strings.Repeat("0", 64)), signature, false},
		{"missing signature", digest, nil, false},
		{"wrong signature", digest, []byte(base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			urls := interceptReleaseRequests(t, func(url string) (int, []byte) {
				switch url {
				case asset:
					return http.StatusOK, data
				case backup + asset + ".dgst":
					if tc.dgst != nil {
						return http.StatusOK, tc.dgst
					}
				case backup + asset + ".sig":
					if tc.sig != nil {
						return http.StatusOK, tc.sig
					}
				}
				return http.StatusNotFound, nil
			})
			dir := t.TempDir()
			err := prepareUpdate(testMirrors(), arch, testVersion, dir)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected verification result: %v", err)
			}
			info, statErr := os.Stat(filepath.Join(dir, arch.Executable))
			if !tc.ok {
				if !os.IsNotExist(statErr) {
					t.Fatal("unverified release was extracted")
				}
				return
			}
			if statErr != nil || info.Size() != minUpdateBinarySize {
				t.Fatal("missing extracted executable")
			}
			expected := []string{primary + asset, backup + asset, asset}
			for _, suffix := range []string{".dgst", ".sig"} {
				expected = append(expected, asset+suffix, primary+asset+suffix, backup+asset+suffix)
			}
			if !reflect.DeepEqual(*urls, expected) {
				t.Fatalf("unexpected release sources: %v", *urls)
			}
		})
	}
}

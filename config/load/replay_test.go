package load

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amorphobia/tv-shuttle/config"
	"gopkg.in/yaml.v3"
)

func TestReplayTCPCatalog(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "config.yaml")
	catalog := filepath.Join(dir, "private.yaml")
	old, oldPath := config.Cfg, *config.ConfigFilePath
	*config.ConfigFilePath = main
	t.Cleanup(func() {
		config.CfgMu.Lock()
		config.Cfg, *config.ConfigFilePath = old, oldPath
		config.CfgMu.Unlock()
	})
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	load := func(settings string) error {
		t.Helper()
		write(main, "log: {enabled: false}\nrtsp_replay:\n  "+settings+"\n")
		return LoadConfig(main)
	}
	if err := load("catalog: missing.yaml"); err != nil || config.Cfg.RTSPReplay.Enabled || config.Cfg.RTSPReplay.Channels != nil {
		t.Fatalf("disabled replay must not open a catalog: %v", err)
	}
	const source = "rtsp://local.invalid:554/vod?demo=private%2Bvalue%3D&other=1"
	const mixed = "RtSp://local.invalid/Live%2FHD?Sig=Aa%2bB"
	const valid = "A_1-x: '" + source + "'\nHD: '" + mixed + "'\n"
	const enabled = "enabled: true\n  catalog: private.yaml"
	const networks = "\n  redirect_networks: ['192.0.2.0/24:554,55554', '198.51.100.16/28:8554']"
	write(catalog, valid)
	if err := load(enabled + "\n  first_media_timeout: 1500ms\n  redirect_hosts: ['edge.invalid:8554', '[::1]:554']" + networks); err != nil {
		t.Fatal(err)
	}
	snapshot := config.Cfg.RTSPReplay
	if !snapshot.Enabled || snapshot.FirstMediaTimeout != 1500*time.Millisecond ||
		snapshot.Channels["A_1-x"] != source || snapshot.Channels["HD"] != mixed ||
		!slices.Equal(snapshot.RedirectHosts, []string{"edge.invalid:8554", "[::1]:554"}) {
		t.Fatal("catalog or replay options not loaded")
	}
	for _, marshal := range []func(any) ([]byte, error){yaml.Marshal, json.Marshal} {
		b, err := marshal(snapshot)
		if err != nil || strings.Contains(string(b), "private%2B") || strings.Contains(string(b), "A_1-x") {
			t.Fatal("private channel data must not be serialized")
		}
	}
	checkNetworks := func(cfg config.RTSPReplayConfig) {
		t.Helper()
		if cfg.RedirectAllowed == nil || !cfg.RedirectAllowed("192.0.2.1:55554") ||
			!cfg.RedirectAllowed("198.51.100.17:8554") || cfg.RedirectAllowed("192.0.2.1:8554") {
			t.Fatal("compiled rules lost or mixed network permissions")
		}
	}
	checkNetworks(snapshot)
	data, err := yaml.Marshal(snapshot)
	var saved config.RTSPReplayConfig
	if err != nil || yaml.Unmarshal(data, &saved) != nil || !slices.Equal(saved.RedirectNetworks, []string{"192.0.2.0/24:554,55554", "198.51.100.16/28:8554"}) {
		t.Fatal("saved configuration did not preserve redirect networks")
	}

	for _, tc := range []struct{ name, settings, data string }{
		{"missing", "enabled: true\n  catalog: private-missing.yaml", valid},
		{"no_path", "enabled: true", valid},
		{"route_conflict", enabled + "\njx:\n  path: /replay/", valid},
		{"empty", enabled, ""},
		{"nested", enabled, "channels:\n  " + valid},
		{"duplicate", enabled, valid + valid},
		{"multi_document", enabled, valid + "---\n" + valid},
		{"null_value", enabled, valid + "bad:\n"},
		{"bad_alias", enabled, valid + "'a/b': " + source},
		{"long_alias", enabled, strings.Repeat("a", 65) + ": " + source},
		{"bad_source", enabled, valid + "x: 'http://private.invalid/secret'"},
		{"timeout", enabled + "\n  first_media_timeout: -1s", valid},
		{"wildcard", enabled + "\n  redirect_hosts: ['*.private.invalid:554']", valid},
		{"bad_port", enabled + "\n  redirect_hosts: ['private.invalid:65536']", valid},
		{"no_port", enabled + "\n  redirect_hosts: ['private.invalid']", valid},
		{"wrong_type", enabled + "\n  redirect_hosts: 'private.invalid:554'", valid},
		{"network_wrong_type", enabled + "\n  redirect_networks: 'private.invalid:554'", valid},
		{"network_nested", enabled + "\n  redirect_networks: [{prefix: 'private.invalid'}]", valid},
		{"network_null_item", enabled + "\n  redirect_networks: ['192.0.2.0/24:554', null]", valid},
		{"network_mixed", enabled + "\n  redirect_networks: ['192.0.2.0/24:554', 'private.invalid/24:554']", valid},
		{"network_unmasked", enabled + "\n  redirect_networks: ['192.0.2.7/24:554']", valid},
		{"network_all", enabled + "\n  redirect_networks: ['0.0.0.0/0:554']", valid},
		{"network_ports", enabled + "\n  redirect_networks: ['192.0.2.0/24:554,0']", valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write(catalog, tc.data)
			err := load(tc.settings)
			if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "rtsp://") || strings.Contains(err.Error(), "192.0.2.") {
				t.Fatal("invalid configuration must return a redacted error")
			}
			if config.Cfg.RTSPReplay.Channels["A_1-x"] != source || config.Cfg.RTSPReplay.FirstMediaTimeout != snapshot.FirstMediaTimeout {
				t.Fatal("bad reload replaced the last working catalog")
			}
		})
	}
	checkNetworks(config.Cfg.RTSPReplay)
	write(catalog, "101: 'rtsp://local.invalid/new'\n")
	if err := load("enabled: true\n  catalog: '" + filepath.ToSlash(catalog) + "'"); err != nil {
		t.Fatal(err)
	}
	if config.Cfg.RTSPReplay.Channels["101"] != "rtsp://local.invalid/new" || snapshot.Channels["A_1-x"] != source {
		t.Fatal("absolute catalog path or snapshot isolation failed")
	}
	if current := config.Cfg.RTSPReplay; len(current.RedirectNetworks) != 0 || current.RedirectAllowed != nil {
		t.Fatal("configuration without networks should not install a redirect callback")
	}
	checkNetworks(snapshot)
}

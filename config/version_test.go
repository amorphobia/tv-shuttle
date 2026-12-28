// SPDX-License-Identifier: MPL-2.0
package config

import "testing"

func TestVersionWithRevision(t *testing.T) {
	const revision = "c645734bee7470004a7fdc721b12dbbfa986bb7a"
	for _, tc := range []struct{ version, revision, want string }{
		{"v0.1.0-dev", revision, "v0.1.0-dev+c645734"},
		{"v0.1.0-dev", "ABC1234", "v0.1.0-dev+abc1234"},
		{"v0.1.0-dev", "", "v0.1.0-dev"},
		{"v0.1.0-dev", "123456", "v0.1.0-dev"},
		{"v0.1.0-dev", "1234567z", "v0.1.0-dev"},
		{"v0.1.0-dev+abc1234", revision, "v0.1.0-dev+abc1234"},
		{"v0.1.0+local-dev", revision, "v0.1.0+local-dev"},
		{"v0.1.0-rc.1", revision, "v0.1.0-rc.1"},
		{"v0.1.0", revision, "v0.1.0"},
	} {
		if got := versionWithRevision(tc.version, tc.revision); got != tc.want {
			t.Errorf("versionWithRevision(%q, %q) = %q, want %q", tc.version, tc.revision, got, tc.want)
		}
	}
}

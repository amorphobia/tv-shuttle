// SPDX-License-Identifier: MPL-2.0
package config

import (
	"strings"
	"testing"
)

func TestInitialAdminPasswordMigration(t *testing.T) {
	const current, legacy = "current-example-123", "legacy-example-123"
	for _, tc := range []struct{ name, newValue, oldValue, existing, want string }{
		{"both", current, legacy, "", current},
		{"new", current, "", "admin", current},
		{"empty", "  ", legacy, "admin", legacy},
		{"old", "", legacy, "", legacy},
		{"neither", "", "", "", ""},
		{"existing", current, legacy, "custom-example", "custom-example"},
		{"weak-new", "admin", legacy, "", ""},
		{"weak-legacy", "", "admin", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBootstrapConfig(t, "web:\n    enabled: true\n")
			t.Setenv("TV_SHUTTLE_ADMIN_PASSWORD", tc.newValue)
			t.Setenv("TVGATE_ADMIN_PASSWORD", tc.oldValue)
			c := newDefaultWebConfig()
			c.Web.Password = tc.existing
			r := EnsureWebPasswordBootstrap(c)
			if tc.want == "" {
				if len(c.Web.Password) != initialPasswordLength || c.Web.Password == legacy {
					t.Fatal("expected random fallback")
				}
			} else if c.Web.Password != tc.want {
				t.Fatal("unexpected password source")
			}
			if tc.name == "existing" && (r != nil || InitialPasswordFileExists()) {
				t.Fatal("existing credentials changed")
			}
			if r != nil && (strings.Contains(r.Banner(), c.Web.Password) || strings.Contains(r.Banner(), legacy)) {
				t.Fatal("bootstrap logged a credential")
			}
		})
	}
}

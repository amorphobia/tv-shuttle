// SPDX-License-Identifier: MPL-2.0
package player

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEPGBodyLimits(t *testing.T) {
	plain := bytes.Repeat([]byte("x"), 128)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	gz := buf.Bytes()
	for _, tc := range []struct {
		name          string
		data          []byte
		raw, inflated int64
		ok            bool
	}{
		{"plain limit", plain, 128, 128, true},
		{"plain overflow", plain, 127, 128, false},
		{"gzip limit", gz, int64(len(gz)), 128, true},
		{"gzip overflow", gz, int64(len(gz) - 1), 128, false},
		{"inflated overflow", gz, 128, 127, false},
		{"truncated gzip", gz[:len(gz)-1], 128, 128, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readEPGBody(bytes.NewReader(tc.data), tc.raw, tc.inflated)
			if tc.ok && (err != nil || !bytes.Equal(got, plain)) || !tc.ok && (err == nil || got != nil) {
				t.Fatalf("got %d bytes, err=%v", len(got), err)
			}
		})
	}
}

func TestEPGLoadParallelOrderedAndBounded(t *testing.T) {
	// Block the first source until the next two have made progress.
	release := make(chan struct{})
	var active atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := active.Add(1); n > epgFetchConcurrency {
			t.Errorf("too many simultaneous requests: %d", n)
		}
		defer active.Add(-1)
		switch r.URL.Path {
		case "/first":
			select {
			case <-release:
			case <-time.After(5 * time.Second):
				t.Error("other sources blocked by first source")
			}
		case "/broken":
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case "/third":
			close(release)
		}
		fmt.Fprintf(w, `<tv><channel id="c"><display-name>News</display-name><display-name>新闻台</display-name></channel><programme channel="c" start="20261231080000 +0800"><title>%s</title><desc>早间新闻</desc></programme></tv>`, r.URL.Path)
	}))
	defer srv.Close()
	b := NewEPGBank()
	b.Load(srv.URL+"/first", srv.URL+"/broken", srv.URL+"/third")
	for _, key := range []string{"c", "News", "新闻台", "新闻台高清"} {
		got := b.Programs(key, "20261231")
		if len(got) != 1 || got[0].Title != "/first" || got[0].Desc != "早间新闻" {
			t.Errorf("%s: %+v", key, got)
		}
	}
	b.ForceLoad(srv.URL + "/broken")
	if got := b.Programs("c", "20261231"); len(got) != 1 || got[0].Title != "/first" {
		t.Fatalf("lost previous data: %v", got)
	}
}

func TestEPGTemplateDescription(t *testing.T) {
	for _, raw := range []string{
		`{"epg_data":[{"start":"08:00","end":"09:00","title":"News","desc":"Daily"}]}`,
		`[{"start":"08:00","stop":"09:00","title":"News","desc":"Daily"}]`,
		`<tv><programme start="08:00" stop="09:00"><title>News</title><desc>Daily</desc></programme></tv>`,
	} {
		got := epgStandardData(parseEPGContent([]byte(strings.TrimSpace(raw))))
		if len(got) != 1 || got[0].Desc != "Daily" {
			t.Errorf("missing description: %v", got)
		}
	}
}

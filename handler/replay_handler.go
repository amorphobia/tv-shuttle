package handler

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amorphobia/tv-shuttle/auth"
	"github.com/amorphobia/tv-shuttle/config"
	"github.com/amorphobia/tv-shuttle/internal/rtspreplay"
	"github.com/amorphobia/tv-shuttle/logger"
	"github.com/amorphobia/tv-shuttle/monitor"
)

const replayWriteTimeout = 10 * time.Second

// ReplayHandler is mounted behind globalAuth. Only the selected time interval
// reaches the private source. Never forward the HTTP query or join a live Hub.
func ReplayHandler(cfg config.RTSPReplayConfig) http.HandlerFunc {
	var groups replayGroups
	client := rtspreplay.Client{
		FirstMediaTimeout: cfg.FirstMediaTimeout,
		RedirectHosts:     cfg.RedirectHosts,
		RedirectAllowed:   cfg.RedirectAllowed,
	}
	return func(w http.ResponseWriter, r *http.Request) {
		stats := replayStats{start: time.Now()}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		alias := strings.TrimPrefix(r.URL.Path, "/replay/")
		source, ok := cfg.Channels[alias]
		if !cfg.Enabled || !ok {
			http.NotFound(w, r)
			return
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		if tm := auth.GetGlobalTokenManager(); tm != nil {
			query.Del(tm.EffectiveParamName())
			query.Del(auth.DefaultTokenParamName)
		}
		seek := query.Get("playseek")
		if err != nil || len(query) != 1 || len(query["playseek"]) != 1 || !rtspreplay.ValidSeek(seek) {
			http.Error(w, "Invalid replay request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Accept-Ranges", "none")
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "video/mp2t")
			return
		}

		id := rand.Text()
		active := time.Now()
		stats.group = groups.group(alias, seek, active)
		monitor.ActiveClients.Register(id, &monitor.ClientConnection{
			IP: monitor.GetClientIP(r), URL: r.URL.Path, UserAgent: r.UserAgent(),
			ConnectionType: "RTSP", ConnectedAt: active, LastActive: active,
		})
		rc := http.NewResponseController(w)
		started := false
		defer func() {
			monitor.ActiveClients.Unregister(id, "RTSP")
			// net/http sends the terminating chunk after return. Give it
			// a fresh deadline after synchronous logging and cleanup.
			if started {
				_ = rc.SetWriteDeadline(time.Now().Add(replayWriteTimeout))
			}
		}()
		firstFlush := "na"
		diag, err := client.PlayWithDiagnostics(r.Context(), source, seek, func(data []byte) error {
			stats.received(len(data))
			if !started {
				w.Header().Set("Content-Type", "video/mp2t")
				started = true
			}
			// Bound this write and flush, not the wait for more RTSP media.
			_ = rc.SetWriteDeadline(time.Now().Add(replayWriteTimeout))
			n, err := w.Write(data)
			if err != nil {
				return err
			}
			if n != len(data) {
				return io.ErrShortWrite
			}
			err = rc.Flush()
			if firstFlush == "na" {
				firstFlush = "ok"
				if err != nil {
					firstFlush = "failed"
				}
			}
			if err != nil {
				return err
			}
			_ = rc.SetWriteDeadline(time.Time{})
			if time.Since(active) >= 5*time.Second {
				active = time.Now()
				monitor.ActiveClients.UpdateLastActive(id, active)
			}
			return nil
		})
		// Log once, including cancellation before any HTTP response. The status
		// describes what we attempted, not what reached the player.
		httpStatus := "na"
		defer func() {
			logger.LogPrintf("event=rtsp_replay_end id=%s http=%s first_flush=%s %s %s",
				id, httpStatus, firstFlush, diag, stats)
		}()
		if started {
			httpStatus = "200"
			return
		}
		if r.Context().Err() != nil {
			return
		}
		// Until the first validated frame, the response can still be an HTTP error.
		status := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		httpStatus = strconv.Itoa(status)
		http.Error(w, http.StatusText(status), status)
	}
}

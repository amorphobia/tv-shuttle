package handler

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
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
	client := rtspreplay.Client{
		FirstMediaTimeout: cfg.FirstMediaTimeout,
		RedirectHosts:     cfg.RedirectHosts,
		RedirectAllowed:   cfg.RedirectAllowed,
	}
	return func(w http.ResponseWriter, r *http.Request) {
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
		monitor.ActiveClients.Register(id, &monitor.ClientConnection{
			IP: monitor.GetClientIP(r), URL: r.URL.Path, UserAgent: r.UserAgent(),
			ConnectionType: "RTSP", ConnectedAt: active, LastActive: active,
		})
		defer monitor.ActiveClients.Unregister(id, "RTSP")

		rc := http.NewResponseController(w)
		started := false
		err = client.Play(r.Context(), source, seek, func(data []byte) error {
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
			if err := rc.Flush(); err != nil {
				return err
			}
			_ = rc.SetWriteDeadline(time.Time{})
			if time.Since(active) >= 5*time.Second {
				active = time.Now()
				monitor.ActiveClients.UpdateLastActive(id, active)
			}
			return nil
		})
		if started {
			// net/http writes the terminating chunk after this handler returns.
			_ = rc.SetWriteDeadline(time.Now().Add(replayWriteTimeout))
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
		logger.LogPrintf("RTSP replay %s: %v", alias, err)
		http.Error(w, http.StatusText(status), status)
	}
}

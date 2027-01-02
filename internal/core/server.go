package core

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// IsLoopbackHost returns true only for local loopback hostnames or IPs.
func IsLoopbackHost(host string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func extractHostname(hostport string) string {
	h := strings.TrimSpace(hostport)
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.Trim(h, "[]")
}

// LoopbackOnlyMiddleware enforces that requests originate from local loopback,
// carry a loopback Host header (anti-DNS-rebinding), and pass Origin / Sec-Fetch-Site
// checks on state-changing methods (anti-CSRF).
func LoopbackOnlyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")

		// 1. Verify remote TCP peer is loopback (when RemoteAddr is populated).
		if r.RemoteAddr != "" {
			remoteHost := extractHostname(r.RemoteAddr)
			if ip := net.ParseIP(remoteHost); ip != nil && !ip.IsLoopback() {
				WriteError(w, http.StatusForbidden, "仅允许本机回环访问")
				return
			}
		}

		// 2. Anti-DNS-rebinding: Host header must target loopback.
		if !IsLoopbackHost(extractHostname(r.Host)) {
			WriteError(w, http.StatusForbidden, "拒绝非本机回环 Host 请求")
			return
		}

		// 3. Anti-CSRF for state-changing requests.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !IsLoopbackHost(u.Hostname()) {
					WriteError(w, http.StatusForbidden, "拒绝跨站请求 (Origin)")
					return
				}
			}
			if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
				if sfs != "same-origin" && sfs != "same-site" && sfs != "none" {
					WriteError(w, http.StatusForbidden, "拒绝跨站请求 (Sec-Fetch-Site)")
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"error":"json marshal failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

func NewHTTPServer(addr string, registry *Registry, webFS fs.FS, updater *Updater) *http.Server {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/modules", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]any{"modules": registry.Snapshot()})
	})

	if updater != nil {
		mux.HandleFunc("GET /api/system/update", func(w http.ResponseWriter, _ *http.Request) {
			WriteJSON(w, http.StatusOK, updater.Status())
		})
		mux.HandleFunc("POST /api/system/update/check", func(w http.ResponseWriter, r *http.Request) {
			defer r.Body.Close()
			apply := true
			var body struct {
				Apply *bool `json:"apply"`
			}
			if r.Body != nil {
				if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err == nil && body.Apply != nil {
					apply = *body.Apply
				}
			}
			st := updater.CheckAndApply(r.Context(), apply)
			WriteJSON(w, http.StatusOK, map[string]any{
				"ok":     st.State != "error",
				"status": st,
			})
		})
	}

	registry.MountAll(mux)

	if webFS != nil {
		fileServer := http.FileServer(http.FS(webFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				WriteError(w, http.StatusNotFound, "未知 API 路径: "+r.URL.Path)
				return
			}
			clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
			if clean == "" || clean == "." {
				clean = "index.html"
			}
			if _, err := fs.Stat(webFS, clean); err != nil {
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				fileServer.ServeHTTP(w, r2)
				return
			}
			if clean == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
		})
	}

	return &http.Server{
		Addr:              addr,
		Handler:           LoopbackOnlyMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

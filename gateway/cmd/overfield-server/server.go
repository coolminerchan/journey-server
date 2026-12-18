package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"overfield-launchers/internal/auth"
	"overfield-launchers/internal/resumable"
)

var packageName = regexp.MustCompile(`^[0-9a-f]{64}\.zip$`)
var channelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func publicHandler(root *os.Root, sessions *auth.Service, gameAddress string, variants ...map[string]*os.Root) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", sessions.Issue)
	mux.HandleFunc("POST /api/connection/pc", sessions.Connection(false))
	mux.HandleFunc("POST /api/connection/android", sessions.Connection(true))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if gameAddress != "" {
			dialer := net.Dialer{Timeout: 500 * time.Millisecond}
			conn, err := dialer.DialContext(r.Context(), "tcp", gameAddress)
			if err != nil {
				http.Error(w, "game gateway is starting or unavailable", http.StatusServiceUnavailable)
				return
			}
			conn.Close()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		servePackFile(root, w, r, "manifest.json", "application/json")
	})
	mux.HandleFunc("GET /packs/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !packageName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("ETag", `"`+name[:64]+`"`)
		servePackFile(root, w, r, "packs/"+name, "application/zip")
	})
	if len(variants) > 0 {
		channels := variants[0]
		mux.HandleFunc("GET /releases/{channel}/manifest.json", func(w http.ResponseWriter, r *http.Request) {
			channel := channels[r.PathValue("channel")]
			if channel == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			servePackFile(channel, w, r, "manifest.json", "application/json")
		})
		mux.HandleFunc("GET /releases/{channel}/packs/{name}", func(w http.ResponseWriter, r *http.Request) {
			channel := channels[r.PathValue("channel")]
			name := r.PathValue("name")
			if channel == nil || !packageName.MatchString(name) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("ETag", `"`+name[:64]+`"`)
			servePackFile(channel, w, r, "packs/"+name, "application/zip")
		})
	}
	return mux
}

func servePackFile(root *os.Root, w http.ResponseWriter, r *http.Request, name, contentType string) {
	file, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func verifierHandler(sessions *auth.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /check-sdk-token", sessions.Check)
	return mux
}

func serve(ctx context.Context, cfg serverConfig, logs io.Writer) error {
	packRoot, err := os.OpenRoot(cfg.PackDir)
	if err != nil {
		return fmt.Errorf("pack directory: %w", err)
	}
	defer packRoot.Close()
	channels := make(map[string]*os.Root, len(cfg.PackChannels))
	defer func() {
		for _, root := range channels {
			root.Close()
		}
	}()
	for channel, directory := range cfg.PackChannels {
		root, err := os.OpenRoot(directory)
		if err != nil {
			return fmt.Errorf("resource channel %s: %w", channel, err)
		}
		channels[channel] = root
	}

	sessions, err := auth.New(cfg.Accounts)
	if err != nil {
		return err
	}

	var tlsConfig *tls.Config
	if cfg.TLSCert != "" {
		pair, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			return fmt.Errorf("load HTTPS certificate: %w", err)
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	}
	publicListener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen for launcher requests: %w", err)
	}
	defer publicListener.Close()
	checkListener, err := net.Listen("tcp", cfg.CheckListen)
	if err != nil {
		return fmt.Errorf("listen for local token verification: %w", err)
	}
	defer checkListener.Close()

	var gameAddress string
	if cfg.Lolo != nil {
		gameAddress = cfg.Lolo.probeAddress
	}
	var transport *resumable.Server
	var handler http.Handler = publicHandler(packRoot, sessions, gameAddress, channels)
	if cfg.Lolo != nil {
		transport, err = resumable.NewServer(ctx, resumable.ServerOptions{Gateway: gameAddress, MaxSessions: cfg.SessionLimit, Grace: time.Duration(cfg.ResumeSeconds) * time.Second, Verify: sessions.ConsumeTransport, GameTicket: sessions.GameTicketForTransport})
		if err != nil {
			return err
		}
		defer transport.Close()
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/transport-session", sessions.IssueTransport)
		mux.Handle("GET /api/game-stream", transport)
		mux.HandleFunc("GET /api/server-info", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(map[string]string{"entrance_mode": cfg.Lolo.entranceMode})
		})
		mux.Handle("/", handler)
		handler = mux
	}
	public := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       time.Minute,
		TLSConfig:         tlsConfig,
	}
	check := &http.Server{
		Handler:           verifierHandler(sessions),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       15 * time.Second,
	}
	httpErrors := make(chan error, 2)
	go func() {
		if tlsConfig != nil {
			httpErrors <- public.ServeTLS(publicListener, "", "")
		} else {
			httpErrors <- public.Serve(publicListener)
		}
	}()
	go func() { httpErrors <- check.Serve(checkListener) }()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := public.Shutdown(shutdown); err != nil {
			public.Close()
		}
		if err := check.Shutdown(shutdown); err != nil {
			check.Close()
		}
	}()

	monitor, finish := context.WithCancel(ctx)
	defer finish()
	if transport != nil {
		go func() {
			t := time.NewTicker(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-monitor.Done():
					return
				case <-t.C:
					a, w, n, r := transport.Snapshot()
					fmt.Fprintf(os.Stdout, "[sessions] %d %d %d %d\n", a, w, n, r)
				}
			}
		}()
	}
	progress := make(chan struct{}, 1)
	var child *exec.Cmd
	var childDone chan error
	if cfg.Lolo != nil {
		child = exec.Command(cfg.Lolo.Executable)
		child.Dir = cfg.Lolo.WorkingDirectory
		child.Env = loloEnvironment(os.Environ())
		child.Stdout, child.Stderr = &saveProgressWriter{log: logs, progress: progress}, logs
		if err := configureLoloProcess(child); err != nil {
			return fmt.Errorf("prepare Lolo: %w", err)
		}
		if err := child.Start(); err != nil {
			return fmt.Errorf("start Lolo: %w", err)
		}
		childDone = make(chan error, 1)
		go func() { childDone <- child.Wait() }()
	}
	fmt.Fprintf(logs, "Launcher API listening on %s; token verification on %s\n", publicListener.Addr(), checkListener.Addr())

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-httpErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	case err := <-childDone:
		if err != nil {
			return fmt.Errorf("Lolo exited: %w", err)
		}
		return errors.New("Lolo exited")
	}
	if child != nil {
		finish()
		_ = publicListener.Close()
		if transport != nil {
			transport.Close()
		}
		if err := interruptLolo(child); err != nil && !errors.Is(err, os.ErrProcessDone) {
			fmt.Fprintf(logs, "Could not signal Lolo: %v\n", err)
		}
		deadline := time.NewTimer(90 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case exitErr := <-childDone:
				if exitErr != nil {
					return errors.Join(runErr, fmt.Errorf("Lolo shutdown failed, check last save: %w", exitErr))
				}
				return runErr
			case <-progress:
				deadline.Reset(90 * time.Second)
			case <-deadline.C:
				fmt.Fprintln(logs, "Lolo exceeded the graceful shutdown timeout")
				if err := child.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
					return errors.Join(runErr, fmt.Errorf("stop Lolo: %w", err))
				}
				<-childDone
				return errors.Join(runErr, errors.New("Lolo required a forced stop"))
			}
		}
	}
	return runErr
}

// Lolo applies Config.* environment overrides after reading config.json.
// Use the validated file so inherited overrides cannot disable verification.
func loloEnvironment(environment []string) []string {
	clean := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToLower(name), "config.") {
			clean = append(clean, entry)
		}
	}
	return clean
}

type saveProgressWriter struct {
	log      io.Writer
	progress chan struct{}
	tail     string
}

var progressLine = regexp.MustCompile(`^\[save-progress\] [0-9]+ [0-9]+ [0-9]+$`)

func (w *saveProgressWriter) Write(p []byte) (int, error) {
	lines := strings.Split(w.tail+string(p), "\n")
	w.tail = lines[len(lines)-1]
	if len(w.tail) > 256 {
		w.tail = ""
	}
	for _, line := range lines[:len(lines)-1] {
		line = strings.TrimSpace(line)
		if progressLine.MatchString(line) {
			fmt.Fprintln(os.Stdout, line)
			select {
			case w.progress <- struct{}{}:
			default:
			}
		}
	}
	return w.log.Write(p)
}

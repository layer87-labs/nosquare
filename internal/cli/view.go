package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"time"

	"github.com/layer87-labs/nosquare/board"
	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/canon"
	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/internal/homeassistant"
	"github.com/layer87-labs/nosquare/planning"
	"github.com/layer87-labs/nosquare/viewer"
)

func viewCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	port := flags.Int("port", 0, "port on this computer (default: a free one)")
	quiet := flags.Bool("no-browser", false, "only print the address")
	live := flags.Bool("live", false, "show lamps, windows, temperatures and valves as your own Home Assistant sees them; read only, stays on this computer")
	settings := flags.String("home-assistant", "", "with --live: file with url: and token: (default: nosquare/home-assistant.yaml in your configuration directory)")
	return a.withResult(0, func(ctx context.Context, d derived, _ []string) (result, error) {
		list := []viewer.Building{{ID: "building", Name: d.title(), Names: d.b.Info.Names, Live: *live, Sun: true}}
		var home *home
		if *live {
			var err error
			if home, err = a.home(ctx, *settings, d); err != nil {
				return result{}, err
			}
		}
		handler, err := viewer.Handler(list, func(ctx context.Context, _ string) ([]byte, error) {
			b, r, err := a.derive(ctx, d.store) // again, so that a reload shows new measurements
			if err != nil {
				return nil, err
			}
			if home != nil {
				home.bindings.Store(&b.Bindings)
			}
			board.Attach(b, r)
			return canon.JSON(r.Geometry)
		})
		if err != nil {
			return result{}, err
		}
		handler = a.withSun(d.store, handler)
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", *port))
		if err != nil {
			return result{}, fault.Wrap(fault.IO, "--port", err)
		}
		host := listener.Addr().String()
		address := "http://" + host + "/"
		if home != nil {
			go func() { // the page is there while Home Assistant thinks
				if _, err := home.client.States(ctx, d.b.Bindings); err != nil && ctx.Err() == nil {
					fmt.Fprintln(a.Err, printable([]string{home.explain(a, err)}))
				}
			}()
			handler = home.wrap(handler)
		}
		fmt.Fprintf(a.Err, "%s shows %s; Ctrl+C ends it\n", address, printable([]string{d.title()}))
		if !*quiet {
			openBrowser(ctx, address)
		}
		if err := serve(ctx, listener, onlyLocal(host, handler)); err != nil {
			return result{}, fault.Wrap(fault.IO, address, err)
		}
		return result{data: struct {
			Address string `json:"address"`
		}{address}, next: "nosquare status"}, nil
	})
}

// withSun adds the shade on the planned solar panels to the pages of the viewer. It takes a moment, so the page asks for
// it when the building is there.
func (a *app) withSun(store building.Reader, next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", next)
	mux.HandleFunc("GET /suns/building.json", func(w http.ResponseWriter, r *http.Request) {
		b, result, err := a.derive(r.Context(), store)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sun, err := planning.Sun(r.Context(), b, result.Geometry, a.lang)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(sun) // fails only when the browser has gone away
	})
	return mux
}

// onlyLocal refuses requests under another name, with which a web page could reach the server by a changed DNS entry,
// and those that a page from elsewhere sends or embeds. Opening a link to the page itself is fine.
func onlyLocal(host string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(host)
	allowed := []string{host, net.JoinHostPort("localhost", port)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(allowed, r.Host) {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		origin, site := r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")
		opened := r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document" && r.Method == http.MethodGet
		if origin != "" && origin != "http://"+r.Host || site != "" && site != "same-origin" && site != "none" && !opened {
			http.Error(w, "unknown origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", localPolicy)
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// localPolicy lets the page load from and send to this server only, and no other page put it into a frame.
const localPolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"connect-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// serve runs until the context ends.
func serve(ctx context.Context, listener net.Listener, handler http.Handler) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(grace)
	})
	err := server.Serve(listener)
	if !stop() {
		<-stopped
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// openBrowser is a convenience; the address is printed anyway.
func openBrowser(ctx context.Context, address string) {
	name, args := "xdg-open", []string{address}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", address}
	}
	c := exec.CommandContext(ctx, name, args...)
	c.Env = homeassistant.WithoutSettings(os.Environ()) // a browser and its children live on for days
	if c.Start() == nil {
		go func() { _ = c.Wait() }()
	}
}

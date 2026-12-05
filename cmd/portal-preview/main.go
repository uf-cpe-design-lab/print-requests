// Command portal-preview runs the public portal alone, with no Prusa Connect
// server, so its pages can be tried and styled. It keeps its records in a
// temporary folder and sends no mail: links show on the page.
//
//	go run ./cmd/portal-preview            # http://localhost:8090
//	go run ./cmd/portal-preview -seed      # with two sample requests
package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/uf-cpe-design-lab/print-requests/internal/fakematerials"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/uf-cpe-design-lab/print-requests/internal/app"
	"github.com/uf-cpe-design-lab/print-requests/internal/mail"
	"github.com/uf-cpe-design-lab/print-requests/internal/portal"
	"github.com/uf-cpe-design-lab/print-requests/internal/settings"
	"github.com/uf-cpe-design-lab/print-requests/internal/store"
)

func main() {
	port := flag.Int("port", 8090, "the port to listen on")
	dir := flag.String("data", "", "the data folder; empty makes a temporary one")
	seed := flag.Bool("seed", false, "add two sample requests")
	flag.Parse()

	if *dir == "" {
		tmp, err := os.MkdirTemp("", "portal-preview-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		*dir = tmp
	}

	st, err := store.Open(*dir, time.Now)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	values, _ := settings.Read(settings.Sent{
		ServiceName: "Example Makerspace", AllowedDomains: []string{"example.edu"}, RequireConfirmation: true,
		MaxUploadMiB: 100, MaxFiles: 10,
		Contact: "Questions: print@example.edu",
	})

	live := &settings.Live{}
	live.Set(values)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	logf := func(format string, args ...any) { fmt.Fprintf(os.Stderr, format, args...) }
	svc := &app.Service{Store: st, Mail: mail.New(ctx, live.Get, logf), Settings: live.Get, Log: logf, Calls: fakematerials.Stock(),
		PortalBase: func() string { return fmt.Sprintf("http://localhost:%d", *port) }}

	if *seed {
		for _, link := range seedRequests(svc, *dir) {
			fmt.Println("tracking link:", link)
		}
	}

	fmt.Printf("records in %s\n", *dir)

	if err := portal.New(svc).Serve(ctx, *port, logf); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func seedRequests(svc *app.Service, dir string) []string {
	write := func(name, body string) app.Upload {
		path := filepath.Join(dir, "tmp", name)
		_ = os.WriteFile(path, []byte(body), 0o600)

		return app.Upload{Name: name, Temp: path, Size: int64(len(body))}
	}

	var links []string

	first, err := svc.Submit(app.Submission{
		Name: "Alice Example", Email: "alice@example.edu", Accepted: true,
		Answers: map[string]any{"title": "Robot arm brackets", "group": "EEL4924 Team 7", "notes": "The holes are press fits for M3 inserts."},
		All:     map[string]any{"material": []any{"Prusament PLA Jet Black", "Prusament PLA Galaxy Black"}, "copies": "2"},
		Files: []app.Upload{write("bracket.stl", "solid bracket"),
			{Name: "knob.stl", Temp: write("knob.stl", "solid knob").Temp, Size: 10, Own: map[string]any{"infill": "40", "copies": "4"}}},
	})
	if err == nil {
		links = append(links, first.Link)
		_, _ = svc.Decide(first.Request.ID, "approved", "", "user:staff")
		_, _ = svc.Comment(first.Request.ID, "Looks good, it goes on the next black PLA plate.", true, "user:staff")
	}

	second, err := svc.Submit(app.Submission{
		Name: "Bob Bull", Email: "bob@example.edu", Accepted: true,
		Answers: map[string]any{"title": "Sensor housing"},
		All:     map[string]any{"material": []any{"Prusament PETG Clear"}, "layer_height": "0.20", "infill": "20", "supports": "buildplate"},
		Files:   []app.Upload{write("housing.3mf", "PK")},
	})
	if err == nil {
		links = append(links, second.Link)
	}

	return links
}

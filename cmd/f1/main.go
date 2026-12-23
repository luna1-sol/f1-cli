// Command f1 looks back at Formula 1 races in the terminal.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"golang.org/x/term"

	"f1-cli/internal/cli"
	"f1-cli/internal/fetch"
	"f1-cli/internal/render"
)

// version is set by scripts/build.sh.
var version = "dev"

const defaultWidth = 80

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], cli.Env{
		Client: fetch.New(fetch.Config{
			CacheDir: cacheDir(),
			Warn:     func(m string) { fmt.Fprintln(os.Stderr, "警告: "+m) },
		}),
		Now:     time.Now,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Style:   style(),
		Version: version,
	}))
}

// cacheDir returns the folder for saved data, or "" to save none. It does not
// fall back to the shared temporary folder, where other users could plant data.
func cacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "f1-cli")
}

func style() render.Style {
	fd := int(os.Stdout.Fd())
	st := render.Style{Width: defaultWidth}
	if w, _, err := term.GetSize(fd); err == nil && w > unusedColumns {
		st.Width = w - unusedColumns
	}
	st.Color = term.IsTerminal(fd) && os.Getenv("NO_COLOR") == "" && enableANSI()
	return st
}

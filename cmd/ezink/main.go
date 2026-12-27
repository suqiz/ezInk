package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"ezink/internal/buildinfo"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/media"
	"ezink/internal/publish"
	"ezink/internal/store"
	"ezink/internal/web"
	"golang.org/x/term"
)

const version = buildinfo.Version

func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "ezink:", e)
		os.Exit(1)
	}
}
func flags(name string) *flag.FlagSet { return flag.NewFlagSet(name, flag.ContinueOnError) }
func instanceFlag(f *flag.FlagSet) *string {
	return f.String("instance", ".local/ezink", "instance directory")
}
func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ezink <init|serve|build|media-backfill|import|export|backup|restore|version> [options]")
	}
	switch args[0] {
	case "media-backfill":
		f := flags("media-backfill")
		dir := instanceFlag(f)
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		abs, e := filepath.Abs(*dir)
		if e != nil {
			return e
		}
		lock, e := publish.InstanceLock(abs)
		if e != nil {
			return e
		}
		defer lock.Close()
		s, e := store.Open(abs)
		if e != nil {
			return e
		}
		defer s.Close()
		if e = media.Backfill(s); e != nil {
			return e
		}
		fmt.Println("Media derivatives verified")
		return nil
	case "backup":
		return backupCommand(args[1:])
	case "export":
		return exportCommand(args[1:])
	case "restore":
		return restoreCommand(args[1:])
	case "import":
		return importWordPress(args[1:])
	case "version":
		fmt.Printf("ezInk %s %s %s/%s\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					fmt.Println("revision", s.Value)
				}
			}
		}
		return nil
	case "init":
		f := flags("init")
		dir := instanceFlag(f)
		user := f.String("user", "admin", "administrator username")
		passfile := f.String("password-file", "", "file with administrator password, mode 0600")
		addr := f.String("addr", "127.0.0.1:8081", "loopback address")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return fmt.Errorf("unexpected arguments")
		}
		c := config.Config{Addr: *addr, BaseURL: "http://" + *addr, Mode: "preview"}
		if e := c.Validate(); e != nil {
			return e
		}
		password, e := readPassword(*passfile)
		if e != nil {
			return e
		}
		abs, e := filepath.Abs(*dir)
		if e != nil {
			return e
		}
		if e = instance.Init(abs, c, *user, password); e != nil {
			return e
		}
		fmt.Println("Initialized ezInk instance at", abs)
		return nil
	case "serve", "build":
		f := flags(args[0])
		dir := instanceFlag(f)
		var addr *string
		if args[0] == "serve" {
			addr = f.String("addr", "", "optional address matching instance configuration")
		}
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return fmt.Errorf("unexpected arguments")
		}
		abs, e := filepath.Abs(*dir)
		if e != nil {
			return e
		}
		c, e := config.Load(abs)
		if e != nil {
			return e
		}
		if addr != nil && *addr != "" && *addr != c.Addr {
			return fmt.Errorf("address must match config.toml; change both addr and base_url while stopped")
		}
		lock, e := publish.InstanceLock(abs)
		if e != nil {
			return e
		}
		defer lock.Close()
		s, e := store.Open(abs)
		if e != nil {
			return e
		}
		defer s.Close()
		if e = media.Backfill(s); e != nil {
			return fmt.Errorf("media backfill: %w", e)
		}
		p := &publish.Publisher{Store: s, Dir: abs, BaseURL: c.BaseURL}
		if e = p.Recover(); e != nil {
			return e
		}
		if args[0] == "build" {
			m, e := p.Build(publish.Change{})
			if e != nil {
				return e
			}
			fmt.Println("Built release", m.ID)
			return nil
		}
		if _, _, e = p.Current(); e != nil {
			return fmt.Errorf("no valid current release; run build: %w", e)
		}
		app, e := web.New(s, p, c)
		if e != nil {
			return e
		}
		listener, e := net.Listen("tcp", c.Addr)
		if e != nil {
			return fmt.Errorf("listen %s: %w", c.Addr, e)
		}
		server := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		go app.Performance.Run(ctx, abs)
		shutdownDone := make(chan error, 1)
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			shutdownDone <- server.Shutdown(shutdown)
		}()
		log.Printf("ezInk %s listening on %s for %s", c.Mode, c.Addr, c.BaseURL)
		e = server.Serve(listener)
		if e == http.ErrServerClosed {
			// Keep the database and instance lock alive while requests drain.
			return <-shutdownDone
		}
		return e
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
func readPassword(file string) (string, error) {
	if file != "" {
		info, e := os.Lstat(file)
		if e != nil {
			return "", e
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return "", fmt.Errorf("password file must be a regular file with no group or other permissions")
		}
		f, e := os.Open(file)
		if e != nil {
			return "", e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, 1025))
		if e != nil {
			return "", e
		}
		if len(b) > 1024 {
			return "", fmt.Errorf("password too long")
		}
		return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("use a terminal or --password-file with restricted permissions")
	}
	fmt.Fprint(os.Stderr, "Administrator password: ")
	a, e := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if e != nil {
		return "", e
	}
	fmt.Fprint(os.Stderr, "Confirm password: ")
	b, e := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if e != nil {
		return "", e
	}
	if string(a) != string(b) {
		return "", fmt.Errorf("passwords do not match")
	}
	return string(a), nil
}

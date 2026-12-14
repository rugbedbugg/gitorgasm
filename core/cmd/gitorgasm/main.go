// Command gitorgasm runs the API, worker, migration, and key rotation roles.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gitorgasm <api|worker|migrate|rotate-key|vapid-keys>")
		os.Exit(2)
	}
	role := os.Args[1]
	log := obs.NewLogger(role).With("app_version", version)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore default handling so a second one can force exit during drain.
	context.AfterFunc(ctx, stop)

	var err error
	switch role {
	case "api":
		err = runAPI(ctx, log)
	case "worker":
		err = runWorker(ctx, log)
	case "migrate":
		err = runMigrate(ctx, log)
	case "rotate-key":
		err = runRotateKey(ctx, log, os.Args[2:])
	case "vapid-keys":
		err = runVAPIDKeys(os.Stdout)
	default:
		err = fmt.Errorf("unknown role %q", role)
	}
	if err != nil {
		log.Error("exiting with error", "error", err)
		os.Exit(1)
	}
}

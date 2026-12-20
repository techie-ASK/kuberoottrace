package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/techie-ASK/kuberoottrace/internal/cli"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, version, nil)
	stop()
	os.Exit(code)
}

// Command waas does the data work of WaaS's workflows (see package cli).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/rollwright/waas/cmd/cli"
	"github.com/rollwright/waas/internal/actions"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli.Command().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "❌", err)
		_ = actions.Summary("## WaaS failed\n\n```\n" + err.Error() + "\n```")
		os.Exit(1)
	}
}

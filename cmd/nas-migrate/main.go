// Command nas-migrate imports legacy nasstatus.db history (dry-run by default).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/budstudio/nas-ecosystem/internal/migrate"
)

func main() {
	source := flag.String("source", "", "legacy nasstatus.db path (read-only)")
	destDir := flag.String("dest-dir", "/var/lib", "directory containing nas-network and nas-storage state")
	networkDB := flag.String("network-db", "", "override network.db path")
	storageDB := flag.String("storage-db", "", "override storage.db path")
	apply := flag.Bool("apply", false, "write the imported rows (default: dry-run)")
	flag.Parse()

	if *source == "" {
		fmt.Fprintln(os.Stderr, "usage: nas-migrate --source <nasstatus.db> [--apply] [--dest-dir /var/lib]")
		os.Exit(2)
	}
	if *networkDB == "" {
		*networkDB = filepath.Join(*destDir, "nas-network", "network.db")
	}
	if *storageDB == "" {
		*storageDB = filepath.Join(*destDir, "nas-storage", "storage.db")
	}

	res, err := migrate.Run(context.Background(), migrate.Options{
		Source: *source, NetworkDB: *networkDB, StorageDB: *storageDB, Apply: *apply,
	})
	fmt.Print(res.Summary())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

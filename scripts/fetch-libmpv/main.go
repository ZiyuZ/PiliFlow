// Command fetch-libmpv downloads, verifies, and extracts PiliFlow's slim LGPL
// Windows x86_64 libmpv-2.dll into .local/bin for local development.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
)

func main() {
	outDir := flag.String("out", ".local/bin", "output directory for libmpv-2.dll and license files")
	force := flag.Bool("force", false, "re-download even if libmpv-2.dll already exists in -out")
	flag.Parse()

	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "fetch-libmpv: unexpected arguments: %s\n", strings.Join(flag.Args(), " "))
		os.Exit(1)
	}

	if *force {
		_ = os.Remove(filepath.Join(*outDir, "libmpv-2.dll"))
	} else if installer.HasLibMPV(*outDir) {
		info, _ := os.Stat(filepath.Join(*outDir, "libmpv-2.dll"))
		fmt.Printf("libmpv already present: %s (%.2f MiB), skipping (use -force to re-download)\n",
			filepath.Join(*outDir, "libmpv-2.dll"), float64(info.Size())/(1<<20))
		return
	}

	src := installer.DefaultMPVSource()
	fmt.Printf("downloading %s\n", src.ArchiveURL)
	var lastPct int64 = -1
	err := installer.EnsureLibMPV(context.Background(), *outDir, src, func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := done * 100 / total
		if pct >= lastPct+20 || done == total {
			lastPct = pct
			fmt.Printf("  %3d%% (%.2f / %.2f MiB)\n", pct, float64(done)/(1<<20), float64(total)/(1<<20))
		}
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "fetch-libmpv: %v\n", err)
		os.Exit(1)
	}
	info, err := os.Stat(filepath.Join(*outDir, "libmpv-2.dll"))
	if err == nil {
		fmt.Printf("ready: %s (%.2f MiB)\n", filepath.Join(*outDir, "libmpv-2.dll"), float64(info.Size())/(1<<20))
	}
}

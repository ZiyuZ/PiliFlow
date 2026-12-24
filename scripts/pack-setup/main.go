// Command pack-setup appends a Brotli-compressed tar payload to a pure stub
// executable and writes the self-extracting PiliFlow setup executable. It is
// pure Go (no CGO, no NSIS, no PowerShell) so it runs identically on Windows,
// macOS, and Linux CI.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
)

func main() {
	stubPath := flag.String("stub", "", "path to the pure stub executable (for example PiliFlow.exe)")
	sourceDir := flag.String("src", "", "directory whose files are packed into the setup payload")
	outPath := flag.String("out", "", "output path for the packaged setup executable")
	quality := flag.Int("quality", 11, "Brotli compression quality (1-11, default 11)")
	flag.Parse()

	if flag.NArg() > 0 {
		fatalf("unexpected arguments: %s", strings.Join(flag.Args(), " "))
	}
	if *stubPath == "" || *sourceDir == "" || *outPath == "" {
		flag.Usage()
		fatalf("-stub, -src and -out are required")
	}

	stubInfo, err := os.Stat(*stubPath)
	if err != nil {
		fatalf("stat stub %s: %v", *stubPath, err)
	}
	if !stubInfo.Mode().IsRegular() {
		fatalf("stub %s is not a regular file", *stubPath)
	}

	trailer, err := installer.PackSFX(*stubPath, *sourceDir, *outPath, *quality)
	if err != nil {
		fatalf("%v", err)
	}
	outInfo, err := os.Stat(*outPath)
	if err != nil {
		fatalf("stat output %s: %v", *outPath, err)
	}

	var ratio float64
	if trailer.UncompressedSize > 0 {
		ratio = float64(trailer.PayloadSize) / float64(trailer.UncompressedSize) * 100
	}
	fmt.Printf("stub exe:               %s (%s)\n", *stubPath, formatBytes(stubInfo.Size()))
	fmt.Printf("payload uncompressed:   %s\n", formatBytes(trailer.UncompressedSize))
	fmt.Printf("payload compressed:     %s\n", formatBytes(trailer.PayloadSize))
	fmt.Printf("compression ratio:      %.1f%% (%.2fx)\n", ratio, compressionFactor(trailer.UncompressedSize, trailer.PayloadSize))
	fmt.Printf("output setup exe:       %s (%s)\n", *outPath, formatBytes(outInfo.Size()))
}

func compressionFactor(uncompressed, compressed int64) float64 {
	if compressed <= 0 {
		return 0
	}
	return float64(uncompressed) / float64(compressed)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	div, exp := int64(unit), 0
	for value := n / unit; value >= unit; value /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB (%d bytes)", float64(n)/float64(div), "KMGTPE"[exp], n)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "pack-setup: "+format+"\n", args...)
	os.Exit(1)
}

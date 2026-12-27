// Command package builds the single Windows release asset.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./scripts/package <version>")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func build(version string) error {
	const output = "build/release"
	if err := os.MkdirAll(output, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("build", "bootstrap-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	compile := func(dir, tag string) (*os.File, error) {
		cmd := exec.Command("go", "tool", "mygo", "build", "-platform", "windows/amd64", "-skip-installer", "-version", version, "-o", dir)
		cmd.Env = append(os.Environ(), "GOFLAGS=-tags="+tag)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, err
		}
		return os.Open(filepath.Join(dir, "windows-amd64", "PiliFlow.exe"))
	}
	app, err := compile("build", "release")
	if err != nil {
		return err
	}
	defer app.Close()
	stub, err := compile(tmp, "bootstrap")
	if err != nil {
		return err
	}
	defer stub.Close()
	dst, err := os.CreateTemp(tmp, "package-*")
	if err != nil {
		return err
	}
	fmt.Println("Compressing PiliFlow.exe")
	if err := errors.Join(bundle.Write(dst, stub, app), dst.Close()); err != nil {
		return err
	}
	return os.Rename(dst.Name(), filepath.Join(output, "PiliFlow.exe"))
}

//go:build bootstrap

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
	"golang.org/x/sys/windows"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 1 {
			msg, _ := windows.UTF16PtrFromString(err.Error())
			title, _ := windows.UTF16PtrFromString("PiliFlow")
			windows.MessageBox(0, msg, title, windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Stage on the same volume so portable mode only needs a rename.
	dir, err := os.MkdirTemp(filepath.Dir(exe), ".piliflow-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	staged := filepath.Join(dir, "setup.exe")
	defer os.Remove(staged)
	src, err := os.Open(exe)
	if err != nil {
		return err
	}
	err = bundle.Extract(src, staged)
	src.Close()
	if err != nil {
		return err
	}

	wizard := exec.Command(staged, append([]string{"--first-run"}, args...)...)
	wizard.Stdout, wizard.Stderr = os.Stdout, os.Stderr
	err = wizard.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != bundle.PortableExit {
		return err
	}
	if err := bundle.ApplyInPlace(exe, staged); err != nil {
		return err
	}
	// Forward launch options after either the wizard or a scripted deployment.
	if !slices.Contains(args, "--portable") {
		args = append(args, "--portable")
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}

//go:build !windows || (!amd64 && !arm64)

package mpv

import "github.com/ZiyuZ/PiliFlow/internal/player"

type Backend struct{ player.Backend }

func FindLibrary() (string, error) { return "", ErrUnsupported }
func FileVersion(string) string    { return "" }

func New(Config) (*Backend, error) { return nil, ErrUnsupported }

func (b *Backend) SetHWDec(string) error      { return ErrUnsupported }
func (b *Backend) SetRenderViewport(int, int) {}
func (b *Backend) SetVideoHidden(bool)        {}

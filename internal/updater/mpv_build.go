package updater

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/version"
)

// MPVBuild distinguishes packaging revisions of the same mpv release.
type MPVBuild struct {
	Version  string
	Revision int
}

func (b MPVBuild) String() string {
	if b.Revision == 0 {
		return b.Version
	}
	return fmt.Sprintf("%s-r%d", b.Version, b.Revision)
}

func ParseMPVTag(tag string) MPVBuild {
	var major, minor, patch, rev int
	if _, err := fmt.Sscanf(tag, "libmpv-slim-%d.%d.%d-r%d", &major, &minor, &patch, &rev); err != nil || min(major, minor, patch) < 0 || rev < 1 {
		return MPVBuild{}
	}
	b := MPVBuild{fmt.Sprintf("%d.%d.%d", major, minor, patch), rev}
	if "libmpv-slim-"+b.String() != tag {
		return MPVBuild{}
	}
	return b
}

func (b MPVBuild) NewerThan(other MPVBuild) bool {
	if c := version.Compare(b.Version, other.Version); c != 0 {
		return c > 0
	}
	return b.Revision > other.Revision
}

func (b MPVBuild) Source() installer.MPVSource {
	base := version.ReleasesURL + "/download/libmpv-slim-" + b.String() + "/"
	if base+installer.MPVArchiveName == installer.DefaultMPVArchiveURL {
		return installer.DefaultMPVSource()
	}
	return installer.MPVSource{ArchiveURL: base + installer.MPVArchiveName, ChecksumURL: base + path.Base(installer.DefaultMPVChecksumURL)}
}

// Read the build revision only if it describes the installed DLL.
func InstalledMPVBuild(dll, fileVersion string) MPVBuild {
	local := MPVBuild{Version: version.Normalize(fileVersion)}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(dll), "libmpv.license"))
	if err != nil {
		return local
	}
	for line := range strings.Lines(string(data)) {
		if tag, ok := strings.CutPrefix(line, "Engine tag:"); ok {
			if b := ParseMPVTag(strings.TrimSpace(tag)); b.Version != "" && b.Version == local.Version {
				return b
			}
		}
	}
	return local
}

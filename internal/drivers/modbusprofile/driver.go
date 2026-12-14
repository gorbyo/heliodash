// Package modbusprofile implements the generic "modbus" driver: a device
// described entirely by a YAML profile of Modbus registers. It needs no Go
// code per device, but offers no vendor features such as write unlocking,
// clock control or storm charge.
package modbusprofile

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/gorbyo/solargo/internal/driver"
	"github.com/gorbyo/solargo/internal/registers"
)

// Name is the registry name of this driver.
const Name = "modbus"

const fileExt = ".yaml"

//go:embed profiles/*.yaml
var builtin embed.FS

var (
	dirMu sync.RWMutex
	dir   string
)

func init() {
	driver.Register(Name, func(profile string) (driver.Driver, error) {
		return Open(profile)
	})
	driver.RegisterProfiles(Name, Profiles)
}

// SetDir sets the directory searched for user profiles. A profile there
// takes precedence over a built-in profile of the same name.
func SetDir(path string) {
	dirMu.Lock()
	defer dirMu.Unlock()
	dir = path
}

// Dir returns the directory searched for user profiles.
func Dir() string {
	dirMu.RLock()
	defer dirMu.RUnlock()
	return dir
}

// Driver is a device described by a profile.
type Driver struct {
	name    string
	profile *Profile
}

var (
	_ driver.Driver      = (*Driver)(nil)
	_ driver.ReadPlanner = (*Driver)(nil)
)

// Open loads the profile called name, from the user directory or the
// built-in profiles. Names are file names without the .yaml extension;
// paths are refused, so that a configuration change cannot read files
// outside the profile directory.
func Open(name string) (*Driver, error) {
	normalized, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	data, source, err := readProfile(normalized)
	if err != nil {
		return nil, err
	}
	profile, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("modbus profile %s (%s): %w", normalized, source, err)
	}
	return &Driver{name: normalized, profile: profile}, nil
}

func normalizeName(name string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	trimmed = strings.TrimSuffix(strings.TrimSuffix(trimmed, ".yaml"), ".yml")
	if trimmed == "" {
		return "", fmt.Errorf("device.inverter_type must name a Modbus profile; available: %s", availableText())
	}
	valid := !strings.HasPrefix(trimmed, ".")
	for _, r := range trimmed {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			valid = false
		}
	}
	if !valid {
		return "", fmt.Errorf("modbus profile %q: use a profile name, not a path", name)
	}
	return trimmed, nil
}

func readProfile(name string) ([]byte, string, error) {
	if userDir := Dir(); userDir != "" {
		for _, ext := range []string{fileExt, ".yml"} {
			path := filepath.Join(userDir, name+ext)
			data, err := os.ReadFile(path)
			if err == nil {
				return data, path, nil
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return nil, "", fmt.Errorf("read modbus profile %s: %w", path, err)
			}
		}
	}
	data, err := builtin.ReadFile("profiles/" + name + fileExt)
	if err == nil {
		return data, "built-in", nil
	}
	return nil, "", fmt.Errorf("modbus profile %q not found; available: %s", name, availableText())
}

// Profiles lists the profiles that can be opened: built-in ones and the
// files in the user directory, sorted by name.
func Profiles() []string {
	names := map[string]struct{}{}
	if entries, err := fs.ReadDir(builtin, "profiles"); err == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), fileExt) {
				names[strings.TrimSuffix(entry.Name(), fileExt)] = struct{}{}
			}
		}
	}
	if userDir := Dir(); userDir != "" {
		if entries, err := os.ReadDir(userDir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				base := entry.Name()
				for _, ext := range []string{fileExt, ".yml"} {
					if strings.HasSuffix(base, ext) {
						if name, err := normalizeName(base); err == nil {
							names[name] = struct{}{}
						}
					}
				}
			}
		}
	}

	list := make([]string, 0, len(names))
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

func availableText() string {
	list := Profiles()
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

func (d *Driver) Name() string    { return Name }
func (d *Driver) Profile() string { return d.name }

func (d *Driver) Info() driver.Info {
	return driver.Info{Manufacturer: d.profile.Manufacturer, Model: d.profile.Model, Kind: d.profile.Kind}
}

// Catalog returns a copy of the profile's points.
func (d *Driver) Catalog() []registers.Register {
	return append([]registers.Register(nil), d.profile.Catalog...)
}

func (d *Driver) CriticalFastIDs() []string {
	return append([]string(nil), d.profile.CriticalFast...)
}

// MaxReadGap returns the profile's max_read_gap.
func (d *Driver) MaxReadGap() uint16 { return d.profile.MaxReadGap }

// Features is empty: profiles describe data points only.
func (d *Driver) Features() []driver.Feature { return nil }

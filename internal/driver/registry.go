package driver

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// DefaultName is the driver used when the configuration does not name one,
// which keeps configurations written before drivers existed working.
const DefaultName = "srne"

// Factory creates a driver for a configured profile. It must reject unknown
// profiles with a user-facing error.
type Factory func(profile string) (Driver, error)

// ProfileLister lists the profiles a driver can open right now. Drivers
// whose profiles come from files may return a different list on each call.
type ProfileLister func() []string

// Available describes a registered driver and its profiles, for selection in
// a user interface.
type Available struct {
	Name     string   `json:"name"`
	Profiles []string `json:"profiles"`
}

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
	listers    = map[string]ProfileLister{}
)

// Register makes a driver available under name. It is meant to be called from
// the driver package's init function and panics on duplicate names.
func Register(name string, factory Factory) {
	name = normalizeName(name)
	if name == "" || factory == nil {
		panic("driver: Register requires a name and a factory")
	}

	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[name]; exists {
		panic(fmt.Sprintf("driver: %q is already registered", name))
	}
	registry[name] = factory
}

// RegisterProfiles sets the profile lister of a registered driver. Drivers
// without one are listed with no profiles.
func RegisterProfiles(name string, lister ProfileLister) {
	name = normalizeName(name)
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[name]; !exists {
		panic(fmt.Sprintf("driver: %q is not registered", name))
	}
	listers[name] = lister
}

// List describes every registered driver, sorted by name.
func List() []Available {
	names := Names()
	registryMu.RLock()
	lookup := make(map[string]ProfileLister, len(listers))
	for name, lister := range listers {
		lookup[name] = lister
	}
	registryMu.RUnlock()

	list := make([]Available, 0, len(names))
	for _, name := range names {
		profiles := []string{}
		if lister := lookup[name]; lister != nil {
			profiles = append(profiles, lister()...)
		}
		list = append(list, Available{Name: name, Profiles: profiles})
	}
	return list
}

// Open creates the driver registered under name for profile. An empty name
// selects DefaultName.
func Open(name, profile string) (Driver, error) {
	name = normalizeName(name)
	if name == "" {
		name = DefaultName
	}

	registryMu.RLock()
	factory, ok := registry[name]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("device.driver %q is not supported; available: %s", name, strings.Join(Names(), ", "))
	}
	return factory(profile)
}

// Names lists the registered driver names in sorted order.
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func normalizeName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

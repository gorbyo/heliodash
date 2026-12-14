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

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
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

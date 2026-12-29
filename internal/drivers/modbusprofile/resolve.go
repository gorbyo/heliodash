// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package modbusprofile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/gorbyo/heliodash/internal/driver"
	"github.com/gorbyo/heliodash/internal/registers"
)

// maxExtendsDepth bounds a chain of bases, well above any real profile.
const maxExtendsDepth = 8

// renamedProfiles maps the names of built-in profiles before v0.7.0 to
// their vendor/model names, for the error that refuses an old name. The
// SRNE ones were profiles of the srne driver.
var renamedProfiles = map[string]string{
	"asp":                  "srne/asp",
	"asp_sh3":              "srne/asp_sh3",
	"hesp_sh3":             "srne/hesp_sh3",
	"eastron_sdm120":       "eastron/sdm120",
	"rfn_bms":              "rfn/bms",
	"seplos_bms_v3":        "seplos/bms_v3",
	"seplos_bms_v3_system": "seplos/bms_v3_system",
}

// loader reads the file of a profile by its normalized vendor/model name and
// says where it came from.
type loader func(name string) ([]byte, string, error)

// normalizeName checks a profile name and returns it in lower case without
// a file extension. A name is vendor/model, each part of a-z, 0-9, _ and -,
// so that a configuration cannot reach files outside the profile folders.
func normalizeName(name string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	trimmed = strings.TrimSuffix(strings.TrimSuffix(trimmed, ".yaml"), ".yml")
	if trimmed == "" {
		return "", fmt.Errorf("a profile must be named; available: %s", availableText())
	}
	if !strings.Contains(trimmed, "/") {
		if renamed, ok := renamedProfiles[trimmed]; ok {
			return "", fmt.Errorf("profile %q is now called %q", trimmed, renamed)
		}
		if validPart(trimmed) {
			return "", fmt.Errorf("profile %q: profile names are vendor/model, such as srne/asp; a profile of your own goes into profiles/<vendor>/%s.yaml", trimmed, trimmed)
		}
	}
	vendor, model, ok := strings.Cut(trimmed, "/")
	if !ok || !validPart(vendor) || !validPart(model) {
		return "", fmt.Errorf("profile %q: use a vendor/model name, not a path", name)
	}
	return trimmed, nil
}

// LegacyName returns the profile name that replaces a device's driver and
// profile from before v0.7.0, for the error that refuses a configuration
// that still names a driver.
func LegacyName(driverName, profile string) string {
	driverName = strings.ToLower(strings.TrimSpace(driverName))
	name := strings.ToLower(strings.TrimSpace(profile))
	if driverName == "srne" && name == "" {
		name = "asp"
	}
	if renamed, ok := renamedProfiles[name]; ok {
		return renamed
	}
	if name == "" {
		return "<vendor>/<model>"
	}
	if !strings.Contains(name, "/") {
		return "<vendor>/" + name
	}
	return name
}

func validPart(part string) bool {
	if part == "" {
		return false
	}
	for _, r := range part {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// qualify turns the extends of a profile of vendor into a full name: a name
// without a vendor is a model of the same vendor.
func qualify(extends, vendor string) (string, error) {
	name := strings.TrimSpace(extends)
	if !strings.Contains(name, "/") {
		if vendor == "" {
			return "", fmt.Errorf("extends %q must name vendor/model", extends)
		}
		name = vendor + "/" + name
	}
	return normalizeName(name)
}

func vendorOf(name string) string {
	vendor, _, _ := strings.Cut(name, "/")
	return vendor
}

// errNotFound reports a profile that is neither a user nor a built-in one.
var errNotFound = errors.New("profile not found")

// readProfile reads a profile from the user directory or, if it is not
// there, from the built-in profiles.
func readProfile(name string) ([]byte, string, error) {
	data, source, err := findProfile(name)
	if errors.Is(err, errNotFound) {
		return nil, "", fmt.Errorf("profile %q not found; available: %s", name, availableText())
	}
	return data, source, err
}

// findProfile is readProfile without the list of available profiles in its
// error, for Profiles, which builds that list.
func findProfile(name string) ([]byte, string, error) {
	vendor, model, _ := strings.Cut(name, "/")
	// Callers pass names checked by normalizeName; check again here, where
	// the name becomes a path, so that it cannot leave the directories.
	if !validPart(vendor) || !validPart(model) || strings.Contains(name, "..") {
		return nil, "", errNotFound
	}
	if data, path, err := readUser(vendor, model); err != nil || path != "" {
		return data, path, err
	}
	return readBuiltin(vendor, model)
}

// readUser reads a profile from the user directory; its path is empty when
// it is not there.
func readUser(vendor, model string) ([]byte, string, error) {
	userDir := Dir()
	if userDir == "" {
		return nil, "", nil
	}
	for _, ext := range []string{fileExt, ".yml"} {
		rel := filepath.Join(vendor, model+ext)
		if !filepath.IsLocal(rel) {
			return nil, "", errNotFound
		}
		path := filepath.Join(userDir, rel)
		data, err := os.ReadFile(path)
		if err == nil {
			return data, path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, "", fmt.Errorf("read profile %s: %w", path, err)
		}
	}
	return nil, "", nil
}

func readBuiltin(vendor, model string) ([]byte, string, error) {
	data, err := builtin.ReadFile(path.Join("profiles", vendor, model+fileExt))
	if err != nil {
		return nil, "", errNotFound
	}
	return data, "built-in", nil
}

// resolve applies the bases of file, a profile of vendor. chain holds the
// names of the profiles that extend it, to refuse a cycle.
func resolve(file File, vendor string, load loader, chain []string) (merged, error) {
	result, err := applyBases(file, vendor, load, chain)
	if err == nil && file.ReadOnly {
		result.dropWrites()
	}
	return result, err
}

func applyBases(file File, vendor string, load loader, chain []string) (merged, error) {
	own, ownComputes, err := file.points()
	if err != nil {
		return merged{}, err
	}
	result := merged{
		manufacturer:    file.Manufacturer,
		model:           file.Model,
		description:     file.Description,
		kind:            file.Kind,
		protocol:        file.Protocol,
		abstract:        file.Abstract,
		catalog:         own,
		criticalFast:    file.CriticalFast,
		maxReadWords:    file.MaxReadWords,
		maxReadGap:      file.MaxReadGap,
		requestPauseMS:  file.RequestPauseMS,
		writePrepare:    file.WritePrepare,
		writeRules:      file.WriteRules,
		writeConditions: file.WriteConditions,
		clock:           file.Clock,
		gridCharge:      file.GridCharge,
		batteryFull:     file.BatteryFull,
		groupMembers:    file.GroupMembers,
		singleBattery:   file.SingleBattery,
		faults:          file.Faults,
		computes:        ownComputes,
	}
	if file.Extends == "" {
		if len(file.Remove) > 0 {
			return merged{}, errors.New("remove needs extends")
		}
		return result, nil
	}

	name, err := qualify(file.Extends, vendor)
	if err != nil {
		return merged{}, err
	}
	for _, seen := range chain {
		if seen == name {
			return merged{}, fmt.Errorf("extends makes a cycle: %s -> %s", strings.Join(chain, " -> "), name)
		}
	}
	if len(chain) >= maxExtendsDepth {
		return merged{}, fmt.Errorf("extends goes deeper than %d profiles", maxExtendsDepth)
	}
	data, source, err := load(name)
	if err != nil {
		return merged{}, fmt.Errorf("extends: %w", err)
	}
	baseFile, err := decodeFile(data)
	if err != nil {
		return merged{}, fmt.Errorf("extends %s (%s): %w", name, source, err)
	}
	base, err := resolve(baseFile, vendorOf(name), load, append(chain, name))
	if err != nil {
		return merged{}, fmt.Errorf("extends %s (%s): %w", name, source, err)
	}

	catalog, err := mergePoints(base.catalog, file.Remove, own)
	if err != nil {
		return merged{}, err
	}
	result.catalog = catalog
	result.manufacturer = firstNonEmpty(file.Manufacturer, base.manufacturer)
	result.model = firstNonEmpty(file.Model, base.model)
	result.description = firstNonEmpty(file.Description, base.description)
	result.kind = firstNonEmpty(file.Kind, base.kind)
	result.protocol = firstNonEmpty(file.Protocol, base.protocol)
	result.singleBattery = file.SingleBattery || base.singleBattery
	if file.CriticalFast == nil {
		result.criticalFast = base.criticalFast
	}
	if file.MaxReadWords == nil {
		result.maxReadWords = base.maxReadWords
	}
	if file.MaxReadGap == nil {
		result.maxReadGap = base.maxReadGap
	}
	if file.RequestPauseMS == nil {
		result.requestPauseMS = base.requestPauseMS
	}
	if file.WritePrepare == nil {
		result.writePrepare = base.writePrepare
	}
	if file.WriteRules == nil {
		result.writeRules = base.writeRules
	}
	if file.WriteConditions == nil {
		result.writeConditions = base.writeConditions
	}
	if file.Clock == nil {
		result.clock = base.clock
	}
	if file.GridCharge == nil {
		result.gridCharge = base.gridCharge
	}
	if file.GroupMembers == nil {
		result.groupMembers = base.groupMembers
	}
	if file.BatteryFull == nil {
		result.batteryFull = base.batteryFull
	}
	if file.Faults == nil {
		for _, fault := range base.faults {
			if !slices.Contains(file.Remove, fault.Point) {
				result.faults = append(result.faults, fault)
			}
		}
	}
	// A point of the child replaces the base's compute with its own, or
	// with none; removed points lose theirs.
	result.computes = map[string]Compute{}
	for id, compute := range base.computes {
		result.computes[id] = compute
	}
	for _, reg := range own {
		delete(result.computes, reg.ID)
	}
	for id, compute := range ownComputes {
		result.computes[id] = compute
	}
	for _, id := range file.Remove {
		delete(result.computes, strings.TrimSpace(id))
	}
	return result, nil
}

// mergePoints starts from the base's points without the removed ones; a
// point of the child with the ID of a base point replaces it in place, and
// the other points of the child follow the base's.
func mergePoints(base []registers.Register, remove []string, own []registers.Register) ([]registers.Register, error) {
	inBase := make(map[string]struct{}, len(base))
	for _, reg := range base {
		inBase[reg.ID] = struct{}{}
	}
	replacement := make(map[string]registers.Register, len(own))
	for _, reg := range own {
		replacement[reg.ID] = reg
	}
	removed := make(map[string]struct{}, len(remove))
	for _, id := range remove {
		id = strings.TrimSpace(id)
		if _, ok := inBase[id]; !ok {
			return nil, fmt.Errorf("remove lists %q, which the base does not have", id)
		}
		if _, ok := replacement[id]; ok {
			return nil, fmt.Errorf("point %q is both removed and defined", id)
		}
		if _, dup := removed[id]; dup {
			return nil, fmt.Errorf("remove lists %q twice", id)
		}
		removed[id] = struct{}{}
	}

	catalog := make([]registers.Register, 0, len(base)+len(own))
	for _, reg := range base {
		if _, gone := removed[reg.ID]; gone {
			continue
		}
		if child, ok := replacement[reg.ID]; ok {
			reg = child
		}
		catalog = append(catalog, reg)
	}
	for _, reg := range own {
		if _, ok := inBase[reg.ID]; !ok {
			catalog = append(catalog, reg)
		}
	}
	return catalog, nil
}

// Profiles lists the profiles that can be selected for a device: built-in
// ones and the files in the user directory, without abstract ones, sorted
// by name.
func Profiles() []string {
	names := map[string]bool{}
	for _, name := range builtinNames() {
		names[name] = true
	}
	if userDir := Dir(); userDir != "" {
		for _, name := range userNames(userDir) {
			names[name] = true
		}
	}

	list := make([]string, 0, len(names))
	for name := range names {
		data, _, err := findProfile(name)
		if err == nil && isAbstract(data) {
			continue
		}
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

// UserSource returns the text of a profile in the user directory, or "" for
// a built-in one.
func UserSource(name string) string {
	data, source, err := findProfile(name)
	if err != nil || source == "built-in" {
		return ""
	}
	return string(data)
}

func builtinNames() []string {
	var names []string
	vendors, err := fs.ReadDir(builtin, "profiles")
	if err != nil {
		return nil
	}
	for _, vendor := range vendors {
		if !vendor.IsDir() {
			continue
		}
		files, err := fs.ReadDir(builtin, path.Join("profiles", vendor.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			if model, ok := strings.CutSuffix(file.Name(), fileExt); ok {
				if name, err := normalizeName(vendor.Name() + "/" + model); err == nil {
					names = append(names, name)
				}
			}
		}
	}
	return names
}

func userNames(userDir string) []string {
	var names []string
	vendors, err := os.ReadDir(userDir)
	if err != nil {
		return nil
	}
	for _, vendor := range vendors {
		// Names are lower case, and a folder or file in another case
		// could not be opened by its name.
		if !vendor.IsDir() || vendor.Name() != strings.ToLower(vendor.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(userDir, vendor.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			base := file.Name()
			if file.IsDir() || base != strings.ToLower(base) || !(strings.HasSuffix(base, fileExt) || strings.HasSuffix(base, ".yml")) {
				continue
			}
			if name, err := normalizeName(vendor.Name() + "/" + base); err == nil {
				names = append(names, name)
			}
		}
	}
	return names
}

// isAbstract reads only the abstract key, so that a profile with other
// errors is still listed and reports them when it is opened.
func isAbstract(data []byte) bool {
	var head struct {
		Abstract bool `yaml:"abstract"`
	}
	return yaml.Unmarshal(data, &head) == nil && head.Abstract
}

// Info describes a profile that can be selected for a device.
type Info struct {
	Name         string      `json:"name"`
	Manufacturer string      `json:"manufacturer"`
	Model        string      `json:"model"`
	Kind         driver.Kind `json:"kind"`
	// SingleBattery is set for a battery that cannot be chosen as a group.
	SingleBattery bool `json:"singleBattery,omitempty"`
	// Own is set for a profile in the user directory.
	Own bool `json:"own,omitempty"`
}

// Infos describes the profiles Profiles lists. A profile that does not
// load is listed by name only, so that it can still be chosen and report
// its error.
func Infos() []Info {
	names := Profiles()
	infos := make([]Info, 0, len(names))
	for _, name := range names {
		info := Info{Name: name, Kind: driver.KindOther, Own: UserSource(name) != ""}
		if d, err := Open(name); err == nil {
			info.Manufacturer, info.Model, info.Kind = d.profile.Manufacturer, d.profile.Model, d.profile.Kind
			info.SingleBattery = d.profile.SingleBattery
		}
		infos = append(infos, info)
	}
	return infos
}

func availableText() string {
	list := Profiles()
	if len(list) == 0 {
		return "none"
	}
	return strings.Join(list, ", ")
}

// ParseFile reads and validates the profile file at path, outside the
// profile folders, as "heliodash profile check" does. The folder it is in
// names its vendor; a base it extends is looked up first next to it, then
// as Open looks up profiles.
func ParseFile(filePath string) (*Profile, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(filePath)
	vendor := strings.ToLower(filepath.Base(dir))
	if !validPart(vendor) {
		vendor = ""
	}
	load := func(name string) ([]byte, string, error) {
		if v, model, _ := strings.Cut(name, "/"); vendor != "" && v == vendor {
			for _, ext := range []string{fileExt, ".yml"} {
				sibling := filepath.Join(dir, model+ext)
				if data, err := os.ReadFile(sibling); err == nil {
					return data, sibling, nil
				}
			}
		}
		return readProfile(name)
	}
	return parse(data, vendor, load)
}

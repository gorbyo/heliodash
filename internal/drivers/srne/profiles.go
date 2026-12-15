package srne

import (
	"errors"
	"strings"

	"github.com/gorbyo/solargo/internal/registers"
)

// Supported SRNE hardware profiles.
const (
	// ProfileASP covers the ASF and ASP single-phase off-grid inverters,
	// which report the AC phase as phase C and use a 48 V battery. The
	// names of the former single_phase profile select it.
	ProfileASP = "asp"
	// ProfileASPSH3 covers the ASP SH3 three-phase inverters, sold also as
	// SPI H3P: the same hardware, with the same datasheet and manual. The
	// names of the former spi_h3p profile select it.
	ProfileASPSH3  = "asp_sh3"
	ProfileHESPSH3 = "hesp_sh3"
)

// Profiles lists the canonical SRNE profile names.
func Profiles() []string {
	return []string{ProfileASP, ProfileASPSH3, ProfileHESPSH3}
}

// NormalizeProfile resolves a configured profile name, including legacy
// aliases, to its canonical form. An empty name selects the ASP profile.
func NormalizeProfile(profile string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "", "asp", "asf", "asf_asp", "asp_asf", "asf-asp", "asp-asf",
		// The removed single_phase profile read the AC phase from phase A,
		// which ASF and ASP models leave at zero; its names select asp.
		"single_phase", "single-phase", "single", "1p":
		return ProfileASP, nil
	case "asp_sh3", "asp-sh3", "spi_h3p", "spi-h3p", "spi",
		"three_phase", "three-phase", "three", "3p":
		return ProfileASPSH3, nil
	case "hesp_sh3", "hesp-sh3", "hesp":
		return ProfileHESPSH3, nil
	default:
		return "", errors.New("device.inverter_type must be asp, asp_sh3, or hesp_sh3")
	}
}

func isThreePhase(profile string) bool {
	return profile == ProfileASPSH3 || profile == ProfileHESPSH3
}

// catalogForProfile returns the register catalog of a canonical profile.
func catalogForProfile(profile string) []registers.Register {
	catalog := baseCatalog()
	switch {
	case profile == ProfileASPSH3:
		catalog = aspSH3Catalog(catalog)
	case profile == ProfileHESPSH3:
		catalog = threePhaseCatalog(catalog, true)
	case profile == ProfileASP:
		catalog = aspCatalog(catalog)
	}
	catalog = withCanonical(catalog)
	if profile == ProfileASP {
		catalog = aspGridImportCanonical(catalog)
	}
	return withSections(catalog)
}

// criticalFastIDs lists the fast-group registers that are read on every fast
// poll cycle of a canonical profile.
func criticalFastIDs(profile string) []string {
	ids := []string{
		"battery_soc",
		"battery_voltage",
		"battery_current",
		// In BMS charge-limit mode this value can change dynamically and
		// directly caps usable PV charging power.
		"maximum_charge_current",
	}
	if profile == ProfileASP {
		// Grid voltage and current show whether the grid is present.
		return append(ids,
			"pv1_voltage", "pv1_current", "pv1_power",
			"pv2_voltage", "pv2_current", "pv2_power",
			"load_power", "grid_voltage", "grid_current")
	}
	if !isThreePhase(profile) {
		return append(ids, "pv_voltage", "pv_current", "pv_power", "load_power")
	}
	return append(ids,
		"pv1_voltage", "pv1_current", "pv1_power",
		"pv2_voltage", "pv2_current", "pv2_power",
		"grid_voltage_phase_a", "grid_voltage_phase_b", "grid_voltage_phase_c",
		"grid_current_phase_a", "grid_current_phase_b", "grid_current_phase_c",
		"grid_frequency",
		"load_current_phase_a", "load_current_phase_b", "load_current_phase_c",
		"load_power_phase_a", "load_power_phase_b", "load_power_phase_c",
		"grid_power_phase_a", "grid_power_phase_b", "grid_power_phase_c",
	)
}

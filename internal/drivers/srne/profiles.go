package srne

import (
	"errors"
	"strings"

	"github.com/gorbyo/solargo/internal/registers"
)

// Supported SRNE hardware profiles.
const (
	ProfileSinglePhase = "single_phase"
	ProfileSPIH3P      = "spi_h3p"
	ProfileHESPSH3     = "hesp_sh3"
)

// Profiles lists the canonical SRNE profile names.
func Profiles() []string {
	return []string{ProfileSinglePhase, ProfileSPIH3P, ProfileHESPSH3}
}

// NormalizeProfile resolves a configured profile name, including legacy
// aliases, to its canonical form. An empty name selects the single-phase
// profile.
func NormalizeProfile(profile string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "", "single_phase", "single-phase", "single", "1p":
		return ProfileSinglePhase, nil
	case "three_phase", "three-phase", "three", "3p":
		return ProfileSPIH3P, nil
	case "spi_h3p", "spi-h3p", "spi":
		return ProfileSPIH3P, nil
	case "hesp_sh3", "hesp-sh3", "hesp":
		return ProfileHESPSH3, nil
	default:
		return "", errors.New("device.inverter_type must be single_phase, spi_h3p, or hesp_sh3")
	}
}

func isThreePhase(profile string) bool {
	return profile == ProfileSPIH3P || profile == ProfileHESPSH3
}

// catalogForProfile returns the register catalog of a canonical profile.
func catalogForProfile(profile string) []registers.Register {
	catalog := baseCatalog()
	if isThreePhase(profile) {
		catalog = threePhaseCatalog(catalog, profile == ProfileHESPSH3)
	}
	return withCanonical(catalog)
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

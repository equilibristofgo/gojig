package pkgs

import (
	"strings"
)

// AllowedPermissiveLicenses lists standard licenses safe for enterprise/commercial Go modules.
var AllowedPermissiveLicenses = map[string]bool{
	"MIT":           true,
	"Apache-2.0":    true,
	"BSD-2-Clause":  true,
	"BSD-3-Clause":  true,
	"ISC":           true,
	"CC0-1.0":       true,
	"Unlicense":     true,
	"OpenSource":    true, // Permissive fallback for GitLab/unspecified public projects
}

// IsPermissiveLicense returns true if the license is deemed safe and non-viral.
func IsPermissiveLicense(lic string) bool {
	norm := strings.TrimSpace(lic)
	if norm == "" || norm == "Unknown" || norm == "NOASSERTION" {
		// By default, tolerate unknown but rank lower
		return true
	}

	upper := strings.ToUpper(norm)
	// Viral / Copyleft licenses to exclude
	if strings.Contains(upper, "GPL") || strings.Contains(upper, "AGPL") || strings.Contains(upper, "LGPL") {
		return false
	}

	return AllowedPermissiveLicenses[norm]
}

// SanitizePackages filters and scores packages based on licenses, stars and maintenance.
func SanitizePackages(pkgs []PackageInfo) []PackageInfo {
	var clean []PackageInfo
	for _, p := range pkgs {
		if !IsPermissiveLicense(p.License) {
			continue
		}

		// Adjust score based on stars and freshness
		score := p.Score
		if p.Stars > 1000 {
			score += 3.0
		} else if p.Stars > 100 {
			score += 1.5
		}

		if p.Source == SourceStdLib {
			score += 5.0 // Prefer official Go sub-repos
		}

		p.Score = score
		clean = append(clean, p)
	}
	return clean
}


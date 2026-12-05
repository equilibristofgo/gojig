package pkgs

import "time"

// PackageSource indicates where a recommendation came from.
type PackageSource string

const (
	SourceStdLib    PackageSource = "stdlib"
	SourceAwesomeGo PackageSource = "awesome-go"
	SourceGitHub    PackageSource = "github"
	SourceGitLab    PackageSource = "gitlab"
)

// PackageInfo contains the normalized metadata of a discovered Go library or package.
type PackageInfo struct {
	Name        string        `json:"name"`
	ImportPath  string        `json:"import_path"`
	Source      PackageSource `json:"source"`
	Category    string        `json:"category,omitempty"`
	Description string        `json:"description"`
	Stars       int           `json:"stars,omitempty"`
	License     string        `json:"license,omitempty"`
	Score       float64       `json:"score"`
	RepoURL     string        `json:"repo_url,omitempty"`
	LastUpdated *time.Time    `json:"last_updated,omitempty"`
	AlreadyInMod bool         `json:"already_in_mod"`
}

// DiscoveryReport groups results of a discovery operation.
type DiscoveryReport struct {
	Query            string        `json:"query"`
	AlreadyInstalled bool          `json:"already_installed"`
	ExistingPackage  string        `json:"existing_package,omitempty"`
	Packages         []PackageInfo `json:"packages"`
	Summary          string        `json:"summary"`
}


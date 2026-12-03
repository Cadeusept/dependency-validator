package entities

const (
	StatusUpToDate = "up_to_date"
	StatusOutdated = "outdated"
	StatusSkipped  = "skipped"
	StatusError    = "error"
)

// ValidationReport records one result per configured repository, in config order.
type ValidationReport struct {
	SBOM         string             `json:"sbom"`
	Summary      ReportSummary      `json:"summary"`
	Dependencies []DependencyResult `json:"dependencies"`
}

type ReportSummary struct {
	Total    int `json:"total"`
	UpToDate int `json:"up_to_date"`
	Outdated int `json:"outdated"`
	Skipped  int `json:"skipped"`
	Errors   int `json:"errors"`
}

type DependencyResult struct {
	Name           string `json:"name"`
	CurrentVersion string `json:"current_version,omitempty"`
	LatestVersion  string `json:"latest_version,omitempty"`
	Type           string `json:"type,omitempty"`
	Source         string `json:"source,omitempty"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
}

func (r ValidationReport) HasFailures() bool {
	return r.Summary.Outdated > 0 || r.Summary.Errors > 0
}

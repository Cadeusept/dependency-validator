package entities

import "testing"

func TestValidationReportHasFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		summary ReportSummary
		want    bool
	}{
		{"empty", ReportSummary{}, false},
		{"current_and_skipped", ReportSummary{Total: 2, UpToDate: 1, Skipped: 1}, false},
		{"outdated", ReportSummary{Outdated: 1}, true},
		{"lookup_error", ReportSummary{Errors: 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (ValidationReport{Summary: tc.summary}).HasFailures(); got != tc.want {
				t.Errorf("HasFailures() = %v, want %v", got, tc.want)
			}
		})
	}
}

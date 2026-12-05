package reportproxy

import (
	"errors"
)

// ReportFetcher defines the interface for fetching reports.
type ReportFetcher interface {
	Fetch(id string) (string, error)
}

// RealReportService implements the ReportFetcher interface.
type RealReportService struct {
	LoadCalls int
}

// Fetch increments LoadCalls and returns a mock report.
func (s *RealReportService) Fetch(id string) (string, error) {
	s.LoadCalls++
	return "report:" + id, nil
}

// AuthReportProxy wraps a ReportFetcher and provides caching and authorization.
type AuthReportProxy struct {
	target ReportFetcher
	role   string
	cache  map[string]string
}

// NewAuthReportProxy creates a new AuthReportProxy instance.
func NewAuthReportProxy(target ReportFetcher, role string) *AuthReportProxy {
	return &AuthReportProxy{
		target: target,
		role:   role,
		cache:  make(map[string]string),
	}
}

// Fetch checks the role, serves from cache if available, or fetches from target.
func (p *AuthReportProxy) Fetch(id string) (string, error) {
	if p.role != "admin" {
		return "", errors.New("forbidden")
	}
	if cachedReport, ok := p.cache[id]; ok {
		return cachedReport, nil
	}
	report, err := p.target.Fetch(id)
	if err != nil {
		return "", err
	}
	p.cache[id] = report
	return report, nil
}

// Package nws fetches a US forecast from Nominatim and the National Weather Service.
package nws

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/e14tech/gowx/v2/internal/forecast"
)

// Service is the one HTTP setup shared by every call.
// Tests point Nominatim and NWS at httptest servers so they never use the network.
type Service struct {
	Client    *http.Client
	Nominatim string
	NWS       string
	UserAgent string
	Attempts  int
	BaseWait  time.Duration
}

func NewService() *Service {
	return &Service{
		Client:    &http.Client{Timeout: 15 * time.Second},
		Nominatim: "https://nominatim.openstreetmap.org",
		NWS:       "https://api.weather.gov",
		UserAgent: "gowx (github.com/e14tech/gowx/v2)",
		Attempts:  4,
		BaseWait:  300 * time.Millisecond,
	}
}

// GetJSON GETs rawURL and decodes the JSON body into dest.
// Set nws for api.weather.gov calls so the request sends the Accept
// header that service asks for. Transient failures are retried.
func (s *Service) GetJSON(ctx context.Context, rawURL string, nws bool, dest any) error {
	attempts := s.Attempts
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("GET %s: %w", rawURL, err)
		}
		if attempt > 0 {
			wait := s.BaseWait
			for i := 1; i < attempt; i++ {
				wait *= 2
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return fmt.Errorf("GET %s: %w", rawURL, ctx.Err())
			case <-timer.C:
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("User-Agent", s.UserAgent)
		if nws {
			req.Header.Set("Accept", "application/geo+json")
		}

		resp, err := s.Client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("GET %s: %w", rawURL, ctx.Err())
			}
			lastErr = err
			continue
		}

		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode != http.StatusOK {
			se := &forecast.StatusError{Status: resp.StatusCode, Body: snippet(body), Title: problemTitle(body)}
			if resp.StatusCode >= 500 {
				lastErr = se
				continue
			}
			return fmt.Errorf("GET %s: %w", rawURL, se)
		}
		if err := json.Unmarshal(body, dest); err != nil {
			return fmt.Errorf("decode %s: %w", rawURL, err)
		}
		return nil
	}
	return fmt.Errorf("GET %s after %d attempts: %w", rawURL, attempts, lastErr)
}

func problemTitle(b []byte) string {
	var p struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return ""
	}
	return strings.TrimSpace(p.Title)
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

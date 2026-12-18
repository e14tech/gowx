package nws

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGeocode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("postalcode") != "50583" || q.Get("country") != "United States" || q.Get("format") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if q.Get("city") != "" || q.Get("state") != "" {
			t.Errorf("ZIP search should not send city or state: %s", r.URL.RawQuery)
		}
		if strings.Contains(r.URL.RawQuery, "%20S") {
			t.Errorf("query still has a %%20S verb: %s", r.URL.RawQuery)
		}
		if r.Header.Get("User-Agent") != "gowx-test" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if r.Header.Get("Accept") == "application/geo+json" {
			t.Error("Nominatim got the NWS Accept header")
		}
		fmt.Fprint(w, `[{"lat":"42.4170794","lon":"-94.9959818","display_name":"Sac City, Iowa"},{"lat":"0","lon":"0","display_name":"ignore me"}]`)
	}))
	defer srv.Close()

	lat, lon, name, err := newTestService(srv.URL, srv.URL).Geocode(context.Background(), Location{ZIP: "50583"})
	if err != nil {
		t.Fatal(err)
	}
	if lat != "42.4171" || lon != "-94.9960" {
		t.Fatalf("got %s, %s; want 42.4171, -94.9960", lat, lon)
	}
	if name != "Sac City, Iowa" {
		t.Fatalf("name = %q", name)
	}
}

func TestGeocodeNoResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()

	_, _, _, err := newTestService(srv.URL, srv.URL).Geocode(context.Background(), Location{ZIP: "00000"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "no location") {
		t.Fatalf("err = %v", err)
	}
}

func TestGeocodeCity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("city") != "Sac City" || q.Get("state") != "IA" || q.Get("country") != "United States" || q.Get("format") != "json" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if q.Get("postalcode") != "" {
			t.Errorf("city search should not send postalcode: %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `[{"lat":"42.4170794","lon":"-94.9959818","display_name":"Sac City, Sac County, Iowa, United States"}]`)
	}))
	defer srv.Close()

	lat, lon, name, err := newTestService(srv.URL, srv.URL).Geocode(context.Background(), Location{City: "Sac City", State: "IA"})
	if err != nil {
		t.Fatal(err)
	}
	if lat != "42.4171" || lon != "-94.9960" {
		t.Fatalf("got %s, %s; want 42.4171, -94.9960", lat, lon)
	}
	if name != "Sac City, Sac County, Iowa, United States" {
		t.Fatalf("name = %q", name)
	}
}

func TestGeocodeCityNoResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()

	_, _, _, err := newTestService(srv.URL, srv.URL).Geocode(context.Background(), Location{City: "Nowhereville", State: "IA"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if err.Error() != "no location for Nowhereville, IA" {
		t.Fatalf("err = %v", err)
	}
}

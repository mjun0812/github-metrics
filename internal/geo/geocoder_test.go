package geo

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestGeocoder_KnownCities(t *testing.T) {
	t.Parallel()
	geocoder := New()
	cases := []struct {
		in       string
		lat, lng float64
	}{
		{"Tokyo", 35.68, 139.75},
		{"NYC", 40.71, -74.0},
		{"Bangalore", 12.97, 77.59},
		{"São Paulo", -23.55, -46.63},
	}
	for _, tc := range cases {
		loc, ok := geocoder.Lookup(tc.in)
		if !ok {
			t.Errorf("Lookup(%q) not found", tc.in)
			continue
		}
		if !near(loc.Lat, tc.lat, 0.5) || !near(loc.Lng, tc.lng, 0.5) {
			t.Errorf("Lookup(%q) = (%v,%v), want ~(%v,%v)", tc.in, loc.Lat, loc.Lng, tc.lat, tc.lng)
		}
	}
}

func TestGeocoder_HighestPopulationWins(t *testing.T) {
	t.Parallel()
	g := New()
	// "Paris" (France) vs "Paris" (Texas). The France entry has orders
	// of magnitude more population, so the tie-break must prefer it.
	loc, ok := g.Lookup("Paris")
	if !ok {
		t.Fatalf("Lookup(Paris) not found")
	}
	if loc.Lat < 40 || loc.Lng > 10 {
		t.Errorf("Lookup(Paris) resolved to (%v,%v); expected the French Paris (~48.85, ~2.35)", loc.Lat, loc.Lng)
	}
}

func TestGeocoder_CityCommaCountryPrefersCity(t *testing.T) {
	t.Parallel()
	g := New()
	loc, ok := g.Lookup("Kyoto, Japan")
	if !ok {
		t.Fatalf("Lookup(Kyoto, Japan) not found")
	}
	// Kyoto centroid, not Japan's country centroid (~36N, 138E).
	if !near(loc.Lat, 35.0, 1.0) || !near(loc.Lng, 135.7, 1.0) {
		t.Errorf("Lookup(Kyoto, Japan) = (%v,%v); expected Kyoto (~35, ~135.7)", loc.Lat, loc.Lng)
	}
}

func TestGeocoder_CountryFallback(t *testing.T) {
	t.Parallel()
	geocoder := New()
	// "Nowhereville, Japan" has no city match; "Japan" resolves.
	loc, ok := geocoder.Lookup("Somewhere obscure, Japan")
	if !ok {
		t.Fatalf("Country fallback for Japan did not resolve")
	}
	if loc.Lat < 20 || loc.Lat > 50 {
		t.Errorf("Lookup(...,Japan) lat = %v; expected roughly within Japan", loc.Lat)
	}
	if _, ok := geocoder.Lookup("USA"); !ok {
		t.Errorf("USA alias should resolve")
	}
	if _, ok := geocoder.Lookup("UK"); !ok {
		t.Errorf("UK alias should resolve")
	}
}

func TestGeocoder_UnicodeAndEmoji(t *testing.T) {
	t.Parallel()
	geocoder := New()
	// Emoji + city name. The flag emoji must not block the city match.
	if _, ok := geocoder.Lookup("🇯🇵 Tokyo"); !ok {
		t.Errorf("emoji-prefixed city must still resolve")
	}
	// ASCII fold of a diacritic city name.
	loc1, ok1 := geocoder.Lookup("São Paulo")
	loc2, ok2 := geocoder.Lookup("Sao Paulo")
	if !ok1 || !ok2 {
		t.Fatalf("both diacritic and ASCII spellings must resolve")
	}
	if loc1 != loc2 {
		t.Errorf("diacritic and ASCII spellings should resolve to same entry: %+v vs %+v", loc1, loc2)
	}
}

func TestGeocoder_EmptyAndNoMatch(t *testing.T) {
	t.Parallel()
	geocoder := New()
	if _, ok := geocoder.Lookup(""); ok {
		t.Errorf("empty input should not resolve")
	}
	if _, ok := geocoder.Lookup("   "); ok {
		t.Errorf("whitespace-only input should not resolve")
	}
	if _, ok := geocoder.Lookup("qqqqzzzz-not-a-place"); ok {
		t.Errorf("nonsense input should not resolve")
	}
}

// Every alias target names a city in the embedded table, so a refresh
// that renames or drops one fails here instead of silently unmapping
// the alias.
func TestCityAliases_TargetsExist(t *testing.T) {
	t.Parallel()
	geocoder := New()
	for alias, target := range cityAliases {
		if _, ok := geocoder.cities[normalizeKey(target)]; !ok {
			t.Errorf("alias %q targets %q, which is not in cities15000.tsv", alias, target)
		}
	}
}

// The embedded notice carries the attribution CC BY 4.0 requires and
// names the export the table was built from. Whether that export is the
// one the table matches is checked by `mise run verify-geonames`, which
// rebuilds both from the zip.
func TestNotice(t *testing.T) {
	t.Parallel()
	notice := Notice()
	for _, want := range []string{
		"data from GeoNames (https://www.geonames.org/)",
		"https://creativecommons.org/licenses/by/4.0/",
		"rounded to 4 decimal places",
	} {
		if !strings.Contains(notice, want) {
			t.Errorf("NOTICE.txt does not contain %q", want)
		}
	}
	for _, pattern := range []string{
		`(?m)^Export date: \d{4}-\d{2}-\d{2}$`,
		`(?m)^SHA-256: [0-9a-f]{64}$`,
	} {
		if !regexp.MustCompile(pattern).MatchString(notice) {
			t.Errorf("NOTICE.txt has no line matching %s", pattern)
		}
	}
}

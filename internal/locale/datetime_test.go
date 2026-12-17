package locale_test

import (
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
)

var sample = time.Date(2024, 10, 6, 14, 5, 0, 0, time.UTC)

func TestResolveDateTime(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		"":        locale.DefaultDateTime,
		"fr":      "fr",
		"fr-CA":   "fr",
		"ja_JP":   "ja",
		"en-US":   "en-US",
		"en":      "en-US",
		"en-AU":   "en-GB",
		"en-GB":   "en-GB",
		"pt-BR":   "pt",
		"pt-PT":   "pt-PT",
		"zh-TW":   "zh-Hant",
		"zh-Hans": "zh",
	} {
		loc, err := locale.ResolveDateTime(input)
		if err != nil {
			t.Errorf("ResolveDateTime(%q) error = %v", input, err)
			continue
		}
		if got := loc.Name(); got != want {
			t.Errorf("ResolveDateTime(%q).Name() = %q, want %q", input, got, want)
		}
	}
}

func TestResolveDateTime_Invalid(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"not a locale!", "ar", "he"} {
		loc, err := locale.ResolveDateTime(input)
		if err == nil {
			t.Errorf("ResolveDateTime(%q) error = nil, want an error", input)
		}
		if got := loc.Name(); got != locale.DefaultDateTime {
			t.Errorf("ResolveDateTime(%q).Name() = %q, want %q", input, got, locale.DefaultDateTime)
		}
	}
}

func TestFormats(t *testing.T) {
	t.Parallel()
	type formats struct{ medium, long, monthDay, dateTime, month, weekday string }
	for name, want := range map[string]formats{
		"":      {"6 Oct 2024", "6 October 2024", "6 Oct", "6 Oct 2024 2:05 pm", "Oct", "Sun"},
		"en-US": {"Oct 6, 2024", "October 6, 2024", "Oct 6", "Oct 6, 2024 2:05 pm", "Oct", "Sun"},
		"ja":    {"2024/10/06", "2024年10月6日", "10/06", "2024/10/06 14:05", "10月", "日"},
		"zh":    {"2024年10月6日", "2024年10月6日", "10月6日", "2024年10月6日 下午2:05", "10月", "周日"},
		"ko":    {"2024. 10. 6.", "2024년 10월 6일", "10. 6.", "2024. 10. 6. PM 2:05", "10월", "일"},
		"fr":    {"6 oct. 2024", "6 octobre 2024", "6 oct.", "6 oct. 2024 14:05", "oct.", "dim."},
		"de":    {"06.10.2024", "6. Oktober 2024", "06.10.", "06.10.2024 14:05", "Okt.", "So."},
		"pt":    {"6 de out. de 2024", "6 de outubro de 2024", "6 de out.", "6 de out. de 2024 14:05", "out.", "dom."},
		"ru":    {"6 окт. 2024 г.", "6 октября 2024 г.", "6 окт.", "6 окт. 2024 г. 14:05", "окт.", "вс"},
		"hu":    {"2024. okt. 6.", "2024. október 6.", "okt. 6.", "2024. okt. 6. 14:05", "okt.", "V"},
		"lv":    {"2024. gada 6. okt.", "2024. gada 6. oktobris", "6. okt.", "2024. gada 6. okt. 14:05", "okt.", "svētd."},
		"vi":    {"6 thg 10, 2024", "6 tháng 10, 2024", "6 thg 10", "6 thg 10, 2024 14:05", "thg 10", "CN"},
	} {
		loc, err := locale.ResolveDateTime(name)
		if err != nil {
			t.Fatalf("ResolveDateTime(%q) error = %v", name, err)
		}
		got := formats{
			loc.Medium(sample), loc.Long(sample), loc.MonthDay(sample), loc.DateTime(sample),
			loc.MonthAbbreviated(sample.Month()), loc.WeekdayAbbreviated(sample.Weekday()),
		}
		if got != want {
			t.Errorf("%q:\n got %q\nwant %q", name, got, want)
		}
	}
}

func TestShortTime(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"":      "2:05 pm",
		"en-US": "2:05 pm",
		"en-GB": "14:05",
		"ja":    "14:05",
		"ko":    "PM 2:05",
		"fi":    "14.05",
	} {
		loc, err := locale.ResolveDateTime(name)
		if err != nil {
			t.Fatalf("ResolveDateTime(%q) error = %v", name, err)
		}
		if got := loc.ShortTime(sample); got != want {
			t.Errorf("%q ShortTime = %q, want %q", name, got, want)
		}
	}
}

func TestZeroValueIsDefault(t *testing.T) {
	t.Parallel()
	var loc locale.DateTime
	if got, want := loc.Medium(sample), "6 Oct 2024"; got != want {
		t.Errorf("zero DateTime Medium = %q, want %q", got, want)
	}
}

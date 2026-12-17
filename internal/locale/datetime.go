// Package locale formats locale-dependent values shown on cards. Its
// data is CLDR through github.com/go-playground/locales, the data
// upstream's Intl formatters draw on.
//
// Only left-to-right locales are offered: SVG <text> gets no bidi
// layout from the card's renderer, so Arabic or Hebrew text would be
// drawn in the wrong order.
package locale

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-playground/locales"
	"github.com/go-playground/locales/bg"
	"github.com/go-playground/locales/ca"
	"github.com/go-playground/locales/cs"
	"github.com/go-playground/locales/da"
	"github.com/go-playground/locales/de"
	"github.com/go-playground/locales/el"
	"github.com/go-playground/locales/en"
	"github.com/go-playground/locales/en_001"
	"github.com/go-playground/locales/en_GB"
	"github.com/go-playground/locales/es"
	"github.com/go-playground/locales/et"
	"github.com/go-playground/locales/fi"
	"github.com/go-playground/locales/fr"
	"github.com/go-playground/locales/hr"
	"github.com/go-playground/locales/hu"
	"github.com/go-playground/locales/id"
	"github.com/go-playground/locales/it"
	"github.com/go-playground/locales/ja"
	"github.com/go-playground/locales/ko"
	"github.com/go-playground/locales/lt"
	"github.com/go-playground/locales/lv"
	"github.com/go-playground/locales/nb"
	"github.com/go-playground/locales/nl"
	"github.com/go-playground/locales/pl"
	"github.com/go-playground/locales/pt"
	"github.com/go-playground/locales/pt_PT"
	"github.com/go-playground/locales/ro"
	"github.com/go-playground/locales/ru"
	"github.com/go-playground/locales/sk"
	"github.com/go-playground/locales/sl"
	"github.com/go-playground/locales/sv"
	"github.com/go-playground/locales/th"
	"github.com/go-playground/locales/tr"
	"github.com/go-playground/locales/uk"
	"github.com/go-playground/locales/vi"
	"github.com/go-playground/locales/zh"
	"github.com/go-playground/locales/zh_Hant"
	"golang.org/x/text/language"
)

// DefaultDateTime is the locale used when config_locale_datetime is
// empty: CLDR's International English, e.g. "6 Oct 2024".
const DefaultDateTime = "en-001"

// supported lists the offered locales by BCP 47 tag. The first entry is
// the matcher's fallback, so it is DefaultDateTime.
var supported = []struct {
	tag string
	new func() locales.Translator
}{
	{DefaultDateTime, en_001.New},
	{"en-US", en.New},
	{"en-GB", en_GB.New},
	{"bg", bg.New},
	{"ca", ca.New},
	{"cs", cs.New},
	{"da", da.New},
	{"de", de.New},
	{"el", el.New},
	{"es", es.New},
	{"et", et.New},
	{"fi", fi.New},
	{"fr", fr.New},
	{"hr", hr.New},
	{"hu", hu.New},
	{"id", id.New},
	{"it", it.New},
	{"ja", ja.New},
	{"ko", ko.New},
	{"lt", lt.New},
	{"lv", lv.New},
	{"nb", nb.New},
	{"nl", nl.New},
	{"pl", pl.New},
	{"pt", pt.New},
	{"pt-PT", pt_PT.New},
	{"ro", ro.New},
	{"ru", ru.New},
	{"sk", sk.New},
	{"sl", sl.New},
	{"sv", sv.New},
	{"th", th.New},
	{"tr", tr.New},
	{"uk", uk.New},
	{"vi", vi.New},
	{"zh", zh.New},
	{"zh-Hant", zh_Hant.New},
}

var matcher = func() language.Matcher {
	tags := make([]language.Tag, len(supported))
	for idx, entry := range supported {
		tags[idx] = language.MustParse(entry.tag)
	}
	return language.NewMatcher(tags)
}()

// DateTime formats dates and times in one CLDR locale. The zero value
// formats in DefaultDateTime.
type DateTime struct {
	name       string
	translator locales.Translator
}

// ResolveDateTime returns the supported locale closest to name, a BCP 47
// tag such as "fr", "pt-BR" or "zh-TW" ("_" is accepted for "-"). An
// empty name resolves to DefaultDateTime. A name that does not parse, or
// matches no supported locale, resolves to DefaultDateTime and returns
// an error.
func ResolveDateTime(name string) (DateTime, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return DateTime{}, nil
	}
	tag, err := language.Parse(strings.ReplaceAll(name, "_", "-"))
	if err != nil {
		return DateTime{}, fmt.Errorf("invalid locale %q: %w", name, err)
	}
	// A bare "en" means US English, as in Intl; the matcher would pick
	// the en-001 fallback, of which "en" is the parent.
	if tag == language.English {
		tag = language.AmericanEnglish
	}
	_, index, confidence := matcher.Match(tag)
	if confidence == language.No {
		return DateTime{}, fmt.Errorf("unsupported locale %q, using %s", name, DefaultDateTime)
	}
	return DateTime{name: supported[index].tag, translator: supported[index].new()}, nil
}

// Name returns the BCP 47 tag of the locale in use.
func (l DateTime) Name() string {
	if l.translator == nil {
		return DefaultDateTime
	}
	return l.name
}

func (l DateTime) tr() locales.Translator {
	if l.translator == nil {
		return defaultTranslator
	}
	return l.translator
}

var defaultTranslator = en_001.New()

// Medium formats the date with an abbreviated or numeric month, e.g.
// "6 Oct 2024", "2024/10/06".
func (l DateTime) Medium(t time.Time) string { return l.tr().FmtDateMedium(t) }

// Long formats the date with the full month name, e.g. "6 October 2024".
func (l DateTime) Long(t time.Time) string { return l.tr().FmtDateLong(t) }

// DateTime formats the date as Medium followed by the short time, e.g.
// "6 Oct 2024 2:05 pm".
func (l DateTime) DateTime(t time.Time) string {
	return l.tr().FmtDateMedium(t) + " " + l.tr().FmtTimeShort(t)
}

// ShortTime formats the time of day, e.g. "2:05 pm", "14:05".
func (l DateTime) ShortTime(t time.Time) string { return l.tr().FmtTimeShort(t) }

// MonthAbbreviated returns the month's abbreviated name, e.g. "Oct".
func (l DateTime) MonthAbbreviated(month time.Month) string {
	return l.tr().MonthAbbreviated(month)
}

// WeekdayAbbreviated returns the weekday's abbreviated name, e.g. "Sun".
func (l DateTime) WeekdayAbbreviated(weekday time.Weekday) string {
	return l.tr().WeekdayAbbreviated(weekday)
}

// MonthDay formats the date without its year, e.g. "6 Oct", "10月6日".
// It is Medium with the year and the words and separators attached to
// it removed, as CLDR's month-day pattern is not in the locale data.
func (l DateTime) MonthDay(t time.Time) string {
	return stripYear(l.Medium(t), t.Year())
}

// leadingYearWords follow a leading year ("2024. gada 6. okt.").
var leadingYearWords = []string{"gada"}

// trailingYearWords precede a trailing year ("6 de out. de 2024").
var trailingYearWords = []string{"de"}

func stripYear(formatted string, year int) string {
	digits := strconv.Itoa(year)
	idx := strings.Index(formatted, digits)
	if idx < 0 {
		return formatted
	}
	before, after := formatted[:idx], formatted[idx+len(digits):]
	if strings.TrimSpace(before) == "" {
		rest := strings.TrimLeftFunc(after, isLeadingSeparator)
		for _, word := range leadingYearWords {
			rest = strings.TrimLeftFunc(strings.TrimPrefix(rest, word), unicode.IsSpace)
		}
		return rest
	}
	// The text after a trailing year ("г.", "р.") belongs to the year.
	rest := strings.TrimRightFunc(before, isTrailingSeparator)
	for _, word := range trailingYearWords {
		if trimmed, ok := strings.CutSuffix(rest, " "+word); ok {
			rest = strings.TrimRightFunc(trimmed, isTrailingSeparator)
		}
	}
	return rest
}

// isLeadingSeparator matches what joins a leading year to the month:
// punctuation, spaces and the CJK year markers.
func isLeadingSeparator(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("./-,年년", r)
}

// isTrailingSeparator keeps a trailing "." that ends an abbreviation
// ("6 oct.") or a day ("06.10.").
func isTrailingSeparator(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune("/-,", r)
}

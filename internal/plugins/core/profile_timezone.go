package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// profileTimezoneSelector finds the UTC offset GitHub shows beside the
// local time on a user's profile page, when the user chose to show it.
const profileTimezoneSelector = `[itemprop="localTime"] profile-timezone[data-hours-ahead-of-utc]`

// profileFetchTimeout bounds the profile page fetch, retries included,
// as UTC is an acceptable fallback for a slow page.
const profileFetchTimeout = 15 * time.Second

// profileFetchNoRetry lists the statuses the profile page fetch fails at
// once on instead of retrying.
var profileFetchNoRetry = []int{
	http.StatusTooManyRequests,
	http.StatusInternalServerError,
	http.StatusBadGateway,
	http.StatusServiceUnavailable,
	http.StatusGatewayTimeout,
}

// errNoProfileTimezone reports a profile page that shows no timezone.
var errNoProfileTimezone = errors.New("the profile shows no timezone")

// deferProfileTimezone queues the fixup that sets the timezone of a user
// who left config_timezone empty to the UTC offset their GitHub profile
// shows. GitHub's APIs do not expose it, so the fixup reads the profile
// page, which only gives the offset: dates use it all year, with no
// daylight-saving changes. As a deferred fixup it runs after every
// plugin has its data, so the extras.metrics.run.puppeteer.scrapping
// extra does not gate it. It queues nothing for an organization or a
// repository, or without an HTTP client, as in a mocked-data run. A
// failed fetch, or a profile that shows no timezone, leaves dates in UTC.
// Using the profile offset logs a warning that advises setting
// config_timezone, as a later failed fetch would change the output.
func deferProfileTimezone(pc *plugins.PluginContext) {
	if pc.Provider == nil || pc.HTTPClient == nil || pc.Data.Account != plugins.AccountUser {
		return
	}
	login := pluginutil.LoginFromInputs(pc.Inputs)
	if login == "" {
		return
	}
	pc.Provider.Defer(plugins.Fixup{
		Name:  "profile timezone",
		Stage: plugins.FixupMissingData,
		Run: func(ctx context.Context) {
			timezone, err := fetchProfileTimezone(ctx, pc.HTTPClient, login)
			logger := pc.Logger
			switch {
			case logger == nil:
			case errors.Is(err, errNoProfileTimezone):
				logger.Debug("core: the profile shows no timezone; dates use UTC", "login", login)
			case err != nil:
				logger.Warn("core: profile timezone unavailable; dates use UTC", "login", login, "err", err)
			default:
				logger.Warn("core: config_timezone is not set; dates use the UTC offset shown on the GitHub profile. "+
					"Set config_timezone so a failed fetch of the profile page cannot change the output; "+
					"set it to UTC to turn off this detection and warning",
					"login", login, "timezone", timezone.Name, "suggested_config_timezone", suggestedTimezone(timezone))
			}
			if err == nil {
				pc.Data.SetTimezone(timezone)
			}
		},
	})
}

// fetchProfileTimezone reads the UTC offset login's github.com profile
// page shows. It gives up after profileFetchTimeout, and on a status in
// profileFetchNoRetry without retrying, as UTC is an acceptable
// fallback.
func fetchProfileTimezone(ctx context.Context, client *httpx.Client, login string) (plugins.TimezoneConfig, error) {
	ctx, cancel := context.WithTimeout(ctx, profileFetchTimeout)
	defer cancel()
	pageURL := "https://github.com/" + url.PathEscape(login)
	header := http.Header{"Accept": {"text/html"}}
	body, resp, err := client.Get(httpx.WithoutRetryOn(ctx, profileFetchNoRetry...), pageURL, header)
	if err != nil {
		return plugins.TimezoneConfig{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return plugins.TimezoneConfig{}, fmt.Errorf("GET %s: status %d", pageURL, resp.StatusCode)
	}
	return parseProfileTimezone(body)
}

// parseProfileTimezone reads the UTC offset a profile page shows.
func parseProfileTimezone(page []byte) (plugins.TimezoneConfig, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(page))
	if err != nil {
		return plugins.TimezoneConfig{}, fmt.Errorf("parse profile page: %w", err)
	}
	hours, ok := doc.Find(profileTimezoneSelector).First().Attr("data-hours-ahead-of-utc")
	if !ok {
		return plugins.TimezoneConfig{}, errNoProfileTimezone
	}
	return offsetTimezone(hours)
}

// offsetTimezone returns the fixed-offset zone for hours ahead of UTC,
// such as "5.5", named like "UTC+05:30". A zero offset is UTC.
func offsetTimezone(hours string) (plugins.TimezoneConfig, error) {
	offset, err := strconv.ParseFloat(hours, 64)
	if err != nil || math.IsNaN(offset) || offset < -12 || offset > 14 {
		return plugins.TimezoneConfig{}, fmt.Errorf("invalid profile UTC offset %q", hours)
	}
	seconds := int(math.Round(offset*60)) * 60
	if seconds == 0 {
		return plugins.TimezoneConfig{Name: "UTC", Location: time.UTC}, nil
	}
	sign, magnitude := '+', seconds
	if seconds < 0 {
		sign, magnitude = '-', -seconds
	}
	name := fmt.Sprintf("UTC%c%02d:%02d", sign, magnitude/3600, magnitude%3600/60)
	return plugins.TimezoneConfig{Name: name, Location: time.FixedZone(name, seconds)}, nil
}

// fixedOffsetTimezone reads name as a fixed offset written as
// offsetTimezone names one, "UTC+HH:MM" or "UTC-HH:MM", from -12:00 to
// +14:00; ok is false for any other name.
func fixedOffsetTimezone(name string) (timezone plugins.TimezoneConfig, ok bool) {
	rest, found := strings.CutPrefix(name, "UTC")
	if !found || len(rest) != len("+05:30") || rest[3] != ':' || (rest[0] != '+' && rest[0] != '-') {
		return plugins.TimezoneConfig{}, false
	}
	hours, hoursErr := strconv.Atoi(rest[1:3])
	minutes, minutesErr := strconv.Atoi(rest[4:])
	if hoursErr != nil || minutesErr != nil || minutes >= 60 {
		return plugins.TimezoneConfig{}, false
	}
	offset := float64(hours) + float64(minutes)/60
	if rest[0] == '-' {
		offset = -offset
	}
	timezone, err := offsetTimezone(strconv.FormatFloat(offset, 'f', -1, 64))
	return timezone, err == nil
}

// suggestedTimezone returns a config_timezone value with the same UTC
// offset as timezone: an Etc/GMT zone, whose sign is inverted, for a
// whole-hour offset, or timezone's own name otherwise.
func suggestedTimezone(timezone plugins.TimezoneConfig) string {
	_, seconds := time.Now().In(timezone.Loc()).Zone()
	if seconds == 0 {
		return "UTC"
	}
	if seconds%3600 != 0 {
		return timezone.Name
	}
	return fmt.Sprintf("Etc/GMT%+d", -seconds/3600)
}

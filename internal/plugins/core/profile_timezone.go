package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// errNoProfileTimezone reports a profile page that shows no timezone.
var errNoProfileTimezone = errors.New("the profile shows no timezone")

// deferProfileTimezone queues the fixup that sets the timezone of a user
// who left config_timezone empty to the UTC offset their GitHub profile
// shows. GitHub's APIs do not expose it, so the fixup reads the profile
// page, which only gives the offset: dates use it all year, with no
// daylight-saving changes. As a deferred fixup it runs after every
// plugin has its data, so the extras.metrics.run.puppeteer.scrapping
// extra does not gate it. It queues nothing for an organization or a
// repository, or when github_api_rest or github_api_graphql names
// another server than github.com's, such as GitHub Enterprise Server,
// where a github.com profile of the same login is another account's.
// A failed fetch, such as from the offline HTTP client of a
// mocked-data run, or a profile that shows no timezone, leaves dates in
// UTC.
// Using the profile offset logs a warning that advises setting
// config_timezone, as a later failed fetch would change the output.
func deferProfileTimezone(pc *plugins.PluginContext) {
	if !hasProfilePage(pc) {
		return
	}
	login := pluginutil.LoginFromInputs(pc.Inputs)
	pc.Provider.Defer(plugins.Fixup{
		Name:  "profile timezone",
		Stage: plugins.FixupMissingData,
		Run: func(ctx context.Context) {
			timezone, err := profileTimezone(ctx, pc.Provider)
			logger := pc.Logger
			switch {
			case logger == nil:
			case errors.Is(err, errNoProfileTimezone):
				logger.Debug("core: the profile shows no timezone; dates use UTC", "login", login)
			case errors.Is(err, httpx.ErrOffline):
				logger.Debug("core: profile timezone not fetched on mocked data; dates use UTC", "login", login)
			case err != nil:
				logger.Warn("core: profile timezone unavailable; dates use UTC", "login", login, "err", err)
			default:
				logger.Warn("core: config_timezone is not set; dates use the UTC offset shown on the GitHub profile. "+
					"Set config_timezone so a failed fetch of the profile page cannot change the output; "+
					"set it to UTC to turn off this detection and warning",
					"login", login, "timezone", timezone.Name, "suggested_config_timezone", suggestedTimezone(timezone, pc.Now()))
			}
			if err == nil {
				pc.Data.SetTimezone(timezone)
			}
		},
	})
}

// profileTimezone reads the UTC offset the user's profile page shows.
func profileTimezone(ctx context.Context, provider plugins.Provider) (plugins.TimezoneConfig, error) {
	page, err := provider.ProfilePage(ctx)
	if err != nil {
		return plugins.TimezoneConfig{}, err
	}
	if page.HoursAheadOfUTC == "" {
		return plugins.TimezoneConfig{}, errNoProfileTimezone
	}
	return offsetTimezone(page.HoursAheadOfUTC)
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
	if !found || len(rest) != len("+05:30") || rest[3] != ':' || (rest[0] != '+' && rest[0] != '-') ||
		!allDigits(rest[1:3]) || !allDigits(rest[4:]) {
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

// allDigits reports whether text is only the decimal digits 0-9.
func allDigits(text string) bool {
	for _, char := range text {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// suggestedTimezone returns a config_timezone value with the same UTC
// offset as timezone has at now: an Etc/GMT zone, whose sign is
// inverted, for a whole-hour offset, or timezone's own name otherwise.
func suggestedTimezone(timezone plugins.TimezoneConfig, now time.Time) string {
	_, seconds := now.In(timezone.Loc()).Zone()
	if seconds == 0 {
		return "UTC"
	}
	if seconds%3600 != 0 {
		return timezone.Name
	}
	return fmt.Sprintf("Etc/GMT%+d", -seconds/3600)
}

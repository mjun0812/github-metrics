package stargazers_test

import (
	"context"
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/stargazers"
	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
	"github.com/mjun0812/github-metrics/internal/templates"
)

func TestPartial_ClassicBarSpacing(t *testing.T) {
	t.Parallel()
	for _, days := range []int{14, 15, 28, 29, 365, 3650} {
		t.Run(strconv.Itoa(days)+" days", func(t *testing.T) {
			start := time.Date(2025, 6, 26, 0, 0, 0, 0, time.UTC)
			series := make([]stargazers.ChartPoint, days)
			newByDay := map[int]int{0: 2, 1: 3, days / 2: 7, days - 1: 11}
			total := 100
			for idx := range series {
				newStars := newByDay[idx]
				total += newStars
				series[idx] = stargazers.ChartPoint{Date: start.AddDate(0, 0, idx), Count: total, New: newStars}
			}
			data := plugins.NewData()
			data.SetPlugin(stargazers.Name, &stargazers.Result{
				Charts: stargazers.StargazersCharts{Type: "classic", Series: series},
			})
			markup, height, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
			if err != nil {
				t.Fatal(err)
			}
			var section struct {
				Text []struct {
					Y    float64 `xml:"y,attr"`
					Text string  `xml:",chardata"`
				} `xml:"svg>text"`
				Charts []struct {
					Block string `xml:"data-block,attr"`
					Bars  []struct {
						X     float64 `xml:"x,attr"`
						Width float64 `xml:"width,attr"`
					} `xml:"rect"`
					Labels []struct {
						X    float64 `xml:"x,attr"`
						Y    float64 `xml:"y,attr"`
						Size float64 `xml:"font-size,attr"`
						Text string  `xml:",chardata"`
					} `xml:"text"`
				} `xml:"svg>g"`
			}
			if err := xml.Unmarshal([]byte(markup), &section); err != nil {
				t.Fatal(err)
			}
			rangeY := 0.0
			if days > 14 {
				for _, label := range section.Text {
					if label.Text == "26 Jun 2025 – "+series[days-1].Date.Format("2 Jan 2006") {
						rangeY = label.Y
					}
				}
				if rangeY == 0 || rangeY >= float64(height) {
					t.Error("expected the full date range outside the bar groups and inside the card")
				}
			}
			column := 0
			for _, chart := range section.Charts {
				if chart.Block != "chart-bars" {
					continue
				}
				if want := min(days, 28); len(chart.Bars) != want {
					t.Fatalf("column %d: got %d bars, want %d bars", column, len(chart.Bars), want)
				}
				for idx := 1; idx < len(chart.Bars); idx++ {
					prev, cur := chart.Bars[idx-1], chart.Bars[idx]
					if gap := cur.X - (prev.X + prev.Width); gap < 2 || (days >= 28 && (cur.Width != 6 || gap != 2)) {
						t.Errorf("column %d: bar %d has a %.1f px gap from its neighbor, want at least 2 px and 6 px bars at full density", column, idx, gap)
						break
					}
				}
				rightEdge := make(map[float64]float64)
				overlap := false
				var firstValueX float64
				var dates, values []string
				for _, label := range chart.Labels {
					if label.Size < 10 {
						if len(values) == 0 {
							firstValueX = label.X
						}
						values = append(values, label.Text)
						continue
					}
					if rangeY > 0 && rangeY-label.Y < label.Size {
						t.Errorf("column %d: date range overlaps chart tick %q", column, label.Text)
					}
					half := fontmetrics.Width(label.Text, label.Size) * 1.14 / 2
					if prev, ok := rightEdge[label.Y]; !overlap && ok && label.X-half <= prev {
						t.Errorf("column %d: date label %q overlaps its neighbor", column, label.Text)
						overlap = true
					}
					rightEdge[label.Y] = label.X + half
					if days > 14 && (label.X-half < float64(column*240) || label.X+half > float64((column+1)*240)) {
						t.Errorf("column %d: tick %q crosses the chart boundary", column, label.Text)
					}
					dates = append(dates, label.Text)
				}
				if days == 14 {
					want := []string{"26", "Jun", "27", "28", "29", "30", "1", "Jul", "2", "3", "4", "5", "6", "7", "8", "9"}
					if !slices.Equal(dates, want) {
						t.Errorf("column %d: daily labels = %v, want %v", column, dates, want)
					}
				} else {
					end := series[days-1].Date
					if len(dates) != 8 || !slices.Equal(dates[len(dates)-2:], []string{end.Format("2 Jan"), end.Format("2006")}) {
						t.Fatalf("column %d: expected the final date on the chart, got %v", column, dates)
					}
					firstEnd, err := time.Parse("2 Jan 2006", dates[0]+" "+dates[1])
					firstEndIndex := int(firstEnd.Sub(start).Hours() / 24)
					if err != nil || firstEndIndex != days/len(chart.Bars)-1 {
						t.Fatalf("column %d: invalid first bar date %q %q", column, dates[0], dates[1])
					}
					count := series[firstEndIndex].Count
					want := strconv.Itoa(count)
					if column == 1 {
						want = "+" + strconv.Itoa(count-100)
					}
					first := chart.Bars[0]
					if len(values) == 0 || firstValueX < first.X || firstValueX > first.X+first.Width || values[0] != want {
						t.Errorf("column %d: first bar ending %s should show %s, chart values = %v", column, firstEnd.Format(time.DateOnly), want, values)
					}
				}
				if column == 0 {
					if len(values) == 0 || values[len(values)-1] != "123" {
						t.Errorf("cumulative column did not retain the final count")
					}
				} else {
					sum := 0
					for _, value := range values {
						count, err := strconv.Atoi(strings.TrimPrefix(value, "+"))
						if err != nil || !strings.HasPrefix(value, "+") {
							t.Fatalf("invalid increment label %q", value)
						}
						sum += count
					}
					if sum != 23 {
						t.Errorf("increment column sums to %d, want 23", sum)
					}
				}
				column++
			}
			if column != 2 {
				t.Errorf("got %d chart columns, want 2", column)
			}
		})
	}
}

// TestPartial_ClassicDropsCrowdedFirstCaption checks that a chart
// starting on a month's last day keeps only the next month's caption, as
// both would not fit side by side.
func TestPartial_ClassicDropsCrowdedFirstCaption(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][2]string{
		"":   {"Aug", "Sep"},
		"ja": {"8月", "9月"},
	} {
		dateLocale, err := locale.ResolveDateTime(name)
		if err != nil {
			t.Fatalf("ResolveDateTime(%q): %v", name, err)
		}
		start := time.Date(2025, 8, 31, 0, 0, 0, 0, time.UTC)
		series := make([]stargazers.ChartPoint, 14)
		for idx := range series {
			series[idx] = stargazers.ChartPoint{Date: start.AddDate(0, 0, idx), Count: 100 + idx, New: 1}
		}
		data := plugins.NewData()
		data.Config.DateTimeLocale = plugins.DateTimeLocaleConfig{Locale: dateLocale}
		data.SetPlugin(stargazers.Name, &stargazers.Result{
			Charts: stargazers.StargazersCharts{Type: "classic", Series: series},
		})
		markup, _, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
		if err != nil {
			t.Fatal(err)
		}
		dropped, kept := ">"+want[0]+"</text>", ">"+want[1]+"</text>"
		if strings.Contains(markup, dropped) || strings.Count(markup, kept) != 2 {
			t.Errorf("%q: want only %q captions (one per column), got:\n%s", name, want[1], markup)
		}
	}
}

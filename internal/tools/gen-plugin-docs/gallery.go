package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// localized is a gallery text in the languages of the two READMEs.
type localized struct{ en, ja string }

func (text localized) in(strs localeStrings) string {
	if strs.Code == jaStrings.Code {
		return text.ja
	}
	return text.en
}

// galleryCard is one sample of the README gallery. It links to the page
// of the plugin slug.
type galleryCard struct {
	slug        string
	title       localized
	description localized
	// sampleBase replaces the sample of the plugin's page.
	sampleBase string
}

// gallerySection is a group of cards in two columns. Each column stacks
// its cards on its own, so the cards are split to give both columns
// about the same height rather than to line up in rows.
type gallerySection struct {
	heading     localized
	left, right []galleryCard
}

var (
	galleryIntro = localized{"Combine the cards you like into one profile:", "好きなカードを組み合わせて、1つのプロフィールを作れます。"}
	galleryHint  = localized{"Click a card to see its options.", "カードをクリックすると、設定できる項目を確認できます。"}
)

// galleryProfile is the example of a composed profile above the
// sections. Its cards have no title.
var galleryProfile = gallerySection{
	left: []galleryCard{
		{slug: "base", sampleBase: "metrics-classic"},
		{slug: "isocalendar", sampleBase: "plugin-isocalendar-fullyear"},
	},
	right: []galleryCard{
		{slug: "languages", sampleBase: "plugin-languages-indepth"},
		{slug: "habits", sampleBase: "plugin-habits-charts"},
	},
}

var gallerySections = []gallerySection{
	{
		heading: localized{"Profile & activity", "プロフィールと活動"},
		left: []galleryCard{
			{
				slug:        "header",
				title:       localized{"🖼️ Header", "🖼️ ヘッダー"},
				description: localized{"Avatar, join date, followers and a two-week calendar", "アバター、登録時期、フォロワー数、直近2週間の活動"},
			},
			{
				slug:        "calendar",
				title:       localized{"📆 Commit calendar", "📆 コミットカレンダー"},
				description: localized{"Commit calendar across several years", "年ごとのコミットカレンダー"},
			},
			{
				slug:        "isocalendar",
				title:       localized{"📅 Isometric calendar", "📅 立体カレンダー"},
				description: localized{"3D commit calendar with streaks and averages", "連続日数と平均コミット数が付いた立体的なカレンダー"},
			},
			{
				slug:        "activity",
				title:       localized{"📰 Recent activity", "📰 最近の活動"},
				description: localized{"Your latest events on GitHub", "GitHubでの最近のイベント"},
			},
		},
		right: []galleryCard{
			{
				slug:        "habits",
				title:       localized{"💡 Coding habits", "💡 コーディングの習慣"},
				description: localized{"Active hours and recently used languages", "活動の多い時間帯と最近使った言語"},
			},
			{
				slug:        "achievements",
				title:       localized{"🏆 Achievements", "🏆 実績"},
				description: localized{"Highlights of what you have achieved", "GitHubで達成したこと"},
				sampleBase:  "plugin-achievements-compact",
			},
			{
				slug:        "reactions",
				title:       localized{"🎭 Comment reactions", "🎭 リアクション"},
				description: localized{"Reactions received on issues and comments", "Issueやコメントに付いたリアクション"},
			},
		},
	},
	{
		heading: localized{"Code & repositories", "コードとリポジトリ"},
		left: []galleryCard{
			{
				slug:        "languages",
				title:       localized{"🈷️ Languages", "🈷️ 使用言語"},
				description: localized{"Languages used across your repositories", "リポジトリ全体で使っている言語"},
			},
			{
				slug:        "contributors",
				title:       localized{"🏅 Contributors", "🏅 コントリビューター"},
				description: localized{"Who contributed to a repository", "リポジトリに貢献した人"},
			},
			{
				slug:        "traffic",
				title:       localized{"🧮 Repository traffic", "🧮 トラフィック"},
				description: localized{"Page views across your repositories", "リポジトリのページビュー数"},
			},
		},
		right: []galleryCard{
			{
				slug:        "repositories",
				title:       localized{"📓 Featured repositories", "📓 注目のリポジトリ"},
				description: localized{"Repositories you choose to feature", "紹介したいリポジトリ"},
			},
			{
				slug:        "notable",
				title:       localized{"🎩 Notable contributions", "🎩 主な貢献先"},
				description: localized{"Badges for the projects you contributed to", "貢献したプロジェクトのバッジ"},
			},
			{
				slug:        "effort",
				title:       localized{"🧾 Development effort", "🧾 開発規模"},
				description: localized{"Estimated cost of rebuilding your repositories", "リポジトリを作り直す場合の期間と費用の見積もり"},
			},
			{
				slug:        "releases",
				title:       localized{"📦 Release downloads", "📦 リリースのダウンロード数"},
				description: localized{"Download counts of release assets", "リリースの添付ファイルがダウンロードされた回数"},
			},
		},
	},
	{
		heading: localized{"Community & stars", "コミュニティとスター"},
		left: []galleryCard{
			{
				slug:        "stargazers",
				title:       localized{"✨ Stargazers", "✨ スター数の推移"},
				description: localized{"How your stars grew over time", "リポジトリのスターの増え方"},
			},
			{
				slug:        "stargazers",
				title:       localized{"📈 Stargazers graph", "📈 スター数のグラフ"},
				description: localized{"The same history as line graphs", "同じ推移の折れ線グラフ"},
				sampleBase:  "plugin-stargazers-graph",
			},
			{
				slug:        "stargazers",
				title:       localized{"🗺️ Stargazers worldmap", "🗺️ スターの世界地図"},
				description: localized{"Where your stargazers are", "スターを付けた人のいる場所"},
				sampleBase:  "plugin-stargazers-worldmap",
			},
			{
				slug:        "starlists",
				title:       localized{"💫 Star lists", "💫 スターリスト"},
				description: localized{"Repositories in your star lists", "スターリストに入れたリポジトリ"},
			},
		},
		right: []galleryCard{
			{
				slug:        "sponsors",
				title:       localized{"💕 GitHub Sponsors", "💕 GitHub Sponsors"},
				description: localized{"Your sponsors and introduction", "スポンサーと自己紹介"},
			},
			{
				slug:        "sponsorships",
				title:       localized{"💝 Sponsorships", "💝 支援先"},
				description: localized{"The people and projects you sponsor", "自分が支援している人やプロジェクト"},
			},
			{
				slug:        "stars",
				title:       localized{"🌟 Recently starred", "🌟 最近のスター"},
				description: localized{"Repositories you starred recently", "最近スターを付けたリポジトリ"},
			},
			{
				slug:        "people",
				title:       localized{"🧑‍🤝‍🧑 People", "🧑‍🤝‍🧑 つながり"},
				description: localized{"Followers, sponsors, stargazers and more", "フォロワーやスポンサー、スターを付けた人など"},
			},
			{
				slug:        "topics",
				title:       localized{"📌 Starred topics", "📌 スターを付けたトピック"},
				description: localized{"Topics you have starred", "スターを付けたトピックの一覧"},
			},
		},
	},
}

func renderGallery(root string, strs localeStrings) (string, error) {
	var builder strings.Builder
	builder.WriteString(galleryMarkerStart + "\n" + galleryIntro.in(strs) + "\n\n")
	if err := writeGalleryTable(&builder, root, galleryProfile, strs); err != nil {
		return "", err
	}
	builder.WriteString("\n" + galleryHint.in(strs) + "\n")
	for _, section := range gallerySections {
		fmt.Fprintf(&builder, "\n### %s\n\n", section.heading.in(strs))
		if err := writeGalleryTable(&builder, root, section, strs); err != nil {
			return "", err
		}
	}
	builder.WriteString(galleryMarkerEnd)
	return builder.String(), nil
}

// writeGalleryTable writes the section as a table with a bordered cell
// per card. Only the table is HTML: the site rewrites the targets of
// Markdown images and links, not those of HTML tags.
func writeGalleryTable(builder *strings.Builder, root string, section gallerySection, strs localeStrings) error {
	var cards [2][]string
	var heights [2][]int
	for column, sectionCards := range [2][]galleryCard{section.left, section.right} {
		for _, card := range sectionCards {
			sample := card.sampleBase
			if sample == "" {
				sample = sampleImageBase(card.slug)
			}
			if !sampleRendered(sample) {
				continue
			}
			sampleHeight, err := readSampleHeight(root, sample)
			if err != nil {
				return err
			}
			page := "docs/plugins/" + card.slug + strs.FileSuffix + ".md"
			// GitHub shows a 480px sample about 396px wide in a cell.
			height := sampleHeight*396/480 + 26
			heading, altText := "", card.slug
			if title := card.title.in(strs); title != "" {
				heading = fmt.Sprintf("[**%s**](%s)<br><sub>%s</sub>\n\n", title, page, card.description.in(strs))
				height += 56
				// The title starts with an emoji.
				_, altText, _ = strings.Cut(title, " ")
			}
			content := fmt.Sprintf("%s[![%s](docs/examples/%s.svg)](%s)\n", heading, altText, sample, page)
			cards[column] = append(cards[column], content)
			heights[column] = append(heights[column], height)
		}
	}

	rowHeights, cells := galleryRows(heights)
	builder.WriteString("<table>\n")
	for row, rowHeight := range rowHeights {
		// Browsers share out the height of a cell over the rows it spans in
		// different ways. The row heights make them agree, and stay below
		// the real ones so that rows can shrink in a narrow window.
		fmt.Fprintf(builder, "<tr height=\"%d\">\n", max(1, rowHeight*7/10))
		for column := range cells {
			for index, cell := range cells[column] {
				if cell.row != row {
					continue
				}
				span := ""
				if cell.span > 1 {
					span = fmt.Sprintf(" rowspan=\"%d\"", cell.span)
				}
				fmt.Fprintf(builder, "<td width=\"50%%\" valign=\"top\"%s>\n\n%s\n</td>\n", span, cards[column][index])
			}
		}
		builder.WriteString("</tr>\n")
	}
	builder.WriteString("</table>\n")
	return nil
}

// svgHeight matches the height of the root element of a sample.
var svgHeight = regexp.MustCompile(`^<svg [^>]*\bheight="(\d+)"`)

func readSampleHeight(root, sample string) (int, error) {
	path := filepath.Join(root, "docs", "examples", sample+".svg")
	content, err := os.ReadFile(path) //nolint:gosec // operator-controlled paths inside the project tree
	if err != nil {
		return 0, fmt.Errorf("read sample: %w", err)
	}
	match := svgHeight.FindSubmatch(content)
	if match == nil {
		return 0, fmt.Errorf("%s: no height on the svg element", path)
	}
	return strconv.Atoi(string(match[1]))
}

// galleryCell is the place of a card in its column: the row it starts in
// and the number of rows it spans.
type galleryCell struct{ row, span int }

// galleryRows lays out two columns of cards with the given heights in
// one table. A table row starts wherever a card of either column does,
// so a card spans the rows that start beside it. The last cards of both
// columns end at the bottom of the table.
func galleryRows(columns [2][]int) (rowHeights []int, cells [2][]galleryCell) {
	var ends [2][]int
	bottom := 0
	for column, heights := range columns {
		end := 0
		for _, height := range heights {
			end += height
			ends[column] = append(ends[column], end)
		}
		bottom = max(bottom, end)
	}
	for _, columnEnds := range ends {
		columnEnds[len(columnEnds)-1] = bottom
	}

	rowEnds := slices.Concat(ends[0], ends[1])
	slices.Sort(rowEnds)
	rowEnds = slices.Compact(rowEnds)
	top := 0
	for _, end := range rowEnds {
		rowHeights = append(rowHeights, end-top)
		top = end
	}
	for column, columnEnds := range ends {
		row := 0
		for _, end := range columnEnds {
			next := slices.Index(rowEnds, end) + 1
			cells[column] = append(cells[column], galleryCell{row: row, span: next - row})
			row = next
		}
	}
	return rowHeights, cells
}

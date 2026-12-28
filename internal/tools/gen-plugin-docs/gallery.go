package main

import (
	"fmt"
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

func renderGallery(strs localeStrings) string {
	var builder strings.Builder
	builder.WriteString(galleryMarkerStart + "\n" + galleryIntro.in(strs) + "\n\n")
	writeGalleryColumns(&builder, galleryProfile, strs)
	builder.WriteString("\n" + galleryHint.in(strs) + "\n")
	for _, section := range gallerySections {
		fmt.Fprintf(&builder, "\n### %s\n\n", section.heading.in(strs))
		writeGalleryColumns(&builder, section, strs)
	}
	builder.WriteString(galleryMarkerEnd)
	return builder.String()
}

// writeGalleryColumns writes the section's cards as a one-row table.
// Only the table is HTML: the site rewrites the targets of Markdown
// images and links, not those of HTML tags.
func writeGalleryColumns(builder *strings.Builder, section gallerySection, strs localeStrings) {
	builder.WriteString("<table>\n<tr>\n")
	for _, column := range [][]galleryCard{section.left, section.right} {
		builder.WriteString("<td width=\"50%\" valign=\"top\">\n\n")
		for _, card := range column {
			sample := card.sampleBase
			if sample == "" {
				sample = sampleImageBase(card.slug)
			}
			if !sampleRendered(sample) {
				continue
			}
			page := "docs/plugins/" + card.slug + strs.FileSuffix + ".md"
			if title := card.title.in(strs); title != "" {
				fmt.Fprintf(builder, "[**%s**](%s)<br><sub>%s</sub>\n\n", title, page, card.description.in(strs))
			}
			fmt.Fprintf(builder, "[![%s](docs/examples/%s.svg)](%s)\n\n", card.slug, sample, page)
		}
		builder.WriteString("</td>\n")
	}
	builder.WriteString("</tr>\n</table>\n")
}
